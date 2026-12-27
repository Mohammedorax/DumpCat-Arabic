package runner

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dumpcat/internal/secret"
	"dumpcat/internal/storage"
	"dumpcat/internal/store"
	"dumpcat/internal/tasklog"
)

func recoveryRig(t *testing.T) (*Runner, *store.Storage) {
	t.Helper()
	tmp := t.TempDir()
	key, e := secret.Load(filepath.Join(tmp, "key"), "")
	if e != nil {
		t.Fatal(e)
	}
	s, e := store.Open(filepath.Join(tmp, "db"), key)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.Close() })
	disk := &store.Storage{Name: "disk", Type: "local", Config: map[string]string{"path": t.TempDir()}}
	if e := s.CreateStorage(disk); e != nil {
		t.Fatal(e)
	}
	return &Runner{Store: s, Storage: storage.NewManager(s, tmp, func() string { return "" }, func() []string { return nil })}, disk
}
func TestRecoveryGuardrails(t *testing.T) {
	r, disk := recoveryRig(t)
	r.DataDir = t.TempDir()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	run := &store.Run{UUID: NewUUID(), Status: store.StatusSuccess, Type: store.TypeFull, JobSlug: "job", DirName: "backup"}
	must(r.Store.CreateRun(run))
	add := func(name string) *store.RunLocation {
		l := &store.RunLocation{RunID: run.ID, Path: name, StorageID: &disk.ID, StorageType: "local", Status: store.LocOK}
		must(r.Store.AddLocation(l))
		return l
	}
	a, b := add("one"), add("two")
	check := func(want string) {
		t.Helper()
		must(r.Store.RefreshCopyChecks(run.ID))
		x, e := r.Store.GetRun(run.ID)
		must(e)
		if x.VerifyStatus != want {
			t.Fatalf("got %s, want %s", x.VerifyStatus, want)
		}
	}
	must(r.Store.RecordCopyCheck(a.ID, ""))
	check("partial")
	must(r.Store.RecordCopyCheck(b.ID, "bad copy"))
	check("failed")
	must(r.Store.RecordCopyCheck(a.ID, ""))
	check("failed")
	must(r.Store.RecordCopyCheck(b.ID, ""))
	check("ok")
	loc := add("other")
	check("partial")
	must(r.Store.DeleteLocation(loc.ID))
	check("ok")
	path := filepath.Join(disk.Config["path"], "not-owned")
	must(os.MkdirAll(path, 0700))
	keep := filepath.Join(path, "original")
	must(os.WriteFile(keep, []byte("keep"), 0600))
	interrupted := add("not-owned")
	interrupted.Status = store.LocUploading
	must(r.Store.UpdateLocation(interrupted))
	// The same directory name and prefix do not prove ownership.
	tmp, e := r.privateWork("backup", run.ID)
	must(e)
	active, e := r.privateWork("copy", run.ID)
	must(e)
	r.tasks = map[string]*Task{"copy": {ID: run.ID, Kind: "copy"}}
	other := filepath.Join(r.stagingRoot(), "work-backup-22-123")
	must(os.MkdirAll(other, 0700))
	r.RecoverInterrupted()
	r.CleanupStaleWork()
	for _, p := range []string{keep, active, other} {
		if _, e := os.Stat(p); e != nil {
			t.Fatal(p, e)
		}
	}
	if _, e := os.Stat(tmp); !os.IsNotExist(e) {
		t.Fatal("stale staging left behind")
	}
}
func TestRecoveryChainPlan(t *testing.T) {
	r, disk := recoveryRig(t)
	ctx := context.Background()
	var runs [4]store.Run
	for i := range runs {
		x := &runs[i]
		x.UUID = NewUUID()
		x.JobSlug = "job"
		x.DirName = x.UUID
		x.Type = store.TypeFull
		x.Status = store.StatusSuccess
		if i > 0 {
			x.Type = store.TypeIncremental
			x.BaseID = &runs[0].ID
			x.ParentID = &runs[i-1].ID
		}
		if err := r.Store.CreateRun(x); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(disk.Config["path"], x.RelDir())
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		writeTestManifest(t, dir, x)
		loc := store.RunLocation{RunID: x.ID, StorageID: &disk.ID, Status: store.LocOK, Path: x.RelDir()}
		if err := r.Store.AddLocation(&loc); err != nil {
			t.Fatal(err)
		}
		x.Locations = []store.RunLocation{loc}
	}
	deps, err := r.Store.Dependents(runs[1].ID)
	if err != nil || len(deps) != 2 || len(deps[1].Locations) != 1 {
		t.Fatalf("incomplete preview: %v %d", err, len(deps))
	}
	if err := r.DeleteRun(ctx, runs[3].ID, runs[3].Locations[0].ID, false); err == nil {
		t.Fatal("deleted last copy")
	}
	if err := r.DeleteRun(ctx, runs[1].ID, 0, false); err == nil {
		t.Fatal("implicit cascade")
	}
	r.inUse = map[int64]int{runs[2].ID: 1}
	if err := r.DeleteRun(ctx, runs[1].ID, 0, true); err == nil {
		t.Fatal("deleted busy chain")
	}
	for _, x := range runs {
		if _, err := os.Stat(filepath.Join(disk.Config["path"], x.RelDir())); err != nil {
			t.Fatal("partial cascade", err)
		}
	}
	delete(r.inUse, runs[2].ID)
	if err := r.DeleteRun(ctx, runs[1].ID, 0, true); err != nil {
		t.Fatal(err)
	}
	for i, x := range runs {
		_, err := os.Stat(filepath.Join(disk.Config["path"], x.RelDir()))
		if (i == 0 && err != nil) || (i != 0 && !os.IsNotExist(err)) {
			t.Fatalf("run %d: %v", i, err)
		}
	}
}

