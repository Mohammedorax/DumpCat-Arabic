package api

import (
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"dumpcat/internal/runner"
	"dumpcat/internal/scheduler"
	"dumpcat/internal/secret"
	"dumpcat/internal/store"
)

func jobsCatalog(t testing.TB, n int) *Server {
	t.Helper()
	check := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	box, err := secret.Load(filepath.Join(dir, "master.key"), "")
	check(err)
	st, err := store.Open(filepath.Join(dir, "jobs.db"), box)
	check(err)
	t.Cleanup(func() { st.Close() })
	r := runner.New(st, nil, nil, nil, dir, "test")
	t.Cleanup(func() { r.Shutdown(time.Minute) })
	sv := store.Server{Name: "test"}
	check(st.CreateServer(&sv))
	files := make([]store.BackupFile, n)
	for i := range files {
		files[i] = store.BackupFile{Name: fmt.Sprintf("db-%06d.sql.zst", i), Size: 1024, SHA256: fmt.Sprintf("%064x", i)}
	}
	for i := 0; i < 20; i++ {
		name := fmt.Sprint("job", i)
		j := store.Job{Name: name, UUID: name, ServerID: sv.ID, Method: store.MethodMysqldump}
		check(st.CreateJob(&j))
		run := store.Run{JobID: &j.ID, UUID: name, Method: j.Method, Type: store.TypeFull, Status: store.StatusSuccess, StartedAt: time.Unix(1234567, 0), Files: files}
		check(st.CreateRun(&run))
	}
	return &Server{Store: st, Runner: r, Sched: scheduler.New(st, r)}
}

func BenchmarkJobsCatalog(b *testing.B) {
	for _, n := range []int{1, 5000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			s := jobsCatalog(b, n)
			req := httptest.NewRequest("GET", "/api/jobs", nil)
			for b.Loop() {
				w := httptest.NewRecorder()
				if err := s.jobsList(w, req); err != nil || w.Code != 200 || w.Body.Len() < 1000 {
					b.Fatal(w.Code, err)
				}
			}
		})
	}
}

func TestJobViewRunParity(t *testing.T) {
	s := jobsCatalog(t, 3)
	jobs, err := s.Store.ListJobs()
	if err != nil || len(jobs) != 20 {
		t.Fatal(len(jobs), err)
	}
	j := jobs[0]
	check := func() {
		t.Helper()
		r := s.Store.LastRun(j.ID)
		got, ok := s.jobView(&j)["last_run"]
		if r == nil {
			if ok {
				t.Fatal("unexpected run")
			}
			return
		}
		want := map[string]any{"id": r.ID, "status": r.Status, "type": r.Type, "started_at": r.StartedAt, "finished_at": r.FinishedAt, "size_bytes": r.SizeBytes, "error": r.Error}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v want %#v", got, want)
		}
	}
	check()
	start := time.Unix(2000000, 0)
	end := start.Add(time.Minute)
	for i, status := range []string{"failed", "partial", "running", "queued"} {
		r := store.Run{JobID: &j.ID, UUID: fmt.Sprintf("next-%d", i), Status: status, StartedAt: start, SizeBytes: 1 << 35, Error: "test", Type: "incremental", Method: j.Method}
		if i < 2 {
			r.FinishedAt = &end
		}
		if err := s.Store.CreateRun(&r); err != nil {
			t.Fatal(err)
		}
		check()
	}
	j.ID = -1
	check()
}
