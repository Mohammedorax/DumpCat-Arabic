package store

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func BenchmarkScheduleReads(b *testing.B) {
	for _, count := range []int{1, 1000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			s, err := Open(filepath.Join(b.TempDir(), "schedule.db"), nil)
			if err != nil {
				b.Fatal(err)
			}
			defer s.Close()
			_, err = s.db.Exec(`INSERT INTO servers(name,created_at,updated_at) VALUES('test',1,1);
WITH RECURSIVE seq(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM seq WHERE x<100)
INSERT INTO jobs(uuid,name,server_id,method,created_at,updated_at)
SELECT 'id'||x,'job'||x,1,'mssql',1,1 FROM seq`)
			if err != nil {
				b.Fatal(err)
			}
			files := make([]string, count)
			for i := range files {
				files[i] = fmt.Sprintf("{\"name\":\"db%d.bak\",\"size\":4096}", i)
			}
			_, err = s.db.Exec("INSERT INTO runs(uuid,job_id,server_id,method,status,started_at,verify_status,verified_at,files) SELECT uuid,id,1,method,'success',8,'ok',9,? FROM jobs", "["+strings.Join(files, ",")+"]")
			if err != nil {
				b.Fatal(err)
			}
			b.Run("startup", func(b *testing.B) {
				for b.Loop() {
					for i := int64(1); i <= 100; i++ {
						if r := s.SchedulerLastRun(i); r == nil || r.StartedAt.Unix() != 8 {
							b.Fatal(i)
						}
					}
				}
			})
			b.Run("nightly", func(b *testing.B) {
				for b.Loop() {
					for i := int64(1); i <= 100; i++ {
						r := s.SchedulerLastSuccess(i, "mssql")
						v := s.SchedulerLastCheck(i)
						if r == nil || v == nil || r.ID != v.ID || v.VerifiedAt.Unix() != 9 {
							b.Fatal(i)
						}
					}
				}
			})
		})
	}
}
