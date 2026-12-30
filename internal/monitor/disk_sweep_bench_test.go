package monitor

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"dumpcat/internal/secret"
	"dumpcat/internal/store"
)

func BenchmarkDiskSweep(b *testing.B) {
	for _, n := range []int{1, 10, 100} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			dir := b.TempDir()
			box, err := secret.Load(filepath.Join(dir, "key"), "")
			if err != nil {
				b.Fatal(err)
			}
			path := filepath.Join(dir, "fixture.db")
			st, err := store.Open(path, box)
			if err != nil {
				b.Fatal(err)
			}
			defer st.Close()
			for i := 0; i < n; i++ {
				if err := st.CreateStorage(&store.Storage{Name: fmt.Sprint(i), Type: "local", Config: map[string]string{"path": dir}}); err != nil {
					b.Fatal(err)
				}
			}
			db, err := sql.Open("sqlite", path)
			if err != nil {
				b.Fatal(err)
			}
			defer db.Close()
			_, err = db.Exec("INSERT INTO runs(uuid,method,status,started_at) VALUES('job','mssql','success',1)")
			if err != nil {
				b.Fatal(err)
			}
			_, err = db.Exec("WITH RECURSIVE ids(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM ids WHERE i<50000) INSERT INTO run_locations(run_id,storage_id,path,status,size_bytes,created_at,updated_at) SELECT 1,1+(i%?),i,'ok',1048576,CASE WHEN i>47500 THEN ? ELSE 1 END,1 FROM ids", n, time.Now().Unix())
			if err != nil {
				b.Fatal(err)
			}
			c := Checker{Store: st, Disk: func(string) (int64, int64, error) { return 100 << 30, 80 << 30, nil }, incidents: map[string]*Incident{}}
			now := time.Now()
			for b.Loop() {
				seen := map[string]bool{}
				if c.checkDisks(now, seen) || len(seen) != n {
					b.Fatal(seen)
				}
			}
		})
	}
}
