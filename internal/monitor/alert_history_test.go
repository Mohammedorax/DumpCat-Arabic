package monitor

import (
	"fmt"
	"testing"
	"time"

	"dumpcat/internal/store"
)

func TestFreshnessAlertHistory(t *testing.T) {
	e := newEnv(t)
	j := e.job(t, "freshness", "0 2 * * *", true)
	if got := e.st.LastSuccessForAlert(j.ID, j.Method); got != nil {
		t.Fatal("unexpected history")
	}
	start := at("2026-10-19 02:00")
	for i, tc := range []struct {
		method, status string
		offset         time.Duration
	}{
		{j.Method, store.StatusFailed, 0},
		{j.Method, store.StatusSuccess, 0},
		{j.Method, store.StatusPartial, 0},
		{store.MethodPhysical, store.StatusSuccess, time.Hour},
		{j.Method, store.StatusQueued, 2 * time.Hour},
		{j.Method, store.StatusRunning, 3 * time.Hour},
		{j.Method, store.StatusDeleted, 4 * time.Hour},
		{j.Method, store.StatusFailed, 5 * time.Hour},
	} {
		r := store.Run{UUID: fmt.Sprintf("alert-%d", i), JobID: &j.ID, Method: tc.method, Status: tc.status, StartedAt: start.Add(tc.offset), Files: []store.BackupFile{{Name: "sample.sql"}}}
		if err := e.st.CreateRun(&r); err != nil {
			t.Fatal(err)
		}
		got, want := e.st.LastSuccessForAlert(j.ID, j.Method), e.st.LastSuccessfulRun(j.ID, j.Method)
		if (got == nil) != (want == nil) || got != nil && (got.ID != want.ID || !got.StartedAt.Equal(want.StartedAt)) {
			t.Fatalf("row %d differs from last successful run", i)
		}
	}
}
