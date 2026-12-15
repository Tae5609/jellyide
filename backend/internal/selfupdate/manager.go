package selfupdate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// DefaultRepo is the GitHub repository releases are read from.
const DefaultRepo = "Tae5609/jellyide"

// checksumsAsset is the release asset listing the sha256 of every tarball.
const checksumsAsset = "checksums.txt"

// States of the update slot, reported to the admin panel.
const (
	StateIdle       = "idle"
	StateInstalling = "installing"
	StateWaiting    = "waiting_for_downloads"
	StateRestarting = "restarting"
	StateFailed     = "failed"
)

// ErrBusy is returned while an update or rollback is already running.
var ErrBusy = errors.New("selfupdate: an update is already running")

// ErrUnsupported is returned when this build cannot update itself.
var ErrUnsupported = errors.New("selfupdate: updates are not supported by this build")

// ErrUpToDate is returned by an update without force when no newer
// release exists.
var ErrUpToDate = errors.New("selfupdate: already up to date")

// ErrNoRollback is returned when there is no installed update to leave.
var ErrNoRollback = errors.New("selfupdate: running the image version, nothing to roll back")

// Gate pauses the download queue around a restart (download.Downloader).
type Gate interface {
	Pause()
	Resume()
	WaitForIdle(timeout time.Duration) error
}

