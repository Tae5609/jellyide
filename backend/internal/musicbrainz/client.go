// Package musicbrainz is a small client for the MusicBrainz web service.
// All requests share one rate limiter (1 request/second by default), use a
// 10 second timeout, and responses are cached in memory for 10 minutes in a
// bounded (256 entry) cache.
package musicbrainz

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	// DefaultBaseURL is the public MusicBrainz web service.
	DefaultBaseURL = "https://musicbrainz.org/ws/2"
	// UserAgent is the identifier MusicBrainz asks clients to send.
	UserAgent = "JellyIDE/1.0 ( https://github.com/Tae5609/jellyide )"

	defaultRatePerSecond = 1
	defaultCacheTTL      = 10 * time.Minute
	defaultTimeout       = 10 * time.Second
	maxResponseBytes     = 10 << 20
	// maxCacheEntries caps the response cache; the oldest entry is dropped
	// when the cap is reached (each entry can hold up to maxResponseBytes).
	maxCacheEntries = 256
)

// Client talks to the MusicBrainz web service.
type Client struct {
	base     string
	http     *http.Client
	limiter  *tokenBucket
	cacheTTL time.Duration

	mu         sync.Mutex
	cache      map[string]cacheEntry
	cacheOrder []string // FIFO insertion order, used to evict the oldest entry
}

type cacheEntry struct {
	data      []byte
	expiresAt time.Time
}

// NewClient builds a client for the given base URL with the production
// limits: 1 request/second, 10s timeout, 10-minute response cache.
func NewClient(baseURL string) *Client {
	return newClient(baseURL, defaultRatePerSecond, defaultCacheTTL)
}

func newClient(baseURL string, ratePerSecond float64, cacheTTL time.Duration) *Client {
	return &Client{
		base:     strings.TrimRight(baseURL, "/"),
		http:     &http.Client{Timeout: defaultTimeout},
		limiter:  newTokenBucket(ratePerSecond),
		cacheTTL: cacheTTL,
		cache:    map[string]cacheEntry{},
	}
}

// tokenBucket is a capacity-1 refill bucket shared by all requests of the
// client.
type tokenBucket struct {
	mu     sync.Mutex
	tokens float64
	rate   float64 // tokens per second
	last   time.Time
}

func newTokenBucket(ratePerSecond float64) *tokenBucket {
	return &tokenBucket{tokens: 1, rate: ratePerSecond, last: time.Now()}
}

// Wait blocks until one token is available.
func (b *tokenBucket) Wait() {
	for {
		b.mu.Lock()
		now := time.Now()
		b.tokens = math.Min(1, b.tokens+now.Sub(b.last).Seconds()*b.rate)
		b.last = now
		if b.tokens >= 1 {
			b.tokens--
			b.mu.Unlock()
			return
		}
		wait := time.Duration(float64(time.Second) * (1 - b.tokens) / b.rate)
		b.mu.Unlock()
		time.Sleep(wait)
	}
}

// do fetches one web service path, serving it from the cache when fresh.
func (c *Client) do(ctx context.Context, pathAndQuery string) ([]byte, error) {
	key := c.base + pathAndQuery

	c.mu.Lock()
	if entry, ok := c.cache[key]; ok {
		if time.Now().Before(entry.expiresAt) {
			c.mu.Unlock()
			return entry.data, nil
		}
		// Expired: evict on read so stale bytes never linger past the TTL.
		delete(c.cache, key)
		c.removeOrderKey(key)
	}
	c.mu.Unlock()

	c.limiter.Wait()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, key, nil)
	if err != nil {
		return nil, fmt.Errorf("musicbrainz: %w", err)
	}
	req.Header.Set("User-Agent", UserAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("musicbrainz: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("musicbrainz: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("musicbrainz: unexpected status %d", resp.StatusCode)
	}

	c.mu.Lock()
	if _, exists := c.cache[key]; !exists {
		if len(c.cache) >= maxCacheEntries {
			c.evictOldest()
		}
		c.cacheOrder = append(c.cacheOrder, key)
	}
	c.cache[key] = cacheEntry{data: body, expiresAt: time.Now().Add(c.cacheTTL)}
	c.mu.Unlock()
	return body, nil
}

// evictOldest drops the oldest cached entry (FIFO). Callers hold c.mu.
func (c *Client) evictOldest() {
	for i, key := range c.cacheOrder {
		if _, ok := c.cache[key]; ok {
			delete(c.cache, key)
			c.removeOrderKeyAt(i)
			return
		}
	}
}

