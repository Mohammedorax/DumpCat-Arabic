package tasklog

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func BenchmarkToolLog(b *testing.B) {
	for _, n := range []int{100, 500000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			chunk := bytes.Repeat([]byte(strings.Repeat("x", 199)+"\n"), 100)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				l := Discard()
				w := l.Writer("tool ")
				for j := 0; j < n; j += 100 {
					if m, err := w.Write(chunk); err != nil || m != len(chunk) {
						b.Fatal(m, err)
					}
				}
				if err := w.Close(); err != nil {
					b.Fatal(err)
				}
				if (n >= maxLinesPerWriter) != (l.Tail(1)[0] == "tool ... (output truncated)") {
					b.Fatal("wrong last line")
				}
			}
		})
	}
}
func BenchmarkToolFragments(b *testing.B) {
	chunk := bytes.Repeat([]byte("x"), 256)
	for i := 0; i < b.N; i++ {
		l := Discard()
		w := l.Writer("tool ")
		for j := 0; j < 32768; j++ {
			if m, err := w.Write(chunk); err != nil || m != len(chunk) {
				b.Fatal(m, err)
			}
		}
		if err := w.Close(); err != nil {
			b.Fatal(err)
		}
		if len(l.Tail(60)) != 60 {
			b.Fatal("missing fragments")
		}
	}
}
func TestToolFragmentBoundaries(t *testing.T) {
	l := Discard()
	l.Redact("secret")
	w := l.Writer("tool ")
	long := strings.Repeat("z", 64*1024)
	for _, part := range []string{"sec", "ret  \r", "\n \t\nfirst", " row\nabc", "\rdef\n", long, "z", "last"} {
		if m, err := w.Write([]byte(part)); err != nil || m != len(part) {
			t.Fatal(m, err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	want := []string{"tool ******", "tool first row", "tool abc", "tool def", "tool " + long + "z", "tool last"}
	got := l.Tail(60)
	if len(got) != len(want) {
		t.Fatal(len(got))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatal(i)
		}
	}
}
func TestToolWriterLimit(t *testing.T) {
	l := Discard()
	w := l.Writer("p ")
	for _, p := range [][]byte{bytes.Repeat([]byte("x\n"), maxLinesPerWriter-2), []byte("kept\r\ncut\nrest"), []byte("ignored\n")} {
		if n, err := w.Write(p); err != nil || n != len(p) {
			t.Fatal(n, err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(l.Tail(2), "/"); got != "p kept/p ... (output truncated)" {
		t.Fatal(got)
	}
}
