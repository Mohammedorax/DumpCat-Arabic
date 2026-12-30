package runner

import (
	"path/filepath"
	"testing"
	"time"

	"dumpcat/internal/notify"
	"dumpcat/internal/store"
)

func TestNoticeRecovery(t *testing.T) {
	s, err := store.Open(filepath.Join(t.TempDir(), "catalog.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	r := Runner{Store: s, Notifier: &notify.Notifier{Store: s}}
	job := &store.Job{ID: 4, NotifyFailure: true}
	run := &store.Run{UUID: "test", Method: store.MethodMSSQL, Type: store.TypeFull, Status: store.StatusSuccess}
	if err := s.CreateRun(run); err != nil {
		t.Fatal(err)
	}
	r.backupAlert(job.ID, store.StatusFailed, "old error", time.Now())
	s.SetRunVerify(run.ID, "failed", "integrity failed")
	r.notifyRun(run, job, time.Minute)
	if _, ok := r.incidents[job.ID]; !ok {
		t.Fatal("verification failure cleared incident")
	}
	s.SetRunVerify(run.ID, "ok", "checked")
	r.notifyRun(run, job, time.Minute)
	if _, ok := r.incidents[job.ID]; ok {
		t.Fatal("recovery not recorded")
	}
}
