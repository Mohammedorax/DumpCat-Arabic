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
