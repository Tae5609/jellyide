package db

import (
	"errors"
	"fmt"
	"os"

	"github.com/jmoiron/sqlx"
)

// CopyDatabase writes a consistent copy of the SQLite database at src to
// dst with VACUUM INTO. The copy includes everything committed to src,
// WAL frames included, and works across filesystems (an NFS music share
// to a local data volume). dst must not exist yet; on failure a partial
// dst is removed.
func CopyDatabase(src, dst string) error {
	if _, err := os.Stat(dst); err == nil {
		return fmt.Errorf("db: copy target %s already exists", dst)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	conn, err := sqlx.Open("sqlite", src)
	if err != nil {
		return fmt.Errorf("db: open %s: %w", src, err)
	}
	defer func() { _ = conn.Close() }()
	conn.SetMaxOpenConns(1)
	if _, err := conn.Exec("PRAGMA busy_timeout = 5000;"); err != nil {
		return fmt.Errorf("db: open %s: %w", src, err)
	}
	if _, err := conn.Exec("VACUUM INTO ?", dst); err != nil {
		_ = os.Remove(dst)
		return fmt.Errorf("db: copy %s to %s: %w", src, dst, err)
	}
	return nil
}
