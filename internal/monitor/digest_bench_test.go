package monitor

import (
	"fmt"
	"testing"
	"time"

	"dumpcat/internal/store"
)

func BenchmarkDigestHistory(b *testing.B) {
	for _, n := range []int{1, 100} {
		b.Run(fmt.Sprintf("files=%d", n), func(b *testing.B) {
			e := newEnv(b)
			end := at("2026-10-20 12:00")
			start := end.AddDate(0, 0, -7)
			files := make([]store.BackupFile, n)
			for i := range files {
				files[i] = store.BackupFile{Name: fmt.Sprintf("db-%05d.sql.zst", i), Size: 1024, SHA256: fmt.Sprintf("%064x", i)}
			}
			j := e.job(b, "hourly", "0 * * * *", false)
			for i := 1; i <= 14*24; i++ {
				r := e.backup(b, j, end.Add(-time.Duration(i)*time.Hour), store.StatusSuccess, int64(n)*1024)
				r.Files = files
				if err := e.st.UpdateRun(r); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportAllocs()
			for b.Loop() {
				d := e.c.BuildDigest(start, end)
				if d.Written != int64(n)*1024*168 || d.PrevWritten != d.Written {
					b.Fatal("inconsistent report totals")
				}
			}
		})
	}
}
