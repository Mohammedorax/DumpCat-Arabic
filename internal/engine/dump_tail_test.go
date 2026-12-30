package engine

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"
)

func TestDumpTailChunks(t *testing.T) {
	for _, limit := range []int{0, 1, 512, 2048, 4096} {
		out := newTail(limit)
		var all []byte
		for _, n := range []int{0, 1, limit, limit + 1, 13, 32768, 1, 17, 0, 64, 65536, 1} {
			data := make([]byte, n)
			for i := range data {
				data[i] = byte(i + len(all))
			}
			all = append(all, data...)
			wrote, err := out.Write(data)
			if err != nil || wrote != n {
				t.Fatal(wrote, err)
			}
			clear(data)
			if out.String() != string(all[max(0, len(all)-limit):]) {
				t.Fatalf("limit=%d write=%d", limit, n)
			}
		}
	}
}

func BenchmarkDumpWriters(b *testing.B) {
	for _, width := range []int{4096, 32768} {
		b.Run(fmt.Sprint(width), func(b *testing.B) {
			chunk := bytes.Repeat([]byte("x"), width)
			const size = 64 << 20
			b.SetBytes(size)
			b.ReportAllocs()
			for b.Loop() {
				tail := newTail(512)
				rc := NewRowCounter("db")
				out := io.MultiWriter(io.Discard, &head{max: 64 << 10, mark: []byte("_LOG_POS=")}, tail, rc)
				io.WriteString(out, "INSERT INTO events VALUES ('")
				for i := 0; i < size; i += width {
					if _, err := out.Write(chunk); err != nil {
						b.Fatal(err)
					}
				}
				io.WriteString(out, "');\n-- Dump comp")
				io.WriteString(out, "leted\n")
				if !strings.HasSuffix(tail.String(), "-- Dump completed\n") || rc.Tables()["db"]["events"] != 1 {
					b.Fatal("incomplete dump")
				}
			}
		})
	}
}
