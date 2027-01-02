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

func dashboardFixture(t testing.TB, jobs, files, smallRecent int) *Server {
	t.Helper()
	check := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	box, err := secret.Load(filepath.Join(dir, "master.key"), "")
	check(err)
	st, err := store.Open(filepath.Join(dir, "catalog.db"), box)
	check(err)
	t.Cleanup(func() { st.Close() })
	tools := engine.NewTools(func() map[string]string { return map[string]string{"rclone": filepath.Join(dir, "missing")} })
	tools.Get("rclone")
	r := runner.New(st, nil, tools, nil, dir, "test")
	t.Cleanup(func() { r.Shutdown(time.Minute) })
	sv := store.Server{Name: "test"}
	check(st.CreateServer(&sv))
	members := make([]store.BackupFile, files)
	for i := range members {
		members[i] = store.BackupFile{Name: fmt.Sprintf("orders-%06d.sql.zst", i), Size: 1024, SHA256: fmt.Sprintf("%064x", i)}
	}
	for i := 0; i < jobs; i++ {
		name := fmt.Sprintf("job%d", i)
		j := store.Job{Name: name, UUID: name, ServerID: sv.ID, Method: store.MethodMydumper, DBMode: "all", Enabled: true}
		check(st.CreateJob(&j))
		run := store.Run{JobID: &j.ID, UUID: name, ServerID: &sv.ID, Method: j.Method, Type: store.TypeFull, Status: store.StatusSuccess, StartedAt: time.Unix(1670000000+int64(i), 0), Files: members, Databases: []store.DBEntry{{Name: "orders"}}}
		if i >= jobs-smallRecent {
			run.Files = members[:1]
		}
		check(st.CreateRun(&run))
	}
	return &Server{Store: st, Runner: r, Sched: scheduler.New(st, r), Tools: tools}
}

func BenchmarkDashboardCatalog(b *testing.B) {
	for _, tc := range []struct {
		name               string
		jobs, files, small int
	}{
		{"small", 10, 1, 0}, {"uniform", 120, 2000, 0}, {"mixed", 120, 2000, 12},
	} {
		b.Run(tc.name, func(b *testing.B) {
			s := dashboardFixture(b, tc.jobs, tc.files, tc.small)
			req := httptest.NewRequest("GET", "/api/dashboard", nil)
			for b.Loop() {
				w := httptest.NewRecorder()
				if err := s.dashboard(w, req); err != nil || w.Code != 200 || w.Body.Len() < 1000 {
					b.Fatal(w.Code, err)
				}
			}
		})
	}
}
