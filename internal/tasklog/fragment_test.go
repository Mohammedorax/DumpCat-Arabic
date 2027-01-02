package tasklog

import (
	"slices"
	"strings"
	"testing"
)

func TestToolOutputChunks(t *testing.T) {
	const text = "start\r\nمرحبا secret \t\rnext\n\nend"
	for split := 0; split <= len(text); split++ {
		lg := Discard()
		lg.Redact("secret")
		w := lg.Writer("tool: ")
		for _, part := range []string{text[:split], "", text[split:]} {
			n, err := w.Write([]byte(part))
			if n != len(part) || err != nil {
				t.Fatal(n, err)
			}
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		want := []string{"tool: start", "tool: مرحبا ******", "tool: next", "tool: end"}
		if got := lg.Tail(60); !slices.Equal(got, want) {
			t.Fatalf("cut %d got %q", split, got)
		}
	}
}
func TestToolOutputLimits(t *testing.T) {
	lg := Discard()
	w := lg.Writer(">")
	line := strings.Repeat("a", 64*1024)
	w.Write([]byte(line))
	if len(lg.Tail(1)) != 0 {
		t.Fatal("early flush")
	}
	w.Write([]byte("b"))
	if got := lg.Tail(1); len(got) != 1 || got[0] != ">"+line+"b" {
		t.Fatal("line limit")
	}
	w.Write([]byte(strings.Repeat("x\r", maxLinesPerWriter) + "end"))
	w.Close()
	if got := lg.Tail(2); !slices.Equal(got, []string{">x", ">... (output truncated)"}) {
		t.Fatal(got)
	}
}
