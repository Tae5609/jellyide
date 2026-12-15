package selfupdate

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"v1.2.3", "v1.2.3", 0},
		{"v1.2.3", "1.2.3", 0},
		{"v1.2.3", "v1.2.4", -1},
		{"v1.10.0", "v1.9.9", 1},
		{"v1.2", "v1.2.0", 0},
		{"v2.0.0-rc.1", "v2.0.0", -1},
		{"v2.0.0-rc.2", "v2.0.0-rc.1", 1},
		{"dev", "v0.0.1", -1},
		{"v0.0.1", "garbage", 1},
	}
	for _, c := range cases {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
	if !IsNewer("dev", "v1.0.0") || IsNewer("v1.0.0", "dev") || IsNewer("v1.0.0", "v1.0.0") {
		t.Fatal("IsNewer mismatch")
	}
}

func TestParseEnabled(t *testing.T) {
	for _, v := range []string{"", "1", "true", "yes", "anything"} {
		if !ParseEnabled(v) {
			t.Errorf("ParseEnabled(%q) = false", v)
		}
	}
	for _, v := range []string{"0", "false", "NO", " off "} {
		if ParseEnabled(v) {
			t.Errorf("ParseEnabled(%q) = true", v)
		}
	}
}

type entry struct {
	name string
	body string
	mode int64
	typ  byte
}

func makeTarball(t *testing.T, entries []entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		typ := e.typ
		if typ == 0 {
			typ = tar.TypeReg
		}
		mode := e.mode
		if mode == 0 {
			mode = 0o644
		}
		hdr := &tar.Header{Name: e.name, Mode: mode, Size: int64(len(e.body)), Typeflag: typ}
		if typ == tar.TypeSymlink {
			hdr.Size, hdr.Linkname = 0, "/etc/passwd"
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if typ == tar.TypeReg {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// validBundle is a bundle whose "server" is a script printing tag.
func validBundle(t *testing.T, tag string) []byte {
	return makeTarball(t, []entry{
		{name: "server", body: "#!/bin/sh\necho " + tag + "\n", mode: 0o755},
		{name: "update_metadata.py", body: "# helper\n"},
		{name: "frontend/build/index.html", body: "<!doctype html>"},
	})
}

func TestExtractBundle(t *testing.T) {
	dest := t.TempDir()
	if err := extractBundle(bytes.NewReader(validBundle(t, "v1.0.0")), dest); err != nil {
		t.Fatalf("extractBundle: %v", err)
	}
	info, err := os.Stat(filepath.Join(dest, "server"))
	if err != nil || info.Mode()&0o100 == 0 {
		t.Fatalf("server not executable: %v %v", info, err)
	}
}

func TestExtractBundleRejectsUnsafeEntries(t *testing.T) {
	for name, entries := range map[string][]entry{
		"traversal": {{name: "../evil", body: "x"}},
		"absolute":  {{name: "/etc/evil", body: "x"}},
		"symlink":   {{name: "link", typ: tar.TypeSymlink}},
		"missing":   {{name: "server", body: "x", mode: 0o755}},
	} {
		t.Run(name, func(t *testing.T) {
			if err := extractBundle(bytes.NewReader(makeTarball(t, entries)), t.TempDir()); err == nil {
				t.Fatal("want an error")
			}
		})
	}
}

func TestChecksumFor(t *testing.T) {
	sum := strings.Repeat("ab", 32)
	data := []byte(sum + "  a.tar.gz\n" + strings.Repeat("cd", 32) + " *b.tar.gz\n")
	if got, err := checksumFor(data, "a.tar.gz"); err != nil || got != sum {
		t.Fatalf("a: %q %v", got, err)
	}
	if _, err := checksumFor(data, "b.tar.gz"); err != nil {
		t.Fatalf("b: %v", err)
	}
	if _, err := checksumFor(data, "c.tar.gz"); err == nil {
		t.Fatal("c: want an error")
	}
}

// fakeRelease serves a GitHub-like latest release for tag.
type fakeRelease struct {
	srv      *httptest.Server
	tag      string
	bundle   []byte
	sumsBody string
}

func newFakeRelease(t *testing.T, tag string, bundle []byte, arch string) *fakeRelease {
	t.Helper()
	f := &fakeRelease{tag: tag, bundle: bundle}
	asset := fmt.Sprintf("jellyide_%s_linux_%s.tar.gz", tag, arch)
	h := sha256.Sum256(bundle)
	f.sumsBody = hex.EncodeToString(h[:]) + "  " + asset + "\n"
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/o/r/releases/latest", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"tag_name": tag,
			"html_url": "https://example.invalid/" + tag,
			"body":     "notes",
			"assets": []map[string]interface{}{
				{"name": asset, "browser_download_url": f.srv.URL + "/dl/bundle"},
				{"name": "checksums.txt", "browser_download_url": f.srv.URL + "/dl/sums"},
			},
		})
	})
	mux.HandleFunc("/dl/bundle", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(f.bundle) })
	mux.HandleFunc("/dl/sums", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(f.sumsBody)) })
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

