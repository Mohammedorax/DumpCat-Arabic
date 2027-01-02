package tasklog

import (
	"bytes"
	"fmt"
	"testing"
)

func BenchmarkFragmentedToolLog(b *testing.B) {
	for _, width := range []int{256, 1024, 32768} {
		chunk := bytes.Repeat([]byte("x"), width)
		b.Run(fmt.Sprint(width), func(b *testing.B) {
			b.SetBytes(8 << 20)
			for b.Loop() {
				lg := Discard()
				w := lg.Writer("[dump] ")
				for i := 0; i < 8<<20; i += width {
					w.Write(chunk)
				}
				w.Close()
				if len(lg.Tail(60)) != 60 {
					b.Fatal("missing log tail")
				}
			}
		})
	}
}
