package engine

import (
	"fmt"
	"path/filepath"
	"reflect"
	"testing"

	"dumpcat/internal/store"
	"dumpcat/internal/tasklog"
)

func TestFirstLogPositions(t *testing.T) {
	s, err := store.Open(filepath.Join(t.TempDir(), "catalog.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	sv := &store.Server{Name: "local"}
	if err := s.CreateServer(sv); err != nil {
		t.Fatal(err)
	}
	job := &store.Job{Name: "test", UUID: "test", ServerID: sv.ID, Method: store.MethodMysqldump}
	if err := s.CreateJob(job); err != nil {
		t.Fatal(err)
	}
	a := binlogStream{h: &LogHost{Store: s, Dir: t.TempDir(), Log: tasklog.Discard()}}
	logs := []serverLog{{Name: "bin.000002"}, {Name: "bin.000003"}, {Name: "bin.000004"}}
	check := func(want string) {
		t.Helper()
		all, err := s.RetentionCandidates(job.ID)
		if err != nil {
			t.Fatal(err)
		}
		slim, err := s.BinlogStartRuns(job.ID)
		if err != nil || len(slim) != len(all) {
			t.Fatal(err, len(slim), len(all))
		}
		for i := range all {
			if !reflect.DeepEqual(runStarts(&all[i]), runStarts(&slim[i])) {
				t.Fatal("position mismatch", i)
			}
		}
		if got := a.resumePoint(job, logs); got != want {
			t.Fatalf("got %s, want %s", got, want)
		}
	}
	check("bin.000004")
	for i, tc := range []struct {
		status, method, file, want string
		single                     bool
	}{
		{"failed", job.Method, "bin.000001", "bin.000004", false},
		{"success", job.Method, "bin.000003", "bin.000003", true},
		{"success", store.MethodPhysical, "other.000001", "bin.000003", false},
		{"partial", job.Method, "bin.000002", "bin.000002", false},
		{"success", job.Method, "bin.000001", "bin.000002", false},
	} {
		r := store.Run{UUID: fmt.Sprint(i), JobID: &job.ID, JobUUID: job.UUID, Status: tc.status, Method: tc.method, Type: "full"}
		if tc.single || tc.method != job.Method {
			r.Meta = map[string]any{"binlog_file": tc.file, "binlog_pos": 123, "single_file": tc.single}
			r.Databases = []store.DBEntry{{Name: "ignored", BinlogFile: "bin.000001", BinlogPos: 55}}
		} else {
			r.Databases = []store.DBEntry{{Name: "??????", BinlogFile: tc.file, BinlogPos: 45}}
		}
		if err := s.CreateRun(&r); err != nil {
			t.Fatal(err)
		}
		check(tc.want)
	}
	if len(a.h.Log.Tail(5)) == 0 {
		t.Fatal("missing purged-log warning")
	}
}
