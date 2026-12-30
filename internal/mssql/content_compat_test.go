package mssql

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math"
	"testing"
	"time"
)

// The digest is stored in backup metadata. Values from existing backups
// must still compare equal under the optimized encoder.
func TestContentFingerprintCompatibility(t *testing.T) {
	type custom int64
	row := []any{nil, []byte{}, []byte{0, 255}, "", "نجاح", math.Inf(1), math.NaN(), true, false, time.Unix(0, 1), int64(math.MinInt64), int64(math.MaxInt64), int64(0), int64(-12), custom(42), int32(4), uint64(81)}
	wide := make([]any, 150)
	for i := range wide {
		wide[i] = math.MinInt64 + int64(i)
	}
	rows := [][]any{row, wide, {}, {int64(9), int64(-7), "abc"}, row}
	var expected, actual rowSet
	var scratch [1024]byte
	h := sha256.New()
	for _, r := range rows {
		h.Reset()
		for _, value := range r {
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
		b := h.Sum(nil)
		for i := range expected.sum {
			expected.sum[i] += binary.LittleEndian.Uint64(b[i*8:])
		}
		expected.count++
		actual.add(h, r, &scratch)
		if actual != expected {
			t.Fatal("fingerprint changed")
		}
	}
}

func BenchmarkIntFingerprint(b *testing.B) {
	var set rowSet
	var scratch [1024]byte
	h := sha256.New()
	row := make([]any, 25)
	for i := range row {
		row[i] = int64(i + 16384)
	}
	for b.Loop() {
		set.add(h, row, &scratch)
	}
}
