package selfupdate

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// maxBundleBytes caps the compressed tarball; maxUnpackedBytes caps what
// it may expand to.
const (
	maxBundleBytes   = 200 << 20
	maxUnpackedBytes = 600 << 20
)

// requiredFiles must be present in every bundle.
var requiredFiles = []string{serverBin, "update_metadata.py", "frontend/build/index.html"}

// ErrChecksumMismatch is returned when a download does not match
// checksums.txt.
var ErrChecksumMismatch = errors.New("selfupdate: sha256 checksum mismatch")

// allowedHosts is the fixed set of hosts updates are downloaded from;
// every redirect hop is checked against it.
var allowedHosts = map[string]bool{
	"api.github.com":                       true,
	"github.com":                           true,
	"objects.githubusercontent.com":        true,
	"release-assets.githubusercontent.com": true,
}

func isAllowedHost(host string) bool {
	return allowedHosts[strings.ToLower(host)]
}

// newHTTPClient builds the updater client: generous timeout for the
// tarball, https-only redirects inside the allowlist.
func newHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 10 * time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if req.URL.Scheme != "https" || !isAllowedHost(req.URL.Hostname()) {
				return fmt.Errorf("redirect to %q outside the release allowlist", req.URL.Host)
			}
			return nil
		},
	}
}

// checksumFor returns the sha256 listed for name in a sha256sum-style file.
func checksumFor(sums []byte, name string) (string, error) {
	sc := bufio.NewScanner(strings.NewReader(string(sums)))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) != 2 {
			continue
		}
		if strings.TrimPrefix(fields[1], "*") != name {
			continue
		}
		digest := strings.ToLower(fields[0])
		if _, err := hex.DecodeString(digest); err != nil || len(digest) != sha256.Size*2 {
			return "", fmt.Errorf("selfupdate: malformed checksum for %s", name)
		}
		return digest, nil
	}
	return "", fmt.Errorf("selfupdate: %s is not listed in %s", name, checksumsAsset)
}

// verifySHA256 checks the file at p against the hex digest want.
func verifySHA256(p, want string) error {
	f, err := os.Open(p) //nolint:gosec // G304 - a temp file created by the updater
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		return ErrChecksumMismatch
	}
	return nil
}

// extractBundle unpacks a gzip tarball into dest. Only regular files and
// directories with relative, non-escaping names are accepted; the result
// must contain the requiredFiles.
func extractBundle(r io.Reader, dest string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return fmt.Errorf("selfupdate: open bundle: %w", err)
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	var total int64
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("selfupdate: read bundle: %w", err)
		}
		name := path.Clean(strings.TrimPrefix(hdr.Name, "./"))
		if name == "." {
			continue
		}
		if path.IsAbs(name) || name == ".." || strings.HasPrefix(name, "../") {
			return fmt.Errorf("selfupdate: bundle entry %q escapes the install dir", hdr.Name)
		}
		target := filepath.Join(dest, filepath.FromSlash(name))
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o750); err != nil {
				return err
			}
		case tar.TypeReg:
			total += hdr.Size
			if hdr.Size < 0 || total > maxUnpackedBytes {
				return errors.New("selfupdate: bundle too large")
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
				return err
			}
			mode := os.FileMode(0o644)
			if hdr.Mode&0o111 != 0 {
				mode = 0o755
			}
			f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode) //nolint:gosec // G304 - target is confined to dest above
			if err != nil {
				return err
			}
			if _, err := io.CopyN(f, tr, hdr.Size); err != nil {
				_ = f.Close()
				return fmt.Errorf("selfupdate: unpack %s: %w", name, err)
			}
			if err := f.Close(); err != nil {
				return err
			}
		default:
			return fmt.Errorf("selfupdate: bundle entry %q has an unsupported type", hdr.Name)
		}
	}
	for _, req := range requiredFiles {
		if _, err := os.Stat(filepath.Join(dest, filepath.FromSlash(req))); err != nil {
			return fmt.Errorf("selfupdate: bundle is missing %s", req)
		}
	}
	return os.Chmod(filepath.Join(dest, serverBin), 0o755) //nolint:gosec // G302 - the server binary must be executable
}
