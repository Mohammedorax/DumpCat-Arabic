package engine

import (
	"dumpcat/internal/store"
	"dumpcat/internal/tasklog"
	"fmt"
	"path/filepath"
	"testing"
)

func BenchmarkFirstLog(b *testing.B) {
	for _, tc := range []struct {
		name   string
		n      int
		single bool
	}{{"one", 1, false}, {"separate", 500, false}, {"combined", 501, true}} {
		n := tc.n
		b.Run(tc.name, func(b *testing.B) {
			s, err := store.Open(filepath.Join(b.TempDir(), "catalog.db"), nil)
			if err != nil {
				b.Fatal(err)
			}
			defer s.Close()
			sv := &store.Server{Name: "source"}
			if err := s.CreateServer(sv); err != nil {
				b.Fatal(err)
			}
			job := &store.Job{Name: "job", UUID: "job", ServerID: sv.ID, Method: store.MethodMysqldump}
			if err := s.CreateJob(job); err != nil {
				b.Fatal(err)
			}
			r := store.Run{Status: store.StatusSuccess, JobID: &job.ID, JobUUID: "job", Method: job.Method, Type: "full", Meta: map[string]any{"binlog_pos": 12, "binlog_file": "mysql-bin.000002"}}
			for i := 0; i < n; i++ {
				db := fmt.Sprintf("tenant_%04d", i)
				r.Databases = append(r.Databases, store.DBEntry{Name: db, File: db + ".sql", BinlogFile: "mysql-bin.000002", BinlogPos: 12})
				r.Files = append(r.Files, store.BackupFile{Name: db + ".sql", Database: db, Size: 4096, SHA256: fmt.Sprintf("%064x", i)})
			}
			if tc.single {
				r.Meta["single_file"] = true
				r.Files = []store.BackupFile{{Name: "all.sql"}}
				for i := range r.Databases {
					r.Databases[i] = store.DBEntry{Name: r.Databases[i].Name}
				}
			} else {
				r.Meta = nil
			}
			for i := 0; i < 100; i++ {
				r.UUID = fmt.Sprint(i)
				if err := s.CreateRun(&r); err != nil {
					b.Fatal(err)
				}
			}
			a := binlogStream{h: &LogHost{Store: s, Dir: b.TempDir(), Log: tasklog.Discard()}}
			logs := []serverLog{{Name: "mysql-bin.000001"}, {Name: "mysql-bin.000002"}, {Name: "mysql-bin.000003"}}
			for b.Loop() {
				if got := a.resumePoint(job, logs); got != logs[1].Name {
					b.Fatal(got)
				}
			}
		})
	}
}
