package vault

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dumpcat/internal/secret"
	"dumpcat/internal/store"
)

func TestAfterBackupSchedule(t *testing.T) {
	root := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	box, err := secret.Load(filepath.Join(root, "key"), "")
	must(err)
	db, err := store.Open(filepath.Join(root, "db"), box)
	must(err)
	defer db.Close()
	m := &Manager{root: root, st: db, ctx: context.Background(), running: map[string]context.CancelFunc{}}
	src := t.TempDir()
	must(os.WriteFile(filepath.Join(src, "doc"), []byte("data"), 0600))
	j := &Job{ID: id(), Name: "archive", Enabled: true, Format: "zip", Schedule: "@backup", Sources: []string{src}, Dest: t.TempDir()}
	m.Jobs = []*Job{j}
	now := time.Now().Truncate(time.Minute)
	tick := func(n int, want int) {
		t.Helper()
		at := now.Add(time.Duration(n) * time.Minute)
		m.mu.Lock()
		m.afterBackups(at.Add(-time.Minute), at)
		m.mu.Unlock()
		m.Wait()
		if len(m.Archives) != want {
			t.Fatalf("minute %d: got %d runs, expected %d: %s", n, len(m.Archives), want, j.Error)
		}
	}
	create := func(start int, status, trigger string, finish int) *store.Run {
		end := now.Add(time.Duration(finish) * time.Second)
		r := &store.Run{UUID: id(), Status: status, Trigger: trigger, StartedAt: now.Add(time.Duration(start) * time.Second), FinishedAt: &end}
		must(db.CreateRun(r))
		return r
	}
	slow := create(-500, store.StatusRunning, "manual", -90)
	create(-200, store.StatusSuccess, "schedule", -90)
	tick(0, 0) // do not run old history at startup
	create(-150, store.StatusSuccess, "schedule", 15)
	tick(1, 1) // started before the last tick, finished after it
	create(65, store.StatusSuccess, "import", 70)
	create(75, store.StatusFailed, "schedule", 76)
	tick(2, 1)
	end := now.Add(130 * time.Second)
	slow.FinishedAt, slow.Status = &end, store.StatusSuccess
	must(db.UpdateRun(slow))
	tick(3, 2) // the older run completed last
	m.running[j.ID] = func() {}
	create(180, store.StatusSuccess, "manual", 185)
	tick(4, 2)
	create(250, store.StatusSuccess, "manual", 259)
	tick(5, 2)
	delete(m.running, j.ID)
	tick(6, 3) // coalesce completions while the task was busy
	tick(7, 3)
	j.Enabled = false
	create(425, store.StatusSuccess, "schedule", 430)
	tick(8, 3)
	j.Enabled = true
	tick(9, 3) // don't replay completions while scheduling was disabled
	create(545, store.StatusSuccess, "manual", 550)
	tick(10, 4)
	j.Encrypted = true
	create(605, store.StatusSuccess, "manual", 610)
	tick(11, 4)
	if !m.PendingDB[j.ID] {
		t.Fatal("lost pending backup after dispatch failure")
	}
	j.Encrypted = false
	tick(12, 5)
	tick(13, 5)
}
