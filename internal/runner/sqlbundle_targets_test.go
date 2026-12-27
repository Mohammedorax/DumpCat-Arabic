package runner

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dumpcat/internal/engine"
	"dumpcat/internal/folderpack"
	"dumpcat/internal/pipeline"
	"dumpcat/internal/secret"
	"dumpcat/internal/storage"
	"dumpcat/internal/store"
	"dumpcat/internal/tasklog"
)

func TestSQLBundleDestinationReadback(t *testing.T) {
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	work := t.TempDir()
	box, err := secret.Load(filepath.Join(work, "key"), "")
	must(err)
	db, err := store.Open(filepath.Join(work, "catalog.db"), box)
	must(err)
	defer db.Close()
	sm := storage.NewManager(db, filepath.Join(work, "rclone"), func() string { return "" }, func() []string { return nil })
	r := &Runner{Store: db, Storage: sm}
	run := &store.Run{UUID: NewUUID(), Type: store.TypeFull, Method: store.MethodMSSQL, JobSlug: "sql", DirName: "qa", Meta: map[string]any{},
		Databases: []store.DBEntry{{Name: "المخزون", File: "db-a.bak"}}, Status: store.StatusRunning}
	must(db.CreateRun(run))
	var targets []*targetCtx
	for _, name := range []string{"primary", "secondary"} {
		disk := &store.Storage{Name: name, Type: "local", Config: map[string]string{"path": t.TempDir()}}
		must(db.CreateStorage(disk))
		backend, err := sm.Get(disk)
		must(err)
		loc := &store.RunLocation{RunID: run.ID, Path: run.RelDir(), StorageID: &disk.ID, StorageName: name, StorageType: "local", Status: store.LocOK}
		must(db.AddLocation(loc))
		targets = append(targets, &targetCtx{st: disk, loc: loc, backend: backend})
	}
	raw, err := newDirSink(filepath.Join(work, "raw"), pipeline.ChainOptions{Compression: pipeline.CompNone})
	must(err)
	f, err := raw.Create("db-a.bak", engine.FileOpts{Kind: "bak", Database: "المخزون"})
	must(err)
	_, err = f.Write([]byte("البيانات"))
	must(err)
	must(f.Close())
	first := targets[0].backend.LocalPath(run.RelDir())
	dest, err := newDirSink(first, pipeline.ChainOptions{Compression: pipeline.CompNone})
	must(err)
	_, err = buildSQLBundle(ctx, &store.Job{Options: store.JobOptions{SQLBundle: "zip"}}, run, raw, dest, work, folderpack.PackBAKs)
	must(err)
	run.Files = dest.Files()
	must(db.UpdateRun(run))
	run, err = db.GetRun(run.ID)
	must(err)
	m := r.manifest(run, &store.Server{Name: "SQL"}, "mssql", time.Now())
	m.Engine = store.EngineMSSQL
	manifest, err := json.Marshal(m)
	must(err)
	must(os.WriteFile(filepath.Join(first, "manifest.json"), manifest, 0600))
	second := targets[1]
	copyToSecond := func() {
		must(second.backend.UploadDir(ctx, first, run.RelDir(), &storage.Op{Log: tasklog.Discard()}))
		second.loc.Status, second.loc.Error = store.LocOK, ""
	}
	check := func() error {
		return r.checkBundleTargets(ctx, &Task{}, run, targets, manifest, work, tasklog.Discard())
	}
	copyToSecond()
	must(check())
	if targets[0].loc.Status != store.LocOK || second.loc.Status != store.LocOK {
		t.Fatalf("valid copies rejected: %s %s", targets[0].loc.Error, second.loc.Error)
	}
	// Later scheduled checks must flag missing, corrupt and swapped recovery
	// indexes even when the bytes of the archive remain intact.
	verify := func() bool { return r.verifyRun(ctx, &Task{}, run.ID, 0, tasklog.Discard()) }
	if !verify() {
		t.Fatal("valid archive failed a periodic check")
	}
	path := second.backend.LocalPath(run.RelDir() + "/manifest.json")
	must(os.Remove(path))
	if verify() {
		t.Error("periodic check accepted missing manifest")
	}
	altered := m
	altered.UUID = NewUUID()
	swapped, err := json.Marshal(altered)
	must(err)
	for _, bad := range [][]byte{[]byte("corrupt"), swapped} {
		must(os.WriteFile(path, bad, 0600))
		if verify() {
			t.Error("periodic check accepted wrong manifest")
		}
	}
	must(os.WriteFile(path, manifest, 0600))
	if !verify() {
		t.Fatal("repair not recognized")
	}
	// Save the digest recorded by the backup and distinguish damage to
	// descriptive fields as well as changes to the database mappings.
	must(db.UpdateRun(run))
	note := m
	note.JobName = "altered"
	alteredBytes, err := json.Marshal(note)
	must(err)
	must(os.WriteFile(path, alteredBytes, 0600))
	if verify() {
		t.Fatal("changed manifest digest went unnoticed")
	}
	must(os.WriteFile(path, manifest, 0600))
	if !verify() {
		t.Fatal("valid catalog digest rejected")
	}
	for _, file := range []string{"manifest.json", run.Files[0].Name} {
		copyToSecond()
		must(os.WriteFile(second.backend.LocalPath(run.RelDir()+"/"+file), []byte("corrupt"), 0600))
		must(check())
		saved, err := db.GetRun(run.ID)
		must(err)
		if len(saved.Locations) != 2 || saved.Locations[0].Status != store.LocOK || saved.Locations[1].Status != store.LocFailed {
			t.Fatalf("damaged %s on secondary was not isolated: %+v", file, saved.Locations)
		}
	}
	copyToSecond()
	must(db.DeleteLocation(second.loc.ID))
	if err := check(); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing destination must block cleanup, got %v", err)
	}
	must(db.DeleteRunRow(run.ID))
	if err := db.UpdateRun(run); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing backup record must block cleanup, got %v", err)
	}
	// Rebuild the catalog on a fresh installation using only the archive
	// and its manifest, then verify that the original database is available.
	result, err := r.ImportFromStorage(ctx, targets[0].st.ID)
	must(err)
	if result.Imported != 1 || len(result.Errors) != 0 {
		t.Fatalf("recovery import: %+v", result)
	}
	imported, err := db.GetRunByUUID(run.UUID)
	must(err)
	must(r.verifyFile(ctx, &Task{}, imported, &imported.Locations[0], targets[0].backend, imported.Files[0]))
	delete(m.Meta, "sql_bundle_files")
	if validateManifest(&m) == nil {
		t.Fatal("import accepted an archive with no BAK index")
	}
}

func TestSQLBundleIndexValidation(t *testing.T) {
	digest := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	for _, tc := range []struct{ label, name, file, sum string }{
		{"duplicate database", "one", "db-two.bak", digest},
		{"ambiguous Windows filename", "two", "DB-ONE.bak", digest},
		{"invalid member name", "two", "../db-two.bak", digest},
		{"invalid checksum", "two", "db-two.bak", "g" + digest[1:]},
	} {
		t.Run(tc.label, func(t *testing.T) {
			dbs := []store.DBEntry{{Name: "one", File: "db-one.bak"}, {Name: tc.name, File: tc.file}}
			files := []store.BackupFile{
				{Kind: "bak", Database: "one", Name: "db-one.bak", Size: 12, SHA256: digest},
				{Kind: "bak", Database: tc.name, Name: tc.file, Size: 12, SHA256: tc.sum},
			}
			if _, err := bundleIndex(dbs, files); err == nil {
				t.Fatal("invalid index accepted")
			}
		})
	}
}
