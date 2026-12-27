package runner

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"dumpcat/internal/engine"
	"dumpcat/internal/folderpack"
	"dumpcat/internal/pipeline"
	"dumpcat/internal/storage"
	"dumpcat/internal/store"
	"dumpcat/internal/tasklog"
)

func TestSQLBundleRoundTrip(t *testing.T) {
	for _, format := range []string{"zip", "7z"} {
		t.Run(format, func(t *testing.T) {
			if format == "7z" && runtime.GOOS != "windows" {
				if _, err := exec.LookPath("7z"); err != nil {
					t.Skip("7z not installed")
				}
			}
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			ctx := context.Background()
			pass := ""
			if format == "zip" {
				pass = NewUUID()
			}
			work, root := t.TempDir(), t.TempDir()
			raw, err := newDirSink(filepath.Join(work, "bak"), pipeline.ChainOptions{Compression: pipeline.CompNone})
			must(err)
			dest, err := newDirSink(filepath.Join(root, "data"), pipeline.ChainOptions{Compression: pipeline.CompNone, Passphrase: pass})
			must(err)
			run := &store.Run{Method: store.MethodMSSQL, DirName: "qa-full", Meta: map[string]any{}, Encrypted: pass != ""}
			payload := map[string][]byte{"db-one.bak": []byte("بيانات عربية"), "db-two.bak": bytes.Repeat([]byte{1, 2, 0, 0xff}, 4096)}
			for name, b := range payload {
				db := "sql-" + name
				run.Databases = append(run.Databases, store.DBEntry{Name: db, File: name})
				w, e := raw.Create(name, engine.FileOpts{Kind: "bak", Database: db})
				must(e)
				_, e = w.Write(b)
				must(e)
				must(w.Close())
			}
			job := &store.Job{Threads: 2, Options: store.JobOptions{SQLBundle: format}}
			index, e := bundleIndex(run.Databases, raw.Files())
			must(e)
			plain := filepath.Join(t.TempDir(), "check."+format)
			must(folderpack.PackBAKs(ctx, raw.dir, plain, index, 1, 2))
			must(folderpack.CheckBAKs(ctx, plain, index, ""))
			ix := index["db-one.bak"]
			ix.SHA256 = index["db-two.bak"].SHA256
			index["db-one.bak"] = ix
			if e = folderpack.CheckBAKs(ctx, plain, index, ""); e == nil {
				t.Fatal("wrong internal digest accepted")
			}
			delete(index, "db-one.bak")
			if e = folderpack.CheckBAKs(ctx, plain, index, ""); e == nil {
				t.Fatal("unexpected entry accepted")
			}
			size, e := buildSQLBundle(ctx, job, run, raw, dest, work, folderpack.PackBAKs)
			must(e)
			run.Files = dest.Files()
			if len(run.Files) != 1 || size != int64(len(payload["db-one.bak"])+len(payload["db-two.bak"])) {
				t.Fatal("unified archive size or count")
			}
			sm := storage.NewManager(nil, t.TempDir(), func() string { return "" }, func() []string { return nil })
			bk, e := sm.Get(&store.Storage{Type: "local", Config: map[string]string{"path": root}})
			must(e)
			src := &restoreSource{r: &Runner{Storage: sm}, task: &Task{}, run: run, loc: &store.RunLocation{Path: "data"}, backend: bk, pass: pass, lg: tasklog.Discard()}
			part, e := src.prepareSQL(ctx, t.TempDir())
			must(e)
			for name, b := range payload {
				f, ok := part.Files()[name]
				if !ok {
					t.Fatal(name)
				}
				rd, done, e := part.Open(ctx, f)
				must(e)
				got, e := io.ReadAll(rd)
				must(e)
				must(done(true))
				if !bytes.Equal(got, b) {
					t.Fatal("unpacked BAK differs")
				}
			}
			if pass != "" {
				src.pass = "incorrect"
				if _, e = src.prepareSQL(ctx, t.TempDir()); e == nil {
					t.Fatal("wrong password accepted")
				}
				src.pass = pass
			}
			must(os.Truncate(filepath.Join(dest.dir, run.Files[0].Name), 12))
			if _, e = src.prepareSQL(ctx, t.TempDir()); e == nil {
				t.Fatal("truncated archive accepted")
			}
			if entries, e := os.ReadDir(raw.dir); e != nil || len(entries) != 0 {
				t.Fatal("staging copies left behind")
			}
			if _, e := os.Stat(filepath.Join(work, "OraxBAK-"+run.DirName+"."+format)); !os.IsNotExist(e) {
				t.Fatal("plaintext work archive left behind")
			}
			if _, e = buildSQLBundle(ctx, job, run, raw, dest, work, folderpack.PackBAKs); e == nil {
				t.Fatal("missing staged file accepted")
			}
		})
	}
}

func TestSQLBundleCleanup(t *testing.T) {
	ctx := context.Background()
	var pending nativeSet
	count := 0
	ok := func() error { return nil }
	remove := func(context.Context) error { count++; return nil }
	pending.hold("one.bak", ok, remove)
	run := &store.Run{Databases: []store.DBEntry{{Name: "one"}}, Status: store.StatusSuccess, VerifyStatus: "ok"}
	lg := tasklog.Discard()
	_ = pending.release(ctx, run, false, lg)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_ = pending.release(canceled, run, true, lg)
	run.Status = store.StatusPartial
	_ = pending.release(ctx, run, true, lg)
	run.Status = store.StatusSuccess
	run.VerifyStatus = "failed"
	_ = pending.release(ctx, run, true, lg)
	run.VerifyStatus = "ok"
	run.Databases = append(run.Databases, store.DBEntry{Name: "two"})
	if err := pending.release(ctx, run, true, lg); err == nil {
		t.Error("cleanup mismatch reported as successful")
	}
	if count != 0 {
		t.Fatal("premature cleanup")
	}
	pending.hold("two.bak", func() error { return os.ErrNotExist }, remove)
	if err := pending.release(ctx, run, true, lg); err == nil || count != 0 {
		t.Fatal("deleted files before validating the entire set")
	}
	pending.files[1].check = ok
	pending.files[0].remove = func(context.Context) error { return os.ErrPermission }
	if err := pending.release(ctx, run, true, lg); err == nil || count != 0 {
		t.Fatal("continued after a failed deletion")
	}
	pending.files[0].remove = remove
	if err := pending.release(ctx, run, true, lg); err != nil || count != 2 {
		t.Fatal("cleanup after verification failed")
	}
}
