package engine

import (
	"io"
	"strings"
	"testing"
)

func BenchmarkSQLDumpCount(b *testing.B) {
	for _, tc := range []struct{ name, body string }{
		{"json", "'[" + strings.Repeat(`{\"event\":\"save\",\"id\":42},`, 4096) + "{}]'"},
		{"plain", "'" + strings.Repeat("a", 100000) + "'"},
		{"hex", "0x" + strings.Repeat("7abc", 25000)},
		{"short", "'hello'"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			row := "(" + tc.body + ")"
			n := (2 << 20) / (len(row) + 1)
			data := []byte("INSERT INTO events VALUES " + strings.Repeat(row+",", n-1) + row + ";\n")
			b.SetBytes(int64(len(data)))
			for b.Loop() {
				rc := NewRowCounter("app")
				dst := io.MultiWriter(io.Discard, &head{max: 64 * 1024, mark: []byte("_LOG_POS=")}, newTail(512), rc)
				for offset := 0; offset < len(data); offset += 32768 {
					if _, err := dst.Write(data[offset:min(offset+32768, len(data))]); err != nil {
						b.Fatal(err)
					}
				}
				if got := rc.Tables()["app"]["events"]; got != int64(n) {
					b.Fatalf("rows=%d want %d", got, n)
				}
			}
		})
	}
}
