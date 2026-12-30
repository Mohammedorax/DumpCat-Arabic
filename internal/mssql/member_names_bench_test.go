package mssql

import (
	"fmt"
	"strconv"
	"testing"
)

func BenchmarkArabicBundleNames(b *testing.B) {
	for _, n := range []int{1, 100, 1000} {
		for _, collide := range []bool{false, true} {
			b.Run(fmt.Sprintf("%d/common=%t", n, collide), func(b *testing.B) {
				names := make([]string, n)
				for i := range names {
					p := "شركة_التجارة_العربية_لفروع_الصيدليات_"
					suffix := strconv.Itoa(i)
					names[i] = p + suffix
					if !collide {
						names[i] = suffix + p
					}
				}
				for b.Loop() {
					used := map[string]int{}
					for _, db := range names {
						backupMemberName(db, true, used)
					}
					if len(used) != n {
						b.Fatal(len(used))
					}
				}
			})
		}
	}
}
