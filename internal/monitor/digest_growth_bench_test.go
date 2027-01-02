package monitor

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"dumpcat/internal/secret"
	"dumpcat/internal/store"
)

func BenchmarkDigestGrowth(b *testing.B) {
	for _, tc := range []struct{ jobs, files int }{{1, 1}, {100, 1}, {100, 1000}} {
		b.Run(fmt.Sprintf("jobs=%d/files=%d", tc.jobs, tc.files), func(b *testing.B) {
			dir := b.TempDir()
			box, err := secret.Load(filepath.Join(dir, "master.key"), "")
			if err != nil {
				b.Fatal(err)
			}
			db, err := store.Open(filepath.Join(dir, "jobs.db"), box)
			if err != nil {
				b.Fatal(err)
			}
			b.Cleanup(func() { db.Close() })
			server := store.Server{Name: "test", Host: "localhost", Port: 3306}
			if err := db.CreateServer(&server); err != nil {
				b.Fatal(err)
			}
			files := make([]store.BackupFile, tc.files)
			for i := range files {
				files[i] = store.BackupFile{Name: fmt.Sprintf("data-%05d.sql.zst", i), Size: 4096, SHA256: fmt.Sprintf("%064x", i)}
			}
			for i := range tc.jobs {
				name := fmt.Sprintf("job-%d", i)
				j := store.Job{UUID: name, Name: name, Enabled: true, ServerID: server.ID, Schedule: "0 2 * * *", Method: store.MethodMysqldump, DBMode: "all"}
				if err := db.CreateJob(&j); err != nil {
					b.Fatal(err)
				}
				r := store.Run{UUID: name, JobID: &j.ID, Method: j.Method, Type: store.TypeFull, SizeBytes: 4096, Status: store.StatusSuccess, StartedAt: at("2026-10-19 02:00"), Files: files}
				if err := db.CreateRun(&r); err != nil {
					b.Fatal(err)
				}
			}
			c := Checker{Store: db, Runner: &fakeRunner{}}
			// Jobs whose latest full backup predates both reporting windows.
			to := at("2026-11-15 10:00")
			from := to.Add(-7 * 24 * time.Hour)
			b.ReportAllocs()
			for b.Loop() {
				d := c.BuildDigest(from, to)
				if len(d.Jobs) != tc.jobs || d.Jobs[0].PrevSize != 4096 || d.Jobs[0].Size != 4096 || d.Jobs[0].LastSuccess == nil {
					b.Fatal("missing history")
				}
			}
		})
	}
}
