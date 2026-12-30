package api

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"dumpcat/internal/store"
)

func TestDashboardRunsParity(t *testing.T) {
	s := dashboardFixture(t, 1, 4, 0)
	jobs, err := s.Store.ListJobs()
	if err != nil || len(jobs) != 1 {
		t.Fatal(err, len(jobs))
	}
	j := jobs[0]
	check := func(id int64, method string) {
		t.Helper()
		last, good := s.Store.DashboardRuns(id, method)
		wantLast := s.Store.LastRun(id)
		if wantLast != nil {
			wantLast = &store.Run{Status: wantLast.Status, StartedAt: wantLast.StartedAt, SizeBytes: wantLast.SizeBytes, Error: wantLast.Error}
		}
		if !reflect.DeepEqual(last, wantLast) {
			t.Fatalf("last: got %+v want %+v", last, wantLast)
		}
		wantGood := s.Store.LastSuccessfulRun(id, method)
		if wantGood != nil {
			want, err := s.Store.RecoveryCoverage(&j, wantGood)
			if err != nil {
				t.Fatal(err)
			}
			got, err := s.Store.RecoveryCoverage(&j, good)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("coverage: got %+v want %+v err %v", got, want, err)
			}
			wantGood = &store.Run{ID: wantGood.ID, ServerID: wantGood.ServerID, Method: wantGood.Method, Status: wantGood.Status, StartedAt: wantGood.StartedAt, Databases: wantGood.Databases, VerifyStatus: wantGood.VerifyStatus}
		}
		if !reflect.DeepEqual(good, wantGood) {
			t.Fatalf("success: got %+v want %+v", good, wantGood)
		}
	}
	check(-1, j.Method)
	check(j.ID, j.Method)
	check(j.ID, "other")
	for i, status := range []string{"partial", "failed", "running", "queued", "success", "deleted"} {
		run := store.Run{UUID: fmt.Sprint("extra", i), JobID: &j.ID, ServerID: &j.ServerID, Method: j.Method, Type: "full", Status: status, StartedAt: time.Unix(1800000000, 0), SizeBytes: 1 << 34, Error: "temporary failure", Databases: []store.DBEntry{{Name: "فواتير", Rows: 238}}, VerifyStatus: "failed"}
		if status == "success" {
			run.Method = "other"
			run.Databases = nil
			run.ServerID = nil
		}
		if err := s.Store.CreateRun(&run); err != nil {
			t.Fatal(err)
		}
		check(j.ID, j.Method)
		check(j.ID, "other")
	}
	if err := s.Store.Close(); err != nil {
		t.Fatal(err)
	}
	check(j.ID, j.Method)
}