type stubGate struct {
	mu                    sync.Mutex
	paused, resumed, busy bool
}

func (g *stubGate) Pause()  { g.mu.Lock(); g.paused = true; g.mu.Unlock() }
func (g *stubGate) Resume() { g.mu.Lock(); g.resumed = true; g.mu.Unlock() }
func (g *stubGate) WaitForIdle(time.Duration) error {
	if g.busy {
		return errors.New("busy")
	}
	return nil
}

func newTestManager(t *testing.T, version string, f *fakeRelease) (*Manager, chan struct{}, *stubGate) {
	t.Helper()
	t.Setenv(envLaunched, "")
	l := NewLauncher(t.TempDir(), version)
	m := NewManager(l, "o/r", true)
	m.apiBase = f.srv.URL
	m.client = f.srv.Client()
	m.checkHosts = false
	m.goos, m.goarch = "linux", runtime.GOARCH
	m.restartWait = 0
	restarted := make(chan struct{}, 1)
	m.SetRestart(func() { restarted <- struct{}{} })
	g := &stubGate{}
	m.SetGate(g)
	return m, restarted, g
}

func waitState(t *testing.T, m *Manager, want string) Status {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		st := m.Status()
		if st.State == want {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("state = %q (%s), want %q", m.Status().State, m.Status().Message, want)
	return Status{}
}

func TestUpdateInstallsAndRestarts(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("bundle smoke test runs a shell script")
	}
	f := newFakeRelease(t, "v1.1.0", validBundle(t, "v1.1.0"), runtime.GOARCH)
	m, restarted, g := newTestManager(t, "v1.0.0", f)

	st := m.Status()
	if !st.Supported || st.UpdateAvailable {
		t.Fatalf("before check: %+v", st)
	}
	if err := m.StartUpdate(context.Background(), false); err != nil {
		t.Fatalf("StartUpdate: %v", err)
	}
	select {
	case <-restarted:
	case <-time.After(10 * time.Second):
		t.Fatalf("no restart; status %+v", m.Status())
	}
	st = waitState(t, m, StateRestarting)
	if st.Target != "v1.1.0" || !g.paused {
		t.Fatalf("status %+v paused=%v", st, g.paused)
	}
	if got := m.launcher.Installed(); got != "v1.1.0" {
		t.Fatalf("current = %q", got)
	}
	if _, err := os.Stat(filepath.Join(m.launcher.AppDir, "v1.1.0", "frontend", "build", "index.html")); err != nil {
		t.Fatalf("bundle not installed: %v", err)
	}
	if !m.Status().CanRollback {
		t.Fatal("rollback should be available after an update")
	}
}

func TestUpdateRefusesWhenUpToDate(t *testing.T) {
	f := newFakeRelease(t, "v1.0.0", validBundle(t, "v1.0.0"), runtime.GOARCH)
	m, _, _ := newTestManager(t, "v1.0.0", f)
	if err := m.StartUpdate(context.Background(), false); !errors.Is(err, ErrUpToDate) {
		t.Fatalf("err = %v, want ErrUpToDate", err)
	}
	if st := m.Status(); st.State != StateIdle {
		t.Fatalf("state = %s", st.State)
	}
}

func TestUpdateRejectsChecksumMismatch(t *testing.T) {
	f := newFakeRelease(t, "v1.1.0", validBundle(t, "v1.1.0"), runtime.GOARCH)
	f.sumsBody = strings.Repeat("00", 32) + "  " + fmt.Sprintf("jellyide_v1.1.0_linux_%s.tar.gz", runtime.GOARCH) + "\n"
	m, restarted, _ := newTestManager(t, "v1.0.0", f)
	if err := m.StartUpdate(context.Background(), false); err != nil {
		t.Fatalf("StartUpdate: %v", err)
	}
	st := waitState(t, m, StateFailed)
	if !strings.Contains(st.LastError, "checksum") {
		t.Fatalf("last error = %q", st.LastError)
	}
	select {
	case <-restarted:
		t.Fatal("restarted after a bad checksum")
	default:
	}
	if m.launcher.Installed() != "" {
		t.Fatal("current set after a bad checksum")
	}
}

