package mssql

import (
	"dumpcat/internal/engine"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func BenchmarkClosedLogQueue(b *testing.B) {
	for _, count := range []int{1, 128, 1024} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			dir := b.TempDir()
			s := &logStream{h: &engine.LogHost{Dir: dir}}
			for i := range count {
				name := filepath.Join(dir, fmt.Sprintf("%08d-catalog.trn", i))
				if err := os.WriteFile(name, []byte("opaque"), 0600); err != nil {
					b.Fatal(err)
				}
				if err := os.WriteFile(name+".json", []byte("{}"), 0600); err != nil {
					b.Fatal(err)
				}
			}
			for b.Loop() {
				got := s.Closed()
				if len(got) != count || got[0] != "00000000-catalog.trn" {
					b.Fatal(got)
				}
			}
		})
	}
}
