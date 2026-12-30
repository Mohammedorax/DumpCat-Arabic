package monitor

import (
	"reflect"
	"testing"
	"time"

	"dumpcat/internal/store"
)

func TestJobRunMetricsParity(t *testing.T) {
	e := newEnv(t)
	empty := e.job(t, "empty", "", false)
	j := e.job(t, "active", "", false)
	start := at("2026-10-20 02:00")
	verified := start.Add(24 * time.Hour)
	// Equal timestamps must prefer the larger run ID. Only the success
	// lookup is method-specific. Verification has its own ordering.
	for i, status := range []string{"success", "partial", "success", "deleted", "queued", "running"} {
		job := *j
		if i == 2 {
			job.Method = "other"
		}
		r := e.backup(t, &job, start.Add(time.Duration(i)*time.Minute), status, int64(i+1))
		if i == 1 {
			r.StartedAt = start
		}

		if i == 3 {
			r.FinishedAt = nil
		}
		switch i {
		case 0:
			r.VerifyStatus, r.VerifiedAt = "ok", &verified
		case 1:
			r.VerifyStatus, r.VerifiedAt = "failed", &verified
		case 2:
			r.VerifyStatus, r.VerifiedAt = "ok", &start
		case 3:
			r.VerifyStatus = "ok"
		case 4:
			r.VerifyStatus, r.VerifiedAt = "pending", ptr(verified.Add(time.Hour))
		}
		if err := e.st.UpdateRun(r); err != nil {
			t.Fatal(err)
		}
	}
	batch, err := e.st.LatestJobMetrics()
	if err != nil {
		t.Fatal(err)
	}
	for _, job := range []*store.Job{j, empty} {
		want := e.c.jobRunMetrics(job, nil)
		if got, ok := batch[job.ID]; !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("job %s: got %+v, want %+v", job.Name, got, want)
		}
	}
	m := batch[j.ID]
	if m.SizeBytes != 2 || m.Status != "deleted" || m.FinishedAt != nil || m.VerifyStatus != "failed" {
		t.Fatalf("unexpected selection: %+v", m)
	}
	j.Method = "other"
	if got := e.c.jobRunMetrics(j, batch); got.SizeBytes != 3 {
		t.Fatalf("stale method: %+v", got)
	}
}

func TestLatestJobMetricsError(t *testing.T) {
	e := newEnv(t)
	e.st.Close()
	if rows, err := e.st.LatestJobMetrics(); err == nil || rows != nil {
		t.Fatalf("closed store returned %+v, %v", rows, err)
	}
}