func TestAutomaticCopyChoice(t *testing.T) {
	r, disk := recoveryRig(t)
	run := store.Run{Locations: []store.RunLocation{
		{ID: 1, StorageID: &disk.ID, Status: store.LocOK},
		{ID: 2, StorageID: &disk.ID, Status: store.LocOK, Verification: "ok"},
	}}
	got, _, err := r.pickLocation(&run, 0)
	if err != nil || got.ID != 2 {
		t.Fatal("did not prefer verified location", err)
	}
	run.Locations[1].Verification = "failed"
	got, _, err = r.pickLocation(&run, 0)
	if err != nil || got.ID != 1 {
		t.Fatal("did not skip failed location", err)
	}
	run.Locations[0].Verification = "failed"
	if _, _, err := r.pickLocation(&run, 0); err == nil {
		t.Fatal("selected known bad location")
	}
}

func TestPerDiskVerifiedRetention(t *testing.T) {
	now := time.Now()
	a, b := int64(10), int64(20)
	runs := []store.Run{
		{ID: 2, Type: store.TypeFull, StartedAt: now, Locations: []store.RunLocation{{StorageID: &a, Status: store.LocOK, Verification: "ok"}, {StorageID: &b, Status: store.LocOK}}},
		{ID: 1, Type: store.TypeFull, StartedAt: now.Add(-time.Hour), Locations: []store.RunLocation{{StorageID: &b, Status: store.LocOK, Verification: "ok"}}},
	}
	chains := buildChains(runs)
	keep := keepSet(chains, store.Retention{KeepLast: 1}, now, time.UTC)
	protectVerifiedFull(chains, keep, b)
	if !keep[1] || !keep[2] {
		t.Fatal("last known good backup would expire")
	}
}
func TestRecoveryAlerts(t *testing.T) {
	r := new(Runner)
	at := time.Now()
	if send, _, _ := r.backupAlert(1, "failed", "disk", at); !send {
		t.Fatal("first failure suppressed")
	}
	if send, _, _ := r.backupAlert(1, "failed", "disk", at.Add(time.Minute)); send {
		t.Fatal("duplicate")
	}
	if send, _, _ := r.backupAlert(2, "failed", "disk", at); !send {
		t.Fatal("other job")
	}
	if send, recovered, n := r.backupAlert(1, "success", "", at.Add(2*time.Minute)); !send || !recovered || n != 1 {
		t.Fatal("missing recovery")
	}
	if _, again, _ := r.backupAlert(1, "success", "", at.Add(3*time.Minute)); again {
		t.Fatal("duplicate recovery")
	}
}
func TestUnlinkedDiffIsNotFull(t *testing.T) {
	chains := buildChains([]store.Run{{ID: 8, Type: store.TypeDifferential, BaseUUID: "old"}})
	if len(chains) != 1 || chains[0].full != nil {
		t.Fatal("unlinked differential counted as full")
	}
}
func TestImportLateParent(t *testing.T) {
	r, disk := recoveryRig(t)
	now := time.Now()
	write := func(uuid, parent string) {
		typ := store.TypeFull
		if parent != "" {
			typ = store.TypeDifferential
		}
		m := store.Manifest{Format: store.ManifestFormat, UUID: uuid, JobUUID: "job1", DirName: uuid, JobSlug: "job", Type: typ, Method: store.MethodMSSQL, BaseUUID: parent, ParentUUID: parent, StartedAt: now, FinishedAt: now, Files: []store.BackupFile{{Name: "a.bak", Size: 1}}}
		dir := filepath.Join(disk.Config["path"], "job", uuid)
		if e := os.MkdirAll(dir, 0700); e != nil {
			t.Fatal(e)
		}
		b, e := json.Marshal(m)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(dir, "a.bak"), []byte("x"), 0600); e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(dir, "manifest.json"), b, 0600); e != nil {
			t.Fatal(e)
		}
		res, e := r.ImportFromStorage(context.Background(), disk.ID)
		if e != nil || res.Imported != 1 {
			t.Fatalf("%+v %v", res, e)
		}
	}
	write("diff", "full")
	write("full", "")
	diff, e := r.Store.GetRunByUUID("diff")
	if e != nil {
		t.Fatal(e)
	}
	chain, e := r.backupChain(diff)
	if e != nil || len(chain) != 2 || diff.BaseID == nil || *diff.BaseID != chain[0].ID {
		t.Fatalf("late parent not resolved: %v", e)
	}
}
func TestImportMissingOrTruncatedFiles(t *testing.T) {
	r, disk := recoveryRig(t)
	dir := filepath.Join(disk.Config["path"], "job", "base")
	if e := os.MkdirAll(dir, 0700); e != nil {
		t.Fatal(e)
	}
	m := store.Manifest{Format: store.ManifestFormat, UUID: NewUUID(), JobSlug: "job", DirName: "base", Type: store.TypeFull, Method: store.MethodMSSQL, Files: []store.BackupFile{{Name: "a.bak", Size: 2}}}
	data, e := json.Marshal(m)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, "manifest.json"), data, 0600); e != nil {
		t.Fatal(e)
	}
	for _, body := range []string{"", "x", "xx"} {
		if body != "" {
			if e = os.WriteFile(filepath.Join(dir, "a.bak"), []byte(body), 0600); e != nil {
				t.Fatal(e)
			}
		}
		res, e := r.ImportFromStorage(context.Background(), disk.ID)
		if e != nil {
			t.Fatal(e)
		}
		if (body == "xx") != (res.Imported == 1) {
			t.Fatalf("archive size %d: %+v", len(body), res)
		}
	}
}