// Release is the part of a GitHub release the updater uses.
type Release struct {
	Tag         string    `json:"tag_name"`
	Name        string    `json:"name"`
	URL         string    `json:"html_url"`
	Notes       string    `json:"body"`
	PublishedAt time.Time `json:"published_at"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	Assets      []Asset   `json:"assets"`
}

// Asset is one downloadable file of a release.
type Asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
	Size int64  `json:"size"`
}

// Status is the admin panel's view of the updater.
type Status struct {
	Version         string     `json:"version"`
	ImageVersion    string     `json:"image_version"`
	RunningUpdate   bool       `json:"running_update"`
	Latest          string     `json:"latest_version"`
	UpdateAvailable bool       `json:"update_available"`
	ReleaseURL      string     `json:"release_url,omitempty"`
	ReleaseNotes    string     `json:"release_notes,omitempty"`
	PublishedAt     *time.Time `json:"published_at,omitempty"`
	LastCheck       *time.Time `json:"last_check,omitempty"`
	LastError       string     `json:"last_error,omitempty"`
	State           string     `json:"state"`
	Message         string     `json:"message,omitempty"`
	Target          string     `json:"target_version,omitempty"`
	Supported       bool       `json:"supported"`
	Reason          string     `json:"unsupported_reason,omitempty"`
	CanRollback     bool       `json:"can_rollback"`
	Platform        string     `json:"platform"`
}

// Manager checks for, installs and rolls back JellyIDE updates.
type Manager struct {
	launcher *Launcher
	repo     string
	enabled  bool

	// Overridable for tests.
	apiBase     string
	client      *http.Client
	goos        string
	goarch      string
	idleTimeout time.Duration
	restartWait time.Duration
	// checkHosts enforces the GitHub host allowlist on downloads; tests
	// serving releases from httptest turn it off.
	checkHosts bool

	mu        sync.Mutex
	gate      Gate
	restart   func()
	latest    *Release
	lastCheck time.Time
	lastErr   string
	state     string
	message   string
	target    string
}

// NewManager builds the updater for the app dir of a process at version.
// enabled is false when JELLYIDE_SELF_UPDATE turns updates off.
func NewManager(launcher *Launcher, repo string, enabled bool) *Manager {
	if repo == "" {
		repo = DefaultRepo
	}
	m := &Manager{
		launcher:    launcher,
		repo:        repo,
		enabled:     enabled,
		apiBase:     "https://api.github.com",
		client:      newHTTPClient(),
		goos:        runtime.GOOS,
		goarch:      runtime.GOARCH,
		idleTimeout: 2 * time.Minute,
		restartWait: 500 * time.Millisecond,
		checkHosts:  true,
		state:       StateIdle,
	}
	// Drop versions other than the one now in use (the previous update
	// stays on disk until the restart into the new one).
	if launcher != nil {
		launcher.prune(launcher.Installed())
	}
	return m
}

// ParseEnabled reads JELLYIDE_SELF_UPDATE: anything but an explicit
// 0/false/no/off keeps updates on.
func ParseEnabled(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "0", "false", "no", "off":
		return false
	}
	return true
}

// SetGate wires the download queue so a restart waits for running
// downloads.
func (m *Manager) SetGate(g Gate) {
	m.mu.Lock()
	m.gate = g
	m.mu.Unlock()
}

// SetRestart sets the function that shuts the server down and calls
// Launcher.Restart.
func (m *Manager) SetRestart(fn func()) {
	m.mu.Lock()
	m.restart = fn
	m.mu.Unlock()
}

// assetName is the tarball for tag on this platform.
func (m *Manager) assetName(tag string) string {
	return fmt.Sprintf("jellyide_%s_%s_%s.tar.gz", tag, m.goos, m.goarch)
}

// unsupported returns why this process cannot update itself, or "".
func (m *Manager) unsupported() string {
	switch {
	case !m.enabled:
		return "Updates are turned off (JELLYIDE_SELF_UPDATE=false)."
	case !IsRelease(m.launcher.Version):
		return "This is a development build; update it from source."
	case m.goos != "linux":
		return "In-app updates are only available on Linux."
	}
	return ""
}

// Status returns the current updater state.
func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	reason := m.unsupported()
	st := Status{
		Version:       m.launcher.Version,
		ImageVersion:  m.launcher.ImageVersion(),
		RunningUpdate: Launched(),
		LastError:     m.lastErr,
		State:         m.state,
		Message:       m.message,
		Target:        m.target,
		Supported:     reason == "",
		Reason:        reason,
		CanRollback:   reason == "" && m.launcher.Installed() != "",
		Platform:      m.goos + "/" + m.goarch,
	}
	if !m.lastCheck.IsZero() {
		t := m.lastCheck
		st.LastCheck = &t
	}
	if m.latest != nil {
		st.Latest = m.latest.Tag
		st.ReleaseURL = m.latest.URL
		st.ReleaseNotes = m.latest.Notes
		if !m.latest.PublishedAt.IsZero() {
			t := m.latest.PublishedAt
			st.PublishedAt = &t
		}
		st.UpdateAvailable = IsNewer(m.launcher.Version, m.latest.Tag)
	}
	return st
}

// Check fetches the latest release from GitHub.
func (m *Manager) Check(ctx context.Context) (*Release, error) {
	rel, err := m.fetchLatest(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lastCheck = time.Now()
	if err != nil {
		m.lastErr = err.Error()
		return nil, err
	}
	m.lastErr = ""
	m.latest = rel
	return rel, nil
}

func (m *Manager) fetchLatest(ctx context.Context) (*Release, error) {
	u := fmt.Sprintf("%s/repos/%s/releases/latest", m.apiBase, m.repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "JellyIDE-updater")
	resp, err := m.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("check for updates: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, errors.New("no release has been published yet")
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("check for updates: GitHub answered %s", resp.Status)
	}
	var rel Release
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&rel); err != nil {
		return nil, fmt.Errorf("check for updates: %w", err)
	}
	if !IsRelease(rel.Tag) || filepath.Base(rel.Tag) != rel.Tag {
		return nil, fmt.Errorf("check for updates: unexpected release tag %q", rel.Tag)
	}
	return &rel, nil
}

// setState updates the slot under the lock.
func (m *Manager) setState(state, message string) {
	m.mu.Lock()
	m.state, m.message = state, message
	m.mu.Unlock()
}

// begin claims the update slot.
func (m *Manager) begin(target string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r := m.unsupported(); r != "" {
		return fmt.Errorf("%w: %s", ErrUnsupported, r)
	}
	switch m.state {
	case StateInstalling, StateWaiting, StateRestarting:
		return ErrBusy
	}
	m.state, m.message, m.target, m.lastErr = StateInstalling, "Checking the latest release…", target, ""
	return nil
}

// fail releases the slot with an error message.
func (m *Manager) fail(err error) {
	log.Printf("selfupdate: %v", err)
	m.mu.Lock()
	m.state, m.message, m.lastErr = StateFailed, err.Error(), err.Error()
	m.mu.Unlock()
}

// StartUpdate installs the latest release in the background and restarts
// into it. Without force it refuses when no newer release exists.
func (m *Manager) StartUpdate(ctx context.Context, force bool) error {
	if err := m.begin(""); err != nil {
		return err
	}
	rel, err := m.Check(ctx)
	if err != nil {
		m.fail(err)
		return err
	}
	if !force && !IsNewer(m.launcher.Version, rel.Tag) {
		m.setState(StateIdle, "JellyIDE is up to date.")
		return ErrUpToDate
	}
	m.mu.Lock()
	m.target = rel.Tag
	m.mu.Unlock()
	// The install outlives the HTTP request: keep its values, drop its
	// cancellation.
	go m.install(context.WithoutCancel(ctx), rel)
	return nil
}

// install downloads, verifies and activates rel, then restarts.
func (m *Manager) install(parent context.Context, rel *Release) {
	ctx, cancel := context.WithTimeout(parent, 15*time.Minute)
	defer cancel()

	if err := os.MkdirAll(m.launcher.AppDir, 0o750); err != nil {
		m.fail(fmt.Errorf("create %s: %w", m.launcher.AppDir, err))
		return
	}
	m.setState(StateInstalling, "Downloading "+rel.Tag+"…")
	dir, err := m.download(ctx, rel)
	if err != nil {
		m.fail(err)
		return
	}
	m.setState(StateInstalling, "Verifying "+rel.Tag+"…")
	if err := smokeTest(ctx, dir, rel.Tag); err != nil {
		_ = os.RemoveAll(dir)
		m.fail(err)
		return
	}
	final := m.launcher.versionDir(rel.Tag)
	if final == m.runningDir() {
		_ = os.RemoveAll(dir)
	} else {
		if err := os.RemoveAll(final); err != nil {
			m.fail(fmt.Errorf("replace %s: %w", final, err))
			return
		}
		if err := os.Rename(dir, final); err != nil {
			m.fail(fmt.Errorf("activate %s: %w", rel.Tag, err))
			return
		}
	}
	if err := m.restartInto(rel.Tag); err != nil {
		m.fail(err)
	}
}

// runningDir is the install dir of the running update, or "".
func (m *Manager) runningDir() string {
	if !Launched() {
		return ""
	}
	return m.launcher.versionDir(m.launcher.Version)
}

// restartInto waits for running downloads, points current at version
// ("" for the image version) and triggers the restart.
func (m *Manager) restartInto(version string) error {
	m.mu.Lock()
	gate, restart := m.gate, m.restart
	m.mu.Unlock()
	if restart == nil {
		return errors.New("restart is not wired")
	}
	if gate != nil {
		m.setState(StateWaiting, "Waiting for running downloads to finish…")
		gate.Pause()
		if err := gate.WaitForIdle(m.idleTimeout); err != nil {
			gate.Resume()
			return fmt.Errorf("downloads are still running; try again when they finish: %w", err)
		}
	}
	var err error
	if version == "" {
		err = os.Remove(filepath.Join(m.launcher.AppDir, currentFile))
		if errors.Is(err, os.ErrNotExist) {
			err = nil
		}
	} else {
		err = m.launcher.setInstalled(version)
	}
	if err != nil {
		if gate != nil {
			gate.Resume()
		}
		return fmt.Errorf("activate update: %w", err)
	}
	label := version
	if label == "" {
		label = m.launcher.ImageVersion()
	}
	m.setState(StateRestarting, "Restarting into "+label+"…")
	go func() {
		// Let the status poll see "restarting" before the server stops.
		time.Sleep(m.restartWait)
		restart()
	}()
	return nil
}

// Rollback leaves the installed update and restarts into the image
// version.
func (m *Manager) Rollback() error {
	if m.launcher.Installed() == "" {
		return ErrNoRollback
	}
	if err := m.begin(m.launcher.ImageVersion()); err != nil {
		return err
	}
	if err := m.restartInto(""); err != nil {
		m.fail(err)
		return err
	}
	return nil
}

// smokeTest runs "<dir>/server version" and checks it reports tag.
func smokeTest(ctx context.Context, dir, tag string) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(dir, serverBin), "version") //nolint:gosec // G204 - the binary was just verified against the release checksum
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("the downloaded server does not run on this machine: %w", err)
	}
	if got := strings.TrimSpace(string(out)); got != tag {
		return fmt.Errorf("the downloaded server reports version %q, want %q", got, tag)
	}
	return nil
}

// download fetches and verifies the tarball of rel and unpacks it into a
// staging dir, which it returns.
func (m *Manager) download(ctx context.Context, rel *Release) (string, error) {
	name := m.assetName(rel.Tag)
	var tarball, sums *Asset
	for i := range rel.Assets {
		switch rel.Assets[i].Name {
		case name:
			tarball = &rel.Assets[i]
		case checksumsAsset:
			sums = &rel.Assets[i]
		}
	}
	if tarball == nil {
		return "", fmt.Errorf("release %s has no build for %s/%s (%s)", rel.Tag, m.goos, m.goarch, name)
	}
	if sums == nil {
		return "", fmt.Errorf("release %s has no %s", rel.Tag, checksumsAsset)
	}

	sumData, err := m.fetch(ctx, sums.URL, 1<<20)
	if err != nil {
		return "", err
	}
	want, err := checksumFor(sumData, name)
	if err != nil {
		return "", err
	}

	tmp, err := os.CreateTemp(m.launcher.AppDir, ".download-*.tar.gz")
	if err != nil {
		return "", err
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()
	if err := m.fetchTo(ctx, tarball.URL, tmp, maxBundleBytes); err != nil {
		return "", err
	}
	if err := verifySHA256(tmp.Name(), want); err != nil {
		return "", err
	}
	staging, err := os.MkdirTemp(m.launcher.AppDir, ".staging-")
	if err != nil {
		return "", err
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		_ = os.RemoveAll(staging)
		return "", err
	}
	if err := extractBundle(tmp, staging); err != nil {
		_ = os.RemoveAll(staging)
		return "", err
	}
	return staging, nil
}

// fetch downloads a small file into memory.
func (m *Manager) fetch(ctx context.Context, rawURL string, limit int64) ([]byte, error) {
	var b strings.Builder
	if err := m.fetchTo(ctx, rawURL, &b, limit); err != nil {
		return nil, err
	}
	return []byte(b.String()), nil
}

// fetchTo streams rawURL into w, refusing hosts outside the allowlist and
// bodies over limit bytes.
func (m *Manager) fetchTo(ctx context.Context, rawURL string, w io.Writer, limit int64) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("download: %w", err)
	}
	if m.checkHosts && (u.Scheme != "https" || !isAllowedHost(u.Hostname())) {
		return fmt.Errorf("download: host %q is not a GitHub release host", u.Hostname())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "JellyIDE-updater")
	resp, err := m.client.Do(req)
	if err != nil {
		return fmt.Errorf("download %s: %w", filepath.Base(u.Path), err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: %s", filepath.Base(u.Path), resp.Status)
	}
	n, err := io.Copy(w, io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return fmt.Errorf("download %s: %w", filepath.Base(u.Path), err)
	}
	if n > limit {
		return fmt.Errorf("download %s: larger than %d bytes", filepath.Base(u.Path), limit)
	}
	return nil
}
