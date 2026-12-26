package api

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestDesktopTickets(t *testing.T) {
	d := new(DesktopBridge)
	p := strings.Repeat("x", 44)
	var out bytes.Buffer
	d.Run(strings.NewReader("OPEN "+p+"\nSTOP\n"), &out, "setup")
	tok := strings.Fields(out.String())[3]
	if strings.Contains(out.String(), p) {
		t.Fatal("password in output")
	}
	if _, _, ok := d.redeem("invalid"); ok {
		t.Fatal("wrong ticket accepted")
	}
	if a, b, ok := d.redeem(tok); !ok || a != p || b != "setup" {
		t.Fatal("ticket rejected")
	}
	if _, _, ok := d.redeem(tok); ok {
		t.Fatal("replay accepted")
	}
	d.ticket = tok
	d.expires = time.Now().Add(-time.Minute)
	if _, _, ok := d.redeem(tok); ok {
		t.Fatal("expired ticket accepted")
	}
}

func TestDesktopStopBusy(t *testing.T) {
	calls := 0
	d := DesktopBridge{PrepareStop: func() bool { calls++; return calls > 1 }, Command: func(cmd string) string { return "ACTIVE" }}
	var out bytes.Buffer
	d.Run(strings.NewReader("UPDATE\nSTATUS\nUPDATE\n"), &out, "")
	if out.String() != "READY EXISTING\nBUSY\nACTIVE\nSTOPPING\n" {
		t.Fatal(out.String())
	}
}
