package monitor

import (
	"reflect"
	"testing"
	"time"

	"dumpcat/internal/store"
)

func TestDigestHistoryProjection(t *testing.T) {
	e := newEnv(t)
	j := e.job(t, "hourly", "0 * * * *", false)
	start := at("2026-10-20 12:00")
	end := start.Add(time.Hour)
	for i, status := range []string{"success", "partial", "failed", "deleted", "queued", "running", "canceled", "success"} {
		r := e.backup(t, j, start.Add(time.Duration(i)*time.Minute), status, int64(i+1))
		switch i {
		case 1, 2:
			r.StartedAt = start
			r.VerifyStatus = "failed"
		case 3:
			r.JobID = nil
		case 6:
			r.StartedAt = start.Add(-time.Second)
		case 7:
			r.StartedAt = end
		}
		if err := e.st.UpdateRun(r); err != nil {
			t.Fatal(err)
		}
	}
	old, err := e.st.RunsBetween(start, end)
	if err != nil {
		t.Fatal(err)
	}
	var want []store.DigestRun
	for _, r := range old {
		want = append(want, store.DigestRun{ID: r.ID, JobID: r.JobID, Status: r.Status, VerifyStatus: r.VerifyStatus, SizeBytes: r.SizeBytes})
	}
	got, err := e.st.DigestRunsBetween(start, end)
	if err != nil || len(got) != 4 || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v err=%v, want %+v", got, err, want)
	}
	d := e.c.BuildDigest(start, end)
	if len(d.Jobs) != 1 || d.Jobs[0].LastErrorID != got[2].ID || d.Written != 3 {
		t.Fatalf("wrong report: %+v", d)
	}
	e.st.Close()
	if rows, err := e.st.DigestRunsBetween(start, end); err == nil || rows != nil {
		t.Fatalf("closed store returned %+v, %v", rows, err)
	}
}
