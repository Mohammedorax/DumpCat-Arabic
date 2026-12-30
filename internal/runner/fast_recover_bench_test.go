package runner

import (
	"database/sql"
	"dumpcat/internal/store"
	"fmt"
	"path/filepath"
	"testing"
)

func BenchmarkFastRecovery(b *testing.B) {
	for _, count := range []int{1, 100, 5000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			path := filepath.Join(b.TempDir(), "fixture.db")
			st, err := store.Open(path, nil)
			if err != nil {
				b.Fatal(err)
			}
			defer st.Close()
			db, err := sql.Open("sqlite", path)
			if err != nil {
				b.Fatal(err)
			}
			defer db.Close()
			if _, err := db.Exec("WITH RECURSIVE seq(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM seq WHERE i<?) INSERT INTO servers(name,created_at,updated_at) SELECT 'fixture'||i,1,1 FROM seq", count); err != nil {
				b.Fatal(err)
			}
			if _, err := db.Exec("INSERT INTO settings(key,value) SELECT 'fastmode:'||id,'' FROM servers WHERE id%10=0"); err != nil {
				b.Fatal(err)
			}
			r := Runner{Store: st}
			for b.Loop() {
				r.RecoverFastMode()
			}
		})
	}
}
