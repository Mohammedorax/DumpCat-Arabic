package api

import (
	"encoding/json"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"dumpcat/internal/store"
)

func TestDashboardDrillWarnings(t *testing.T) {
	s, ds := drillAlertFixture(t, 6, 0)
	// The higher ID wins even after a clock change. A running drill hides
	// its current sandbox copies, and failure takes priority over leftovers.
	add := func(i int, stamp int64, status string, temps ...string) {
		x := store.DrillRun{DrillID: &ds[i].ID, DrillName: "old name", Status: status, StartedAt: time.Unix(stamp, 0), TargetServerName: "sandbox", Leftover: temps}
		if err := s.Store.CreateDrillRun(&x); err != nil {
			t.Fatal(err)
		}
		if status == store.DrillFailed {
			x.Error = "failure\ndetails"
			if err := s.Store.UpdateDrillRun(&x); err != nil {
				t.Fatal(err)
			}
		}
	}
	add(0, 300, store.DrillPassed)
	add(0, 200, store.DrillFailed, "tmp_hidden")
	add(1, 300, store.DrillPassed, "tmp_1", "tmp_2")
	add(2, 300, store.StatusRunning, "tmp_running")
	add(3, 300, store.DrillFailed)
	add(3, 300, store.DrillPassed)
	add(4, 300, store.StatusCanceled, "tmp_canceled")
	// Drill 5 has never run.
	req := httptest.NewRequest("GET", "/api/dashboard", nil)
	w := httptest.NewRecorder()
	if err := s.dashboard(w, req); err != nil {
		t.Fatal(err)
	}
	var response struct{ Warnings []string }
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"Restore drill \"drill-0000\": the last run FAILED — failure",
		"Restore drill \"drill-0001\": temporary databases left on sandbox: tmp_1, tmp_2",
		"Restore drill \"drill-0004\": temporary databases left on sandbox: tmp_canceled",
	}
	if !slices.Equal(response.Warnings, want) {
		t.Fatalf("warnings: %q", response.Warnings)
	}
}