// removeOrderKey drops key from the FIFO order slice. Callers hold c.mu.
func (c *Client) removeOrderKey(key string) {
	for i, k := range c.cacheOrder {
		if k == key {
			c.removeOrderKeyAt(i)
			return
		}
	}
}

func (c *Client) removeOrderKeyAt(i int) {
	c.cacheOrder = append(c.cacheOrder[:i], c.cacheOrder[i+1:]...)
}

// ReleaseSearchResult is one row of the /metadata/lookup/search response.
type ReleaseSearchResult struct {
	MBID       string  `json:"mbid"`
	Title      string  `json:"title"`
	Artist     string  `json:"artist"`
	Date       string  `json:"date"`
	Country    string  `json:"country"`
	TrackCount int     `json:"track_count"`
	Score      float64 `json:"score"`
}

// SearchReleases searches the release index, returning at most 10 results.
func (c *Client) SearchReleases(ctx context.Context, query string) ([]ReleaseSearchResult, error) {
	vals := url.Values{}
	vals.Set("query", query)
	vals.Set("fmt", "json")
	vals.Set("limit", "10")
	data, err := c.do(ctx, "/release?"+vals.Encode())
	if err != nil {
		return nil, err
	}

	var payload struct {
		Releases []struct {
			ID           string `json:"id"`
			Title        string `json:"title"`
			ArtistCredit []struct {
				Name string `json:"name"`
			} `json:"artist-credit"`
			Date       string `json:"date"`
			Country    string `json:"country"`
			TrackCount int    `json:"track-count"`
			Score      int    `json:"score"`
		} `json:"releases"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, fmt.Errorf("musicbrainz: parse search: %w", err)
	}

	results := make([]ReleaseSearchResult, 0, len(payload.Releases))
	for _, rel := range payload.Releases {
		names := make([]string, 0, len(rel.ArtistCredit))
		for _, credit := range rel.ArtistCredit {
			if credit.Name != "" {
				names = append(names, credit.Name)
			}
		}
		results = append(results, ReleaseSearchResult{
			MBID:       rel.ID,
			Title:      rel.Title,
			Artist:     strings.Join(names, ", "),
			Date:       rel.Date,
			Country:    rel.Country,
			TrackCount: rel.TrackCount,
			Score:      float64(rel.Score),
		})
	}
	return results, nil
}

// ReleaseTrack is one track of a release, flattened from its media.
type ReleaseTrack struct {
	Disc   int
	Number int
	Title  string
}

// Release is the subset of the MusicBrainz release document used for the
// lookup response and the track mapping.
type Release struct {
	MBID   string
	Title  string
	Artist string
	Date   string
	TopTag string
	Tracks []ReleaseTrack
	Raw    map[string]interface{}
}

// GetRelease fetches a release with its recordings and tags.
func (c *Client) GetRelease(ctx context.Context, mbid string) (*Release, error) {
	vals := url.Values{}
	vals.Set("inc", "recordings+tags")
	vals.Set("fmt", "json")
	data, err := c.do(ctx, "/release/"+url.PathEscape(mbid)+"?"+vals.Encode())
	if err != nil {
		return nil, err
	}

	var raw map[string]interface{}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("musicbrainz: parse release: %w", err)
	}
	var doc struct {
		ID           string `json:"id"`
		Title        string `json:"title"`
		Date         string `json:"date"`
		ArtistCredit []struct {
			Name string `json:"name"`
		} `json:"artist-credit"`
		Tags []struct {
			Name  string `json:"name"`
			Count int    `json:"count"`
		} `json:"tags"`
		Media []struct {
			Position int `json:"position"`
			Tracks   []struct {
				Number    string `json:"number"`
				Title     string `json:"title"`
				Recording *struct {
					Title string `json:"title"`
				} `json:"recording"`
			} `json:"tracks"`
		} `json:"media"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("musicbrainz: parse release: %w", err)
	}

	names := make([]string, 0, len(doc.ArtistCredit))
	for _, credit := range doc.ArtistCredit {
		if credit.Name != "" {
			names = append(names, credit.Name)
		}
	}
	sort.SliceStable(doc.Tags, func(i, j int) bool { return doc.Tags[i].Count > doc.Tags[j].Count })

	release := &Release{
		MBID:   doc.ID,
		Title:  doc.Title,
		Artist: strings.Join(names, ", "),
		Date:   doc.Date,
		Raw:    raw,
	}
	if len(doc.Tags) > 0 {
		release.TopTag = doc.Tags[0].Name
	}
	for _, medium := range doc.Media {
		for _, track := range medium.Tracks {
			title := track.Title
			if title == "" && track.Recording != nil {
				title = track.Recording.Title
			}
			release.Tracks = append(release.Tracks, ReleaseTrack{
				Disc:   medium.Position,
				Number: parseNumber(track.Number),
				Title:  title,
			})
		}
	}
	return release, nil
}

