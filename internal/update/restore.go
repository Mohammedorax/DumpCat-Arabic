package update

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"

	"modernc.org/sqlite"
)

// RestoreDB validates a standalone VACUUM INTO snapshot before touching the
// destination. SQLite owns both the write transaction and recovery of any
// committed WAL frames. Never detach sidecars or rename an open database.
func RestoreDB(dbPath, snapshot string) error {
	return restoreWithIntent(dbPath, snapshot, nil)
}

// prepare persists manual rollback intent only after snapshot validation,
// before the first possible modification to the live database.
func restoreWithIntent(dbPath, snapshot string, prepare func() error) error {
	info, err := os.Stat(snapshot)
	if err != nil {
		return fmt.Errorf("database snapshot: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return errors.New("invalid database snapshot")
	}
	if dest, err := os.Stat(dbPath); err == nil && os.SameFile(info, dest) {
		return errors.New("snapshot is the live database")
	}
	// Validate and consume the same private bytes even if the source is replaced.
	dir, err := os.MkdirTemp(filepath.Dir(dbPath), ".rollback-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	staged := filepath.Join(dir, "snapshot.db")
	if err := copyFile(snapshot, staged, 0600); err != nil {
		return err
	}
	src, err := restoreURI(staged, "mode=ro&immutable=1")
	if err != nil {
		return err
	}
	if err := validateRestore(src); err != nil {
		return fmt.Errorf("invalid database snapshot: %w", err)
	}

	if prepare != nil {
		if err := prepare(); err != nil {
			return err
		}
	}

	// Never attach leftover recovery files to a newly created destination.
	if _, err := os.Stat(dbPath); errors.Is(err, os.ErrNotExist) {
		for _, suffix := range []string{"-wal", "-shm", "-journal"} {
			if _, err := os.Lstat(dbPath + suffix); !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("cannot create database with unresolved recovery file %s", suffix)
			}
		}
		f, err := os.OpenFile(dbPath, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if err != nil {
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
	}
	dst, err := restoreURI(dbPath, "mode=rw&_pragma=busy_timeout(1500)&_pragma=synchronous(FULL)")
	if err != nil {
		return err
	}
	db, err := sql.Open("sqlite", dst)
	if err != nil {
		return err
	}
	defer db.Close()
	conn, err := db.Conn(context.Background())
	if err != nil {
		return err
	}
	defer conn.Close()
	return restorePages(conn, src)
}

func restoreURI(path, query string) (string, error) {
	p, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	p = filepath.ToSlash(p)
	if runtime.GOOS == "windows" {
		p = "/" + p
	}
	u := url.URL{Scheme: "file", Path: p, RawQuery: query}
	return u.String(), nil
}

func validateRestore(src string) error {
	db, err := sql.Open("sqlite", src)
	if err != nil {
		return err
	}
	defer db.Close()
	var status string
	if err := db.QueryRow("PRAGMA integrity_check").Scan(&status); err != nil {
		return err
	}
	if status != "ok" {
		return errors.New("SQLite integrity check failed")
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM sqlite_schema WHERE type='table' AND name IN ('users','jobs','runs')").Scan(&count); err != nil {
		return err
	}
	if count != 3 {
		return errors.New("missing application tables in rollback snapshot")
	}
	return nil
}

func restorePages(conn *sql.Conn, src string) error {
	// Acquire and keep SQLite's exclusive lock across the backup operation.
	// This must run after shutdown, never alongside another active writer.
	if _, err := conn.ExecContext(context.Background(), "PRAGMA locking_mode=EXCLUSIVE; BEGIN EXCLUSIVE; COMMIT"); err != nil {
		return err
	}
	return conn.Raw(func(c any) error {
		driver, ok := c.(interface {
			NewRestore(string) (*sqlite.Backup, error)
		})
		if !ok {
			return errors.New("SQLite restore unavailable")
		}
		b, err := driver.NewRestore(src)
		if err != nil {
			return err
		}
		more, stepErr := b.Step(-1)
		finishErr := b.Finish()
		if more && stepErr == nil {
			stepErr = errors.New("incomplete database restore")
		}
		return errors.Join(stepErr, finishErr)
	})
}
