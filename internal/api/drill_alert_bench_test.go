package api

import (
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"dumpcat/internal/engine"
	"dumpcat/internal/runner"
	"dumpcat/internal/scheduler"
	"dumpcat/internal/secret"
	"dumpcat/internal/store"
)

func drillAlertFixture(t testing.TB, n, width int) (*Server, []store.Drill) {
	t.Helper()
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	box, err := secret.Load(filepath.Join(dir, "master.key"), "")
	must(err)
	db, err := store.Open(filepath.Join(dir, "catalog.db"), box)
	must(err)
	t.Cleanup(func() { db.Close() })
	tools := engine.NewTools(func() map[string]string { return map[string]string{"rclone": filepath.Join(dir, "missing")} })
	tools.Get("rclone")
	r := runner.New(db, nil, tools, nil, dir, "test")
	t.Cleanup(func() { r.Shutdown(time.Minute) })
	server := store.Server{Name: "test"}
	must(db.CreateServer(&server))
	j := store.Job{Name: "backup", UUID: "backup", ServerID: server.ID, Method: store.MethodMysqldump, DBMode: "all", Enabled: true}
	must(db.CreateJob(&j))
	var databases []store.DrillDB
	var checks []store.DrillCheck
	for i := range width {
		name := fmt.Sprintf("db-%05d", i)
		databases = append(databases, store.DrillDB{Name: name, Temp: "tmp_" + name, Tables: 20, Rows: 30000})
		for _, kind := range []string{"rows", "tables"} {
			checks = append(checks, store.DrillCheck{Kind: kind, Database: name, Name: kind, Status: store.CheckOK, Expected: "20", Actual: "20"})
		}
	}
	drills := make([]store.Drill, n)
	for i := range drills {
		d := &drills[i]
		*d = store.Drill{Name: fmt.Sprintf("drill-%04d", i), JobID: j.ID, TargetServerID: server.ID, Enabled: true}
		must(db.CreateDrill(d))
		if width > 0 {
			x := store.DrillRun{DrillID: &d.ID, TargetServerName: "sandbox", Status: store.DrillPassed, Checks: checks, Databases: databases}
			if i%5 == 0 {
				x.Leftover = []string{"tmp_db"}
			}
			must(db.CreateDrillRun(&x))
		}
	}
	return &Server{Store: db, Runner: r, Sched: scheduler.New(db, r), Tools: tools}, drills
}

func BenchmarkDashboardDrillWarnings(b *testing.B) {
	for _, tc := range []struct{ n, width int }{{1, 1}, {80, 1}, {80, 500}} {
		b.Run(fmt.Sprintf("drills=%d/databases=%d", tc.n, tc.width), func(b *testing.B) {
			s, _ := drillAlertFixture(b, tc.n, tc.width)
			req := httptest.NewRequest("GET", "/api/dashboard", nil)
			for b.Loop() {
				w := httptest.NewRecorder()
				if err := s.dashboard(w, req); err != nil || w.Code != 200 || w.Body.Len() < 100 {
					b.Fatal(w.Code, err)
				}
			}
		})
	}
}
