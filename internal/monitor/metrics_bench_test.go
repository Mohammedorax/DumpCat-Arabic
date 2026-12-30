package monitor

import (
	"fmt"
	"testing"

	"dumpcat/internal/store"
)

// Fixture setup and SQLite writes are outside the measured scrape.
func BenchmarkMetricsCatalog(b *testing.B) {
	for _, tc := range []struct{ jobs, files int }{{1, 1}, {1000, 1}, {100, 1000}} {
		b.Run(fmt.Sprintf("jobs=%d/files=%d", tc.jobs, tc.files), func(b *testing.B) {
			e := newEnv(b)
			e.clock = at("2026-10-20 12:00")
			files := make([]store.BackupFile, tc.files)
			for i := range files {
				files[i] = store.BackupFile{Name: fmt.Sprintf("orders-%05d.sql.zst", i), Size: 1024, SHA256: fmt.Sprintf("%064x", i)}
			}
			for i := 0; i < tc.jobs; i++ {
				j := e.job(b, fmt.Sprintf("test-%d", i), "0 2 * * *", false)
				r := e.backup(b, j, at("2026-10-20 02:00"), store.StatusSuccess, int64(1024*tc.files))
				r.Files = files
				r.VerifyStatus = "ok"
				r.VerifiedAt = r.FinishedAt
				if err := e.st.UpdateRun(r); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportAllocs()
			for b.Loop() {
				e.c.Metrics(MetricSources{})
			}
		})
	}
}
