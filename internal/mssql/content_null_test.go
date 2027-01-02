package mssql

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"hash"
	"testing"
	"time"
)

type nullRecorder struct {
	hash.Hash
	out []byte
}

func (c *nullRecorder) Write(b []byte) (int, error) {
	c.out = append(c.out, b...)
	return c.Hash.Write(b)
}

func TestNullEncodingParity(t *testing.T) {
	for _, n := range []int{0, 1, 2, 31, 63, 64, 65, 127, 128, 129, 1024} {
		for _, suffix := range [][]any{nil, {nil}, {"", nil, []byte(nil), nil, nil, int64(12), nil, "العربية", time.Time{}, nil, nil, []byte{0, 255}}} {
			row := append(make([]any, n), suffix...)
			var a, b rowSet
			old, newh := &nullRecorder{Hash: sha256.New()}, &nullRecorder{Hash: sha256.New()}
			a.legacyNullAdd(old, row)
			b.add(newh, row, &[1024]byte{})
			if !bytes.Equal(old.out, newh.out) || a != b {
				t.Fatalf("length %d, suffix %v", n, suffix)
			}
		}
	}
}

func BenchmarkLegacyNull(b *testing.B)   { benchNull(b, true, false) }
func BenchmarkBatchedNull(b *testing.B)  { benchNull(b, false, false) }
func BenchmarkLegacyDense(b *testing.B)  { benchNull(b, true, true) }
func BenchmarkBatchedDense(b *testing.B) { benchNull(b, false, true) }

func benchNull(b *testing.B, legacy, dense bool) {
	var s rowSet
	h := sha256.New()
	row := make([]any, 65)
	row[8], row[40], row[64] = int64(10), int64(11), make([]byte, 32)
	if dense {
		for i := 0; i < 64; i++ {
			row[i] = int64(i)
		}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if legacy {
			s.legacyNullAdd(h, row)
		} else {
			s.add(h, row, &[1024]byte{})
		}
	}
}

// Frozen v1 reference for byte parity and benchmark comparisons.
func (s *rowSet) legacyNullAdd(h hash.Hash, row []any) {
	h.Reset()
	for _, value := range row {
		switch v := value.(type) {
		case nil:
			h.Write([]byte{'N'})
		case []byte:
			fmt.Fprintf(h, "B%d:", len(v))
			h.Write(v)
		case string:
			fmt.Fprintf(h, "S%d:%s", len(v), v)
		case time.Time:
			fmt.Fprintf(h, "T%s;", v.Format(time.RFC3339Nano))
		default:
			fmt.Fprintf(h, "V%T:%v;", v, v)
		}
	}
	var b [32]byte
	h.Sum(b[:0])
	for i := range s.sum {
		s.sum[i] += binary.LittleEndian.Uint64(b[i*8:])
	}
	s.count++
}
