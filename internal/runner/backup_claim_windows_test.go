package runner

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"dumpcat/internal/secret"
	"dumpcat/internal/store"
)

func TestTaskClaimDesktopProfiles(t *testing.T) {
	t.Setenv("DUMPCAT_DESKTOP", "1")
	path := t.TempDir()
	profile := func() (*Runner, *store.Job) {
		t.Helper()
		dir := t.TempDir()
		box, err := secret.Load(filepath.Join(dir, "master.key"), "")
		if err != nil {
			t.Fatal(err)
		}
		st, err := store.Open(filepath.Join(dir, "dumpcat.db"), box)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { st.Close() })
		r := New(st, nil, nil, nil, dir, "test")
		t.Cleanup(func() { r.Shutdown(time.Second) })
		sv := &store.Server{Engine: store.EngineMSSQL, Host: "localhost", Port: 1433, Name: "Fixture", Flavor: "auto"}
		if err := st.CreateServer(sv); err != nil {
			t.Fatal(err)
		}
		disk := &store.Storage{Type: "local", Name: "disk", Config: map[string]string{"path": path}}
		if err := st.CreateStorage(disk); err != nil {
			t.Fatal(err)
		}
		j := &store.Job{UUID: NewUUID(), Name: "fixture", ServerID: sv.ID, Method: store.MethodMSSQL, DBMode: "include", Databases: []string{"demo"}, Schedule: "@every 5m", Enabled: true, Targets: []store.JobTarget{{StorageID: disk.ID}}}
		if err := st.CreateJob(j); err != nil {
			t.Fatal(err)
		}
		return r, j
	}
	installed, a := profile()
	portable, b := profile()
	finish, err := installed.claimDesktopBackup(a, store.TypeFull, "schedule", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	check := func(trigger string) {
		t.Helper()
		_, err := portable.StartBackup(b.ID, store.TypeFull, trigger, "test")
		if !errors.Is(err, ErrJobRunning) || portable.IsJobRunning(b.ID) || portable.Store.LastRun(b.ID) != nil {
			t.Fatalf("expected duplicate %s blocked before queuing, got %v", trigger, err)
		}
	}
	check("manual")
	check("schedule")
	finish(true)
	check("schedule")
}

func TestTaskClaimDesktopIdentity(t *testing.T) {
	sv := &store.Server{Engine: "mssql", Host: "localhost", Port: 1433, Username: "one", Password: "one"}
	job := &store.Job{ID: 1, UUID: "a", Method: store.MethodMSSQL, DBMode: "include", Databases: []string{"a", "b"}}
	a := &store.Storage{Type: "local", Config: map[string]string{"path": "C:\\Data"}}
	b := &store.Storage{Type: "s3", Config: map[string]string{"bucket": "remote", "secret_access_key": "one"}}
	key := desktopBackupID(job, sv, "", []*store.Storage{a, b})
	job.ID, job.UUID, job.Name, job.Databases = 9, "b", "renamed", []string{"b", "a"}
	sv.Host, sv.Username, sv.Password = "127.0.0.1", "two", "two"
	a.Config["path"] = "c:/data/"
	b.Config["secret_access_key"] = "two"
	next := func() string { return desktopBackupID(job, sv, "", []*store.Storage{b, a}) }
	if next() != key {
		t.Fatal("same backup in another profile has a different key")
	}
	sv.Port++
	if next() == key {
		t.Fatal("different instance blocked")
	}
	sv.Port--
	job.Databases = []string{"a"}
	if next() == key {
		t.Fatal("different selection blocked")
	}
	job.Databases = []string{"a", "b"}
	a.Config["path"] = "C:\\Other"
	if next() == key {
		t.Fatal("separate backup destination blocked")
	}
}

func TestTaskClaimDesktopProcesses(t *testing.T) {
	const worker = "DUMPCAT_TEST_CLAIM_CHILD"
	if id := os.Getenv(worker); id != "" {
		lease, err := reserveDesktopBackup(id, "", time.Time{})
		if lease != nil {
			lease(false)
		}
		if !errors.Is(err, ErrJobRunning) {
			t.Fatalf("second process should be blocked: %v", err)
		}
		return
	}
	id := newUUID()
	now := time.Now()
	slot, until := desktopSlot("@every 15s", "full", now)
	if slot == "" || !until.After(now) || !until.Before(now.Add(15*time.Second)) {
		t.Fatal("bad interval lease")
	}
	reserve := func(slot string) func(bool) {
		f, err := reserveDesktopBackup(id, slot, until)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	finish := reserve(slot)
	child := exec.Command(os.Args[0], "-test.run=^TestTaskClaimDesktopProcesses$")
	child.Env = append(os.Environ(), worker+"="+id)
	if output, err := child.CombinedOutput(); err != nil {
		t.Fatalf("process lock failed: %v %s", err, output)
	}
	finish(false)
	reserve(slot)(true)
	if _, err := reserveDesktopBackup(id, slot, until); !errors.Is(err, ErrJobRunning) {
		t.Fatalf("duplicate after success: %v", err)
	}
	reserve("")(false) // explicit manual rerun
	reserve("another-slot")(false)
	tick := now.Truncate(time.Minute)
	first, _ := desktopSlot("* * * * *", "full", tick)
	late, _ := desktopSlot("* * * * *", "full", tick.Add(52*time.Second))
	next, _ := desktopSlot("* * * * *", "full", tick.Add(time.Minute))
	if first == "" || first != late || first == next {
		t.Fatal("invalid calendar slot")
	}
}
