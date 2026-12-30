package pgsql

import (
	"bytes"
	"testing"
)

func TestCopyBoundaries(t *testing.T) {
	for _, input := range []string{"alpha\n\\.\r\nend\n", "\\.abc\n\\.\n", "\n\\.\n", "\\\\.\n\\.\n"} {
		for i := 0; i <= len(input); i++ {
			c := new(lineCounter)
			for _, p := range []string{input[:i], input[i:]} {
				n, err := c.Write([]byte(p))
				if err != nil || n != len(p) {
					t.Fatal(n, err)
				}
			}
			if c.rows() != 1 {
				t.Errorf("split %d of %q counted %d", i, input, c.rows())
				break
			}
		}
	}
}

func BenchmarkCopyRows(b *testing.B) {
	data := bytes.Repeat(append(bytes.Repeat([]byte("x"), 511), '\n'), 64)
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		c := new(lineCounter)
		c.Write(data)
		if c.rows() != 64 {
			b.Fatal(c.rows())
		}
	}
}

func TestCopyMixedChunks(t *testing.T) {
	data := []byte("a\nb\nc\n\nalpha\\nbeta\t2\n\\\\.\n\\.\r\nignored\n")
	for step := 1; step <= len(data); step++ {
		c := new(lineCounter)
		for start := 0; start < len(data); start += step {
			c.Write(data[start:min(start+step, len(data))])
		}
		if c.rows() != 6 || !c.done {
			t.Fatalf("step %d got %+v", step, c)
		}
	}
}

func BenchmarkCopyNarrowRows(b *testing.B) {
	data := bytes.Repeat([]byte("1\n"), 16384)
	for b.Loop() {
		c := new(lineCounter)
		c.Write(data)
		if c.rows() != 16384 {
			b.Fatal(c.rows())
		}
	}
}
