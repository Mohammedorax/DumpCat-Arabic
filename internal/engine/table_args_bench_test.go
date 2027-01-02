package engine

import (
	"fmt"
	"testing"
)

func BenchmarkDumpTableArgs(b *testing.B) {
	for _, tc := range []struct{ dbs, perDB int }{{1, 1}, {100, 0}, {100, 20}, {1000, 20}} {
		b.Run(fmt.Sprintf("%dx%d", tc.dbs, tc.perDB), func(b *testing.B) {
			var dbs, excluded []string
			for i := range tc.dbs {
				db := fmt.Sprintf("tenant_%04d", i)
				dbs = append(dbs, db)
				for n := range tc.perDB {
					excluded = append(excluded, fmt.Sprintf("%s.table_%d", db, n))
				}
			}
			for b.Loop() {
				index := TableExclusions(excluded)
				count := 0
				for _, db := range dbs {
					var args []string
					for _, table := range index[db] {
						args = append(args, "--ignore-table="+db+"."+table)
					}
					count += len(args)
				}
				if count != len(excluded) {
					b.Fatal(count)
				}
			}
		})
	}
}