func TestUpdateRejectsWrongVersionBinary(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("bundle smoke test runs a shell script")
	}
	f := newFakeRelease(t, "v1.1.0", validBundle(t, "v0.0.1"), runtime.GOARCH)
	m, _, _ := newTestManager(t, "v1.0.0", f)
	if err := m.StartUpdate(context.Background(), false); err != nil {
		t.Fatalf("StartUpdate: %v", err)
	}
	st := waitState(t, m, StateFailed)
	if !strings.Contains(st.LastError, "reports version") {
		t.Fatalf("last error = %q", st.LastError)
	}
}

func TestUpdateWaitsForDownloads(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("bundle smoke test runs a shell script")
	}
	f := newFakeRelease(t, "v1.1.0", validBundle(t, "v1.1.0"), runtime.GOARCH)
	m, _, g := newTestManager(t, "v1.0.0", f)
	g.busy = true
	if err := m.StartUpdate(context.Background(), false); err != nil {
		t.Fatalf("StartUpdate: %v", err)
	}
	st := waitState(t, m, StateFailed)
	if !strings.Contains(st.LastError, "downloads are still running") || !g.resumed {
		t.Fatalf("last error = %q resumed=%v", st.LastError, g.resumed)
	}
	if m.launcher.Installed() != "" {
		t.Fatal("current set while downloads were running")
	}
}

func TestUpdateUnsupportedForDevBuild(t *testing.T) {
	f := newFakeRelease(t, "v1.1.0", validBundle(t, "v1.1.0"), runtime.GOARCH)
	m, _, _ := newTestManager(t, DevVersion, f)
	if st := m.Status(); st.Supported || st.Reason == "" {
		t.Fatalf("status %+v", st)
	}
	if err := m.StartUpdate(context.Background(), false); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("err = %v, want ErrUnsupported", err)
	}
}

func TestRollback(t *testing.T) {
	f := newFakeRelease(t, "v1.1.0", validBundle(t, "v1.1.0"), runtime.GOARCH)
	m, restarted, _ := newTestManager(t, "v1.0.0", f)
	if err := m.Rollback(); !errors.Is(err, ErrNoRollback) {
		t.Fatalf("err = %v, want ErrNoRollback", err)
	}
	if err := m.launcher.setInstalled("v1.1.0"); err != nil {
		t.Fatal(err)
	}
	if err := m.Rollback(); err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	select {
	case <-restarted:
	case <-time.After(5 * time.Second):
		t.Fatal("no restart")
	}
	if m.launcher.Installed() != "" {
		t.Fatal("current still set after rollback")
	}
}

func TestExecInstalled(t *testing.T) {
	t.Setenv(envLaunched, "")
	t.Setenv(envImageBin, "/image/server")
	wd, _ := os.Getwd()
	t.Setenv(envImageDir, wd)
	t.Cleanup(func() { _ = os.Chdir(wd) })

	var gotBin string
	var gotEnv []string
	execFunc = func(bin string, _ []string, env []string) error {
		gotBin, gotEnv = bin, env
		return errors.New("stub exec")
	}
	t.Cleanup(func() { execFunc = defaultExec })

	app := t.TempDir()
	l := NewLauncher(app, "v1.0.0")

	// Nothing installed: nothing to do.
	if err := l.ExecInstalled(); err != nil || gotBin != "" {
		t.Fatalf("no update: err=%v bin=%q", err, gotBin)
	}

	// A newer installed update is started.
	dir := filepath.Join(app, "v1.1.0")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "server"), []byte("x"), 0o700); err != nil { //nolint:gosec // G306 - fake binary
		t.Fatal(err)
	}
	if err := l.setInstalled("v1.1.0"); err != nil {
		t.Fatal(err)
	}
	if err := l.ExecInstalled(); err == nil {
		t.Fatal("want the stub exec error")
	}
	if gotBin != filepath.Join(dir, "server") {
		t.Fatalf("exec %q", gotBin)
	}
	joined := strings.Join(gotEnv, "\n")
	if !strings.Contains(joined, envLaunched+"=v1.1.0") || !strings.Contains(joined, envImageVersion+"=v1.0.0") {
		t.Fatalf("env missing launcher markers")
	}

	// A newer image drops the older update.
	gotBin = ""
	newer := NewLauncher(app, "v1.2.0")
	if err := newer.ExecInstalled(); err != nil || gotBin != "" {
		t.Fatalf("newer image: err=%v bin=%q", err, gotBin)
	}
	if newer.Installed() != "" {
		t.Fatal("stale update pointer kept")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("stale update dir kept")
	}
}
