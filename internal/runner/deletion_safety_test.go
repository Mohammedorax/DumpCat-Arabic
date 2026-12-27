package runner

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"dumpcat/internal/store"
	"dumpcat/internal/tasklog"
)

func writeTestManifest(t *testing.T, dir string, x *store.Run) {
	t.Helper()
	data, e := json.Marshal(store.Manifest{Format: store.ManifestFormat, UUID: x.UUID, JobSlug: x.JobSlug, DirName: x.DirName, Files: x.Files, Method: x.Method, Type: x.Type})
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, "manifest.json"), data, 0600); e != nil {
		t.Fatal(e)
	}
}
func TestDeletionGuards(t *testing.T) {
	for _, mode := range []string{"gone", "truncated", "foreign", "nested", "extra-file", "concurrent"} {
		t.Run(mode, func(t *testing.T) {
			r, disk := recoveryRig(t)
			run := &store.Run{UUID: NewUUID(), JobSlug: "job", DirName: "base", Method: store.MethodMSSQL, Type: store.TypeFull, Status: store.StatusSuccess, Files: []store.BackupFile{{Name: "x.bak", Size: 2}}}
			if e := r.Store.CreateRun(run); e != nil {
				t.Fatal(e)
			}
			other := &store.Storage{Type: "local", Name: "other", Config: map[string]string{"path": t.TempDir()}}
			if mode == "nested" {
				other.Config["path"] = filepath.Join(disk.Config["path"], run.RelDir(), "mirror")
			}
			if e := r.Store.CreateStorage(other); e != nil {
				t.Fatal(e)
			}
			var ids []int64
			var paths []string
			for i, st := range []*store.Storage{disk, other} {
				dir := filepath.Join(st.Config["path"], run.RelDir())
				paths = append(paths, dir)
				l := store.RunLocation{RunID: run.ID, StorageID: &st.ID, StorageType: "local", Status: store.LocOK, Path: run.RelDir()}
				if e := r.Store.AddLocation(&l); e != nil {
					t.Fatal(e)
				}
				ids = append(ids, l.ID)
				if i == 1 && mode == "gone" {
					continue
				}
				if e := os.MkdirAll(dir, 0700); e != nil {
					t.Fatal(e)
				}
				x := *run
				if i == 0 && mode == "foreign" {
					x.UUID = NewUUID()
				}
				writeTestManifest(t, dir, &x)
				data := "ok"
				if i == 1 && mode == "truncated" {
					data = "x"
				}
				if e := os.WriteFile(filepath.Join(dir, "x.bak"), []byte(data), 0600); e != nil {
					t.Fatal(e)
				}
			}
			if mode == "extra-file" {
				if e := os.WriteFile(filepath.Join(paths[0], "unrelated.txt"), []byte("keep"), 0600); e != nil {
					t.Fatal(e)
				}
			}
			del := func(id int64) error { return r.DeleteRun(context.Background(), run.ID, id, false) }
			if mode == "concurrent" {
				ch := make(chan error, 2)
				for _, id := range ids {
					go func() { ch <- del(id) }()
				}
				a, b := <-ch, <-ch
				if (a == nil) == (b == nil) {
					t.Fatalf("expected exactly one deletion, got %v and %v", a, b)
				}
				return
			}
			if e := del(ids[0]); e == nil {
				t.Fatal("unsafe deletion succeeded")
			}
			if mode == "nested" {
				for _, dir := range paths {
					if data, e := os.ReadFile(filepath.Join(dir, "x.bak")); e != nil || string(data) != "ok" {
						t.Fatalf("lost nested copy in %s: %v", dir, e)
					}
				}
			}
			if _, e := os.Stat(paths[0]); e != nil {
				t.Fatal(e)
			}
		})
	}
}

func TestRecoveryMissingDigest(t *testing.T) {
	r, disk := recoveryRig(t)
	run := &store.Run{UUID: NewUUID(), JobSlug: "job", DirName: "base", Status: store.StatusSuccess, Type: store.TypeFull, Method: store.MethodMSSQL, Files: []store.BackupFile{{Name: "x.bak", Size: 2}}}
	if e := r.Store.CreateRun(run); e != nil {
		t.Fatal(e)
	}
	l := store.RunLocation{RunID: run.ID, StorageID: &disk.ID, Path: run.RelDir(), Status: store.LocOK}
	if e := r.Store.AddLocation(&l); e != nil {
		t.Fatal(e)
	}
	dir := filepath.Join(disk.Config["path"], l.Path)
	if e := os.MkdirAll(dir, 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(dir, "x.bak"), []byte("ok"), 0600); e != nil {
		t.Fatal(e)
	}
	if r.verifyRun(context.Background(), &Task{}, run.ID, 0, tasklog.Discard()) {
		t.Fatal("verified without reference digest")
	}
	got, e := r.Store.GetRun(run.ID)
	if e != nil || got.VerifyStatus != "partial" || got.Locations[0].Verification == "ok" {
		t.Fatal("incorrect legacy verification", e)
	}
}

func TestManifestConsistency(t *testing.T) {
	a, b := store.BackupFile{Name: "a.bak", Size: 1}, store.BackupFile{Name: "b.bak", Size: 1}
	if sameFiles([]store.BackupFile{a, b}, []store.BackupFile{a, a}) {
		t.Error("duplicate accepted")
	}
	m := store.Manifest{Method: store.MethodMSSQL, Type: store.TypeDifferential, DirName: "job", ParentUUID: "x", BaseUUID: "y", Files: []store.BackupFile{a, b}}
	if validateManifest(&m) == nil {
		t.Error("conflicting base accepted")
	}
	m.BaseUUID = m.ParentUUID
	m.Files[1] = a
	if validateManifest(&m) == nil {
		t.Error("duplicate manifest entry accepted")
	}
}
