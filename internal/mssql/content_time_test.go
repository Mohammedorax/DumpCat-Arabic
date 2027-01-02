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

type timestampRecorder struct {
	hash.Hash
	out []byte
}

func (c *timestampRecorder) Write(b []byte) (int, error) {
	c.out = append(c.out, b...)
	return c.Hash.Write(b)
}

func TestDateEncodingParity(t *testing.T) {
	var a, b rowSet
	var scratch [1024]byte
	for _, year := range []int{-1, 1, 1900, 2000, 9999, 10000} {
		for _, offset := range []int{-12 * 3600, 0, 20700, 14 * 3600} {
			for _, ns := range []int{0, 12300000, 999999999} {
				d := time.Date(year, 1, 1, 0, 1, 2, ns, time.FixedZone("local", offset))
				row := []any{nil, d, "ASCII", d.UTC(), "العربية∑", []byte{0, 255}, int64(-15), time.Time{}, d, nil}
				old, newh := &timestampRecorder{Hash: sha256.New()}, &timestampRecorder{Hash: sha256.New()}
				a.legacyAdd(old, row)
				b.add(newh, row, &scratch)
				if !bytes.Equal(old.out, newh.out) || a != b {
					t.Fatal(d)
				}
			}
		}
	}
}

func BenchmarkLegacyDate(b *testing.B) { benchDate(b, true) }
func BenchmarkReusedDate(b *testing.B) { benchDate(b, false) }

func benchDate(b *testing.B, legacy bool) {
	var scratch [1024]byte
	var s rowSet
	h := sha256.New()
	d := time.Date(2024, 1, 1, 0, 1, 2, 123456700, time.UTC)
	row := []any{d, d, d, d, d, d, make([]byte, 32)}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if legacy {
			s.legacyAdd(h, row)
		} else {
			s.add(h, row, &scratch)
		}
	}
}

// Frozen v1 encoder for byte-level comparisons and benchmarks.
func (s *rowSet) legacyAdd(h hash.Hash, row []any) {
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