// parseNumber extracts the leading integer of a MusicBrainz track number
// ("3", "3/12"); it returns 0 when there is none.
func parseNumber(value string) int {
	value = strings.TrimSpace(value)
	if i := strings.IndexByte(value, '/'); i >= 0 {
		value = value[:i]
	}
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// ParseYear takes the first four-digit year of a MusicBrainz date
// ("" when none).
func ParseYear(value string) int {
	for i := 0; i+4 <= len(value); i++ {
		if isDigit(value[i]) && isDigit(value[i+1]) && isDigit(value[i+2]) && isDigit(value[i+3]) {
			n, err := strconv.Atoi(value[i : i+4])
			if err != nil {
				return 0
			}
			return n
		}
	}
	return 0
}

func isDigit(c byte) bool {
	return c >= '0' && c <= '9'
}

// LocalTrack is one local album track for the mapping.
type LocalTrack struct {
	TrackID   string
	Title     string
	Disc      int
	Number    int
	HasNumber bool
	Current   map[string]interface{}
}

// MappingEntry pairs one local track with its proposed values.
type MappingEntry struct {
	TrackID    string                 `json:"track_id"`
	Current    map[string]interface{} `json:"current"`
	Proposed   map[string]interface{} `json:"proposed"`
	Confidence float64                `json:"confidence"`
}

// MapTracks matches local tracks to release tracks in three passes, in
// order:
//
//  1. Exact title: a local track pairs with an unused release track whose
//     cleaned, normalized title is identical (and non-empty), confidence 1.
//  2. Similarity: the highest-scoring remaining pair is taken repeatedly
//     while its TitleSimilarity is at least 0.6, confidence = the score.
//     Ties prefer a matching track number, then the lower indices.
//  3. Positional fallback: a remaining local track with a number pairs with
//     an unused release track of the same number (and the same disc, when
//     both discs are known), confidence 0.5 — a flagged guess, below the
//     UI's low-confidence line.
//
// Unpaired local tracks get no entry. Entries keep the local track order.
func MapTracks(release *Release, local []LocalTrack) []MappingEntry {
	used := make([]bool, len(release.Tracks))
	results := make([]MappingEntry, len(local))
	have := make([]bool, len(local))

	// Pass 1: exact cleaned+normalized title, confidence 1.
	for i, lt := range local {
		key := matchKey(lt.Title)
		if key == "" {
			continue
		}
		for j, rt := range release.Tracks {
			if used[j] || matchKey(rt.Title) != key {
				continue
			}
			used[j] = true
			results[i] = buildEntry(lt, rt, release, 1)
			have[i] = true
			break
		}
	}

	// Pass 2: the best remaining pair at or above the similarity threshold,
	// one pair per round; a matching number wins score ties, then the lower
	// indices (iteration order).
	const similarityThreshold = 0.6
	for {
		bestI, bestJ, bestScore := -1, -1, 0.0
		bestByNumber := false
		for i, lt := range local {
			if have[i] {
				continue
			}
			for j, rt := range release.Tracks {
				if used[j] {
					continue
				}
				score := TitleSimilarity(lt.Title, rt.Title)
				if score < similarityThreshold {
					continue
				}
				byNumber := lt.HasNumber && lt.Number == rt.Number
				if score > bestScore || (score == bestScore && byNumber && !bestByNumber) {
					bestI, bestJ, bestScore, bestByNumber = i, j, score, byNumber
				}
			}
		}
		if bestI < 0 {
			break
		}
		used[bestJ] = true
		results[bestI] = buildEntry(local[bestI], release.Tracks[bestJ], release, bestScore)
		have[bestI] = true
	}

	// Pass 3: positional fallback for the remaining numbered local tracks,
	// confidence 0.5 (a flagged guess, below the UI's low-confidence line).
	const positionalConfidence = 0.5
	for i, lt := range local {
		if have[i] || !lt.HasNumber {
			continue
		}
		for j, rt := range release.Tracks {
			if used[j] || rt.Number != lt.Number {
				continue
			}
			// A known local disc must match; an unknown one matches any.
			if lt.Disc != 0 && rt.Disc != lt.Disc {
				continue
			}
			used[j] = true
			results[i] = buildEntry(lt, rt, release, positionalConfidence)
			have[i] = true
			break
		}
	}

	out := make([]MappingEntry, 0, len(local))
	for i, entry := range results {
		if have[i] {
			out = append(out, entry)
		}
	}
	return out
}

func buildEntry(lt LocalTrack, rt ReleaseTrack, release *Release, confidence float64) MappingEntry {
	proposed := map[string]interface{}{}
	if rt.Title != "" {
		proposed["title"] = rt.Title
	}
	if release.Artist != "" {
		proposed["artist"] = release.Artist
		proposed["album_artist"] = release.Artist
	}
	if year := ParseYear(release.Date); year > 0 {
		proposed["year"] = year
	}
	if release.TopTag != "" {
		proposed["genre"] = release.TopTag
	}
	current := lt.Current
	if current == nil {
		current = map[string]interface{}{}
	}
	return MappingEntry{
		TrackID:    lt.TrackID,
		Current:    current,
		Proposed:   proposed,
		Confidence: roundTo(confidence, 4),
	}
}

func roundTo(v float64, digits int) float64 {
	switch digits {
	case 4:
		return math.Round(v*10000) / 10000
	default:
		return v
	}
}

// matchKey is a title's cleaned, normalized form, used for the exact-title
// comparison in MapTracks.
func matchKey(s string) string {
	return NormalizeTitle(cleanTitleForMatch(s))
}

// cleanTitleForMatch strips the common non-identity parts of a title before
// matching: bracketed segments ("(Official MV)"), a leading track-number
// prefix ("01 - ", "1. "), and whole-word junk (official, lyric, lyrics,
// mv, video, audio, hd). It is applied to both sides of a comparison, so a
// clean title is unchanged by it.
func cleanTitleForMatch(s string) string {
	s = stripBracketedSegments(s)
	if m := trackNumberPrefixRe.FindStringIndex(s); m != nil && m[1] < len(s) {
		s = s[m[1]:]
	}
	s = junkWordRe.ReplaceAllString(s, " ")
	return strings.Join(strings.Fields(s), " ")
}

// trackNumberPrefixRe matches a leading "01 - ", "1. " or "2 " track-number
// prefix. The match is only removed when a title remains after it.
var trackNumberPrefixRe = regexp.MustCompile(`^\s*\d{1,3}[-\s.‐‑‒–—]*[-–—.）]?\s*`)

// junkWordRe matches the whole-word junk stripped by cleanTitleForMatch.
var junkWordRe = regexp.MustCompile(`(?i)\b(official|lyrics|lyric|mv|video|audio|hd)\b`)

// stripBracketedSegments removes the "(...)" and "[...]" segments of s, one
// level per pass; the passes repeat so "a (x (y)) b" collapses to "a b".
// Content inside brackets is dropped wholesale.
func stripBracketedSegments(s string) string {
	for {
		var b strings.Builder
		depth := 0
		for _, r := range s {
			switch r {
			case '(', '[':
				depth++
			case ')', ']':
				if depth > 0 {
					depth--
				}
			default:
				if depth == 0 {
					b.WriteRune(r)
				}
			}
		}
		stripped := b.String()
		if stripped == s {
			return stripped
		}
		s = stripped
	}
}

// NormalizeTitle lower-cases a title (Unicode-aware) and strips everything
// that is not a letter or digit, so non-Latin scripts such as Thai survive.
func NormalizeTitle(s string) string {
	var b strings.Builder
	for _, r := range s {
		r = unicode.ToLower(r)
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// TitleSimilarity is the Levenshtein ratio of the two cleaned, normalized
// titles, in [0,1] (1 means identical).
func TitleSimilarity(a, b string) float64 {
	na, nb := matchKey(a), matchKey(b)
	if na == nb {
		if na == "" {
			return 0
		}
		return 1
	}
	dist := levenshtein([]rune(na), []rune(nb))
	maxLen := len(na)
	if len(nb) > maxLen {
		maxLen = len(nb)
	}
	if maxLen == 0 {
		return 0
	}
	return 1 - float64(dist)/float64(maxLen)
}

func levenshtein(a, b []rune) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min3(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

func min3(a, b, c int) int {
	if b < a {
		a = b
	}
	if c < a {
		a = c
	}
	return a
}
