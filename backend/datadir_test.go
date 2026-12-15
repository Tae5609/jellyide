package main

import (
	"os"
	"path/filepath"
	"testing"

	"yt-scraper/internal/db"
)

// seedLegacyDB creates a real database with one row in the music dir.
func seedLegacyDB(t *testing.T, path string) {
	t.Helper()
	database, err := db.NewDB(path)
	if err != nil {
		t.Fatalf("seed db: %v", err)
	}
	if _, err := database.Exec("INSERT INTO settings (key, value) VALUES ('legacy_marker', 'yes')"); err != nil {
		t.Fatalf("seed row: %v", err)
	}
	if err := database.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}

func readMarker(t *testing.T, path string) string {
	t.Helper()
	database, err := db.NewDB(path)
	if err != nil {
		t.Fatalf("open migrated db: %v", err)
	}
	defer func() { _ = database.Close() }()
	var v string
	if err := database.Get(&v, "SELECT value FROM settings WHERE key = 'legacy_marker'"); err != nil {
		t.Fatalf("marker: %v", err)
	}
	return v
}

func TestResolvePathsMovesLegacyDatabase(t *testing.T) {
	music, data := t.TempDir(), filepath.Join(t.TempDir(), "data")
	t.Setenv("DOWNLOAD_DIR", music)
	t.Setenv("DATA_DIR", data)
	legacy := filepath.Join(music, "jellyide.db")
	seedLegacyDB(t, legacy)

	p, err := resolvePaths()
	if err != nil {
		t.Fatalf("resolvePaths: %v", err)
	}
	if p.DB != filepath.Join(data, "jellyide.db") {
		t.Fatalf("DB = %s", p.DB)
	}
	if got := readMarker(t, p.DB); got != "yes" {
		t.Fatalf("marker = %q, want the legacy row", got)
	}
	if fileExists(legacy) {
		t.Fatal("legacy database still in the music dir")
	}
	if !fileExists(legacy + migratedSuffix) {
		t.Fatal("legacy backup missing")
	}

	// A second start leaves everything alone.
	if _, err := resolvePaths(); err != nil {
		t.Fatalf("second resolvePaths: %v", err)
	}
}

func TestResolvePathsRestoresFromBackupWhenDataDirLost(t *testing.T) {
	music, data := t.TempDir(), filepath.Join(t.TempDir(), "data")
	t.Setenv("DOWNLOAD_DIR", music)
	t.Setenv("DATA_DIR", data)
	seedLegacyDB(t, filepath.Join(music, "jellyide.db"+migratedSuffix))

	p, err := resolvePaths()
	if err != nil {
		t.Fatalf("resolvePaths: %v", err)
	}
	if got := readMarker(t, p.DB); got != "yes" {
		t.Fatalf("marker = %q, want the backup restored", got)
	}
}

func TestResolvePathsSameDirIsNoop(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DOWNLOAD_DIR", dir)
	t.Setenv("DATA_DIR", dir)
	seedLegacyDB(t, filepath.Join(dir, "jellyide.db"))
	if _, err := resolvePaths(); err != nil {
		t.Fatalf("resolvePaths: %v", err)
	}
	if !fileExists(filepath.Join(dir, "jellyide.db")) || fileExists(filepath.Join(dir, "jellyide.db"+migratedSuffix)) {
		t.Fatal("database moved although DATA_DIR equals DOWNLOAD_DIR")
	}
}

func TestMigrateLegacySAML(t *testing.T) {
	music, data := t.TempDir(), t.TempDir()
	t.Setenv("SAML_SP_CERT", "")
	t.Setenv("SAML_SP_KEY", "")
	if err := os.MkdirAll(filepath.Join(music, "saml"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"sp.crt", "sp.key"} {
		if err := os.WriteFile(filepath.Join(music, "saml", n), []byte(n), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	migrateLegacySAML(music, data)
	for _, n := range []string{"sp.crt", "sp.key"} {
		got, err := os.ReadFile(filepath.Join(data, "saml", n)) //nolint:gosec // G304 - test temp dir
		if err != nil || string(got) != n {
			t.Fatalf("%s: %q, %v", n, got, err)
		}
	}
}
