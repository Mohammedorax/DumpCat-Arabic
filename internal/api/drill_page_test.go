package api

import (
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"dumpcat/internal/runner"
	"dumpcat/internal/scheduler"
	"dumpcat/internal/store"
)

func drillPageFixture(t testing.TB, count, width int) *Server {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "catalog.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	sv := &store.Server{Name: "sandbox", Host: "127.0.0.1", Port: 1}
	if err := st.CreateServer(sv); err != nil {
		t.Fatal(err)
	}
	job := &store.Job{UUID: "seed", Name: "demo", ServerID: sv.ID, Method: store.MethodMysqldump, DBMode: "all"}
	if err := st.CreateJob(job); err != nil {
		t.Fatal(err)
	}
	rows := make([]store.DrillTableRow, width)
	for i := range rows {
		rows[i] = store.DrillTableRow{Table: fmt.Sprintf("table_%d", i), Expected: 100, Actual: 99}
	}
	for i := 0; i < count; i++ {
		d := store.Drill{Name: fmt.Sprint(i), JobID: job.ID, TargetServerID: sv.ID}
		if err := st.CreateDrill(&d); err != nil {
			t.Fatal(err)
		}
		end := time.Unix(1000, 0)
		x := store.DrillRun{DrillID: &d.ID, DrillName: d.Name, JobID: &job.ID,
			TargetServerName: sv.Name, StartedAt: end.Add(-time.Minute),
			FinishedAt: &end, Status: "failed", RestoreMs: 105, Summary: "rows differ", Error: "mismatch",
			Checks: []store.DrillCheck{{Kind: "rows", Tables: rows}}, Databases: []store.DrillDB{{Name: "test"}}}
		if err := st.CreateDrillRun(&x); err != nil {
			t.Fatal(err)
		}
		if err := st.UpdateDrillRun(&x); err != nil {
			t.Fatal(err)
		}
	}
	r := &runner.Runner{Store: st}
	return &Server{Store: st, Runner: r, Sched: scheduler.New(st, r)}
}

func BenchmarkDrillPage(b *testing.B) {
	for _, n := range []int{0, 5000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			s := drillPageFixture(b, 20, n)
			var size int
			for b.Loop() {
				w := httptest.NewRecorder()
				if err := s.drillsList(w, httptest.NewRequest("GET", "/api/drills", nil)); err != nil {
					b.Fatal(err)
				}
				v := httptest.NewRecorder()
				if err := s.drillRunsList(v, httptest.NewRequest("GET", "/api/drill-runs?view=summary&limit=20", nil)); err != nil {
					b.Fatal(err)
				}
				size = w.Body.Len() + v.Body.Len()
			}
			b.ReportMetric(float64(size), "response-B")
		})
	}
}