func TestCancelVerificationKeepsPriorChecks(t *testing.T) {
	r, disk := recoveryRig(t)
	run := &store.Run{UUID: NewUUID(), Status: store.StatusSuccess, Files: []store.BackupFile{{Name: "a.bak", Size: 2}}}
	if err := r.Store.CreateRun(run); err != nil {
		t.Fatal(err)
	}
	l := &store.RunLocation{RunID: run.ID, StorageID: &disk.ID, Status: store.LocOK, Path: "disk"}
	if err := r.Store.AddLocation(l); err != nil {
		t.Fatal(err)
	}
	if err := r.Store.RecordCopyCheck(l.ID, ""); err != nil {
		t.Fatal(err)
	}
	r.Store.SetRunVerify(run.ID, "running", "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if r.verifyRun(ctx, &Task{}, run.ID, 0, tasklog.Discard()) {
		t.Fatal("canceled verification passed")
	}
	got, e := r.Store.GetRun(run.ID)
	if e != nil || got.VerifyStatus != "ok" || got.Locations[0].Verification != "ok" {
		t.Fatal("cancellation removed prior checks", e)
	}
}

func TestCopyOnePhysicalDirectory(t *testing.T) {
	r, disk := recoveryRig(t)
	alias := &store.Storage{Name: "alias", Type: "local", Config: disk.Config}
	if e := r.Store.CreateStorage(alias); e != nil {
		t.Fatal(e)
	}
	run := &store.Run{UUID: NewUUID(), Status: store.StatusSuccess, JobSlug: "job", DirName: "same", Files: []store.BackupFile{{Name: "a.bak", Size: 1}}}
	if e := r.Store.CreateRun(run); e != nil {
		t.Fatal(e)
	}
	dir := filepath.Join(disk.Config["path"], run.RelDir())
	if e := os.MkdirAll(dir, 0700); e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(dir, "a.bak")
	if e := os.WriteFile(file, []byte("x"), 0600); e != nil {
		t.Fatal(e)
	}
	loc := store.RunLocation{RunID: run.ID, StorageID: &disk.ID, Path: run.RelDir(), Status: store.LocOK}
	if e := r.Store.AddLocation(&loc); e != nil {
		t.Fatal(e)
	}
	run.Locations = []store.RunLocation{loc}
	if e := r.copyRun(context.Background(), &Task{}, run, alias, tasklog.Discard()); e == nil {
		t.Fatal("one directory counted twice")
	}
	if b, e := os.ReadFile(file); e != nil || string(b) != "x" {
		t.Fatal("source modified")
	}
	nested := &store.Storage{Name: "nested", Type: "local", Config: map[string]string{"path": filepath.Join(dir, "mirror")}}
	if err := r.Store.CreateStorage(nested); err != nil {
		t.Fatal(err)
	}
	writeTestManifest(t, dir, run)
	if err := r.copyRun(context.Background(), &Task{}, run, nested, tasklog.Discard()); err == nil {
		t.Fatal("nested copy accepted")
	}
	if _, err := os.Stat(nested.Config["path"]); !os.IsNotExist(err) {
		t.Fatal("copy left new folders inside the source", err)
	}
}
