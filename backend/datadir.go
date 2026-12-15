package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"syscall"

	"yt-scraper/internal/db"
)

// Default locations. The music dir is often a network share (NFS/SMB);
// SQLite's locking and WAL shared memory are unreliable there, so the
// database and the other application state live in a separate data dir
// that should be a local disk or Docker volume.
const (
	defaultDownloadDir = "/mnt/media/music"
	defaultDataDir     = "/data"
	dbFileName         = "jellyide.db"
	// migratedSuffix is appended to the legacy database in the music dir
	// once it has been copied into the data dir.
	migratedSuffix = ".migrated"
)

// appPaths are the resolved storage locations of one server or CLI run.
type appPaths struct {
	// Music is DOWNLOAD_DIR: the library, downloads and covers.
	Music string
	// Data is DATA_DIR: the database, the managed yt-dlp binary, the
	// SAML key pair and installed JellyIDE updates.
	Data string
	// DB is the SQLite database file inside Data.
	DB string
}

// resolvePaths reads DOWNLOAD_DIR and DATA_DIR, creates both directories
// and moves state left in the music dir by earlier versions into the data
// dir (the database and the default SAML key pair).
func resolvePaths() (appPaths, error) {
	p := appPaths{
		Music: getEnv("DOWNLOAD_DIR", defaultDownloadDir),
		Data:  getEnv("DATA_DIR", defaultDataDir),
	}
	p.DB = filepath.Join(p.Data, dbFileName)

	if err := os.MkdirAll(p.Music, 0o755); err != nil { //nolint:gosec // G301 - shared media library dir, world-readable on purpose
		return p, fmt.Errorf("create download dir %s: %w", p.Music, err)
	}
	if err := os.MkdirAll(p.Data, 0o750); err != nil {
		return p, fmt.Errorf("create data dir %s (set DATA_DIR to a writable local path): %w", p.Data, err)
	}
	if err := migrateLegacyDB(p.Music, p.DB); err != nil {
		return p, err
	}
	migrateLegacySAML(p.Music, p.Data)
	warnIfEphemeral(p.Data)
	return p, nil
}

// migrateLegacyDB moves <music>/jellyide.db into the data dir when the
// data dir has no database yet. The copy is made with VACUUM INTO, so it
// is consistent even with a WAL; the legacy file is then renamed to
// jellyide.db.migrated (kept as a backup, never served by /media).
//
// When the data dir is empty but only the .migrated backup exists, the
// data dir was probably not persisted (e.g. no volume mounted at
// DATA_DIR): the backup is restored, loudly, rather than starting over.
func migrateLegacyDB(musicDir, dbPath string) error {
	if _, err := os.Stat(dbPath); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("stat database %s: %w", dbPath, err)
	}
	legacy := filepath.Join(musicDir, dbFileName)
	if sameFile(legacy, dbPath) {
		return nil
	}

	if fileExists(legacy) {
		log.Printf("Moving the database out of the music dir: %s -> %s", legacy, dbPath)
		if err := db.CopyDatabase(legacy, dbPath); err != nil {
			return fmt.Errorf("move database to the data dir: %w", err)
		}
		if err := os.Rename(legacy, legacy+migratedSuffix); err != nil {
			return fmt.Errorf("database copied to %s, but renaming the old %s failed (remove one of them before restarting): %w", dbPath, legacy, err)
		}
		for _, side := range []string{"-wal", "-shm"} {
			if err := os.Remove(legacy + side); err != nil && !errors.Is(err, os.ErrNotExist) {
				log.Printf("Could not remove %s: %v", legacy+side, err)
			}
		}
		log.Printf("Database moved. The old file is kept as %s and can be deleted once everything works.", legacy+migratedSuffix)
		return nil
	}

	backup := legacy + migratedSuffix
	if fileExists(backup) {
		log.Printf("WARNING: %s has no database, but %s exists: the data dir was not persisted. "+
			"Restoring from the backup. Mount a persistent volume at DATA_DIR (%s).",
			filepath.Dir(dbPath), backup, filepath.Dir(dbPath))
		if err := db.CopyDatabase(backup, dbPath); err != nil {
			return fmt.Errorf("restore database from %s: %w", backup, err)
		}
	}
	return nil
}

// migrateLegacySAML copies the default SAML SP key pair from
// <music>/saml to <data>/saml when the data dir has none, so the IdP
// keeps trusting this SP. Explicit SAML_SP_CERT/SAML_SP_KEY paths are the
// operator's business and are left alone (auth.LoadSAMLConfig reads them).
func migrateLegacySAML(musicDir, dataDir string) {
	if os.Getenv("SAML_SP_CERT") != "" || os.Getenv("SAML_SP_KEY") != "" {
		return
	}
	oldDir := filepath.Join(musicDir, "saml")
	newDir := filepath.Join(dataDir, "saml")
	if sameFile(oldDir, newDir) {
		return
	}
	for _, name := range []string{"sp.crt", "sp.key"} {
		src, dst := filepath.Join(oldDir, name), filepath.Join(newDir, name)
		if !fileExists(src) || fileExists(dst) {
			continue
		}
		if err := os.MkdirAll(newDir, 0o700); err != nil {
			log.Printf("SAML: create %s: %v", newDir, err)
			return
		}
		if err := copyFile(src, dst, 0o600); err != nil {
			log.Printf("SAML: copy %s to %s: %v", src, dst, err)
			continue
		}
		log.Printf("SAML: copied %s to %s", src, dst)
	}
}

// warnIfEphemeral logs a warning when running in a container whose data
// dir is on the container's own filesystem (no volume mounted there): the
// database would be lost when the container is recreated.
func warnIfEphemeral(dataDir string) {
	if !fileExists("/.dockerenv") {
		return
	}
	var root, data syscall.Stat_t
	if syscall.Stat("/", &root) != nil || syscall.Stat(dataDir, &data) != nil {
		return
	}
	if root.Dev == data.Dev {
		log.Printf("WARNING: DATA_DIR %s is not a mounted volume; the database is lost when the container is recreated. "+
			"Mount a volume there (see docker-compose.yml).", dataDir)
	}
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// sameFile reports whether a and b name the same location (both clean to
// the same absolute path).
func sameFile(a, b string) bool {
	aa, err1 := filepath.Abs(a)
	bb, err2 := filepath.Abs(b)
	return err1 == nil && err2 == nil && aa == bb
}

// copyFile copies src to a new file dst with the given mode.
func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src) //nolint:gosec // G304 - fixed file names under the configured music dir
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode) //nolint:gosec // G304 - fixed file names under the configured data dir
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	return out.Close()
}
