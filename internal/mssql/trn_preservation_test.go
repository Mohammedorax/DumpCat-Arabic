package mssql

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dumpcat/internal/dbconn"
	"dumpcat/internal/engine"
	"dumpcat/internal/secret"
	"dumpcat/internal/store"
	"dumpcat/internal/tasklog"
	"github.com/golang-sql/sqlexp"
)

// Model only SQL Server's three responses. All staged files, renames, the
// catalog and the log archiver are real, isolated beneath t.TempDir().
type trnServer struct {
	driver.Conn
	path       string
	failHeader bool
}

func (s *trnServer) Connect(context.Context) (driver.Conn, error) { return s, nil }
func (*trnServer) Driver() driver.Driver                          { return nil }
func (*trnServer) Close() error                                   { return nil }
func (*trnServer) CheckNamedValue(*driver.NamedValue) error       { return nil }

type trnRows struct{ ready bool }

func (*trnRows) Columns() []string {
	return []string{"DatabaseName", "BackupType", "FirstLSN", "LastLSN"}
}
func (*trnRows) Close() error { return nil }
func (r *trnRows) Next(d []driver.Value) error {
	if !r.ready {
		return io.EOF
	}
	r.ready = false
	copy(d, []driver.Value{"qa", int64(2), "1", "10"})
	return nil
}
func (s *trnServer) QueryContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	if strings.HasPrefix(q, "BACKUP LOG ") {
		_, part, ok := strings.Cut(q, "TO DISK = ")
		if !ok {
			return nil, errors.New("missing target")
		}
		_, path, ok := strings.Cut(part, "'")
		if !ok {
			return nil, errors.New("missing path")
		}
		path, _, _ = strings.Cut(path, "'")
		s.path = path
		if err := os.WriteFile(path, []byte("complete transaction log"), 0600); err != nil {
			return nil, err
		}
		msg := args[0].Value.(*sqlexp.ReturnMessage)
		sqlexp.ReturnMessageInit(msg)
		return &trnRows{}, sqlexp.ReturnMessageEnqueue(ctx, msg, sqlexp.MsgNextResultSet{})
	}
	if strings.Contains(q, "HEADERONLY") && !s.failHeader {
		return &trnRows{true}, nil
	}
	return nil, errors.New("no header or history")
}

// Force the copy path even when the temporary directories share a volume.
type trnCopyFiles struct {
	localFiles
	mode string
}

// Change the bytes after the last source read but before destination sync.
type trnCorruptOnClose struct {
	io.ReadCloser
	part string
}

func (f trnCorruptOnClose) Close() error {
	if err := f.ReadCloser.Close(); err != nil {
		return err
	}
	return os.WriteFile(f.part, []byte("evil"), 0600)
}

func (d trnCopyFiles) Open(ctx context.Context, name string) (io.ReadCloser, int64, error) {
	in, n, err := d.localFiles.Open(ctx, name)
	if d.mode == "short-read" {
		n++
	} else if d.mode == "same-size-corruption" && err == nil {
		in = trnCorruptOnClose{in, d.path("staged.trn.part")}
	}
	return in, n, err
}

func TestTRNCopy(t *testing.T) {
	for _, mode := range []string{"success", "short-read", "canceled", "same-size-corruption"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			files := trnCopyFiles{localFiles(root), mode}
			const name = "source.trn"
			src, dst := files.path(name), files.path("staged.trn")
			if err := os.WriteFile(src, []byte("good"), 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if mode == "canceled" {
				cancel()
			}
			err := moveIn(ctx, folder{Files: files}, name, dst, tasklog.Discard())
			if mode == "same-size-corruption" && (err == nil || !strings.Contains(err.Error(), "verification failed")) {
				t.Fatalf("expected readback mismatch, got %v", err)
			}
			if (mode == "success") != (err == nil) {
				t.Fatalf("move result: %v", err)
			}
			kept, removed := src, dst
			if mode == "success" {
				kept, removed = dst, src
			}
			if b, e := os.ReadFile(kept); e != nil || string(b) != "good" {
				t.Fatalf("lost log: %v", e)
			}
			for _, p := range []string{removed, dst + ".part"} {
				if _, err := os.Stat(p); !os.IsNotExist(err) {
					t.Fatalf("unexpected file %s: %v", p, err)
				}
			}
		})
	}
}

func TestTRNPreservation(t *testing.T) {
	for _, mode := range []string{"header", "metadata", "move", "success"} {
		t.Run(mode, func(t *testing.T) {
			must := func(e error) {
				t.Helper()
				if e != nil {
					t.Fatal(e)
				}
			}
			dir := t.TempDir()
			source := filepath.Join(dir, "source")
			stage := filepath.Join(dir, "stage")
			must(os.Mkdir(source, 0700))
			must(os.Mkdir(stage, 0700))
			box, e := secret.Load(filepath.Join(dir, "key"), "")
			must(e)
			st, e := store.Open(filepath.Join(dir, "catalog.db"), box)
			must(e)
			defer st.Close()
			srv := &trnServer{failHeader: mode == "header"}
			db := sql.OpenDB(srv)
			defer db.Close()
			s := &logStream{h: &engine.LogHost{Store: st, JobUUID: "qa", Dir: stage, Log: tasklog.Discard(), Update: func(f func(*engine.LogStatus)) { f(&engine.LogStatus{}) }}}
			in := &instance{ServerInfo: &dbconn.ServerInfo{}, folder: folder{Server: source, Files: localFiles(source)}}
			if mode == "metadata" {
				must(os.WriteFile(filepath.Join(dir, "blocked"), []byte("blocked"), 0600))
				s.h.Dir = filepath.Join(dir, "blocked")
			}
			dest := filepath.Join(stage, "00000001-qa.trn")
			if mode == "move" {
				must(os.Mkdir(dest, 0700))
			}
			err := s.backupLog(context.Background(), db, in, "qa")
			if srv.path == "" {
				t.Fatalf("backup did not run: %v", err)
			}
			if mode == "success" {
				must(err)
				if _, e := os.Stat(srv.path); !os.IsNotExist(e) {
					t.Fatal("old copy still present")
				}
				b, e := os.ReadFile(dest)
				must(e)
				if string(b) != "complete transaction log" {
					t.Fatal("changed log")
				}
				_, e = os.Stat(dest + ".json")
				must(e)
				return
			}
			if err == nil {
				t.Fatal("expected staging failure")
			}
			b, e := os.ReadFile(srv.path)
			if e != nil || string(b) != "complete transaction log" {
				t.Fatalf("original log lost after %s: %v (%v)", mode, e, err)
			}
			if len(s.staged()) != 0 {
				t.Fatal("incomplete log was queued")
			}
		})
	}
}
