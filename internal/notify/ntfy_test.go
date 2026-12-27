package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"dumpcat/internal/store"
)

type phoneTransport func(*http.Request) (*http.Response, error)

func (f phoneTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestNtfyDelivery(t *testing.T) {
	if Types[0].Type != "ntfy" || !SecretKeys("ntfy")["topic"] {
		t.Fatal("ntfy must be first and its topic must be secret")
	}
	topic := NewPhoneTopic()
	cfg := map[string]string{"topic": topic, "backup_failed": "4", "restore_failed": "0", "daily_ar": "2"}
	if err := ValidatePhone(cfg); err != nil {
		t.Fatal(err)
	}
	ch := &store.NotifyChannel{Type: "ntfy", Config: cfg, Enabled: true}
	const private = "private-user-path"
	var last struct {
		Topic, Title, Message string
		Priority              int
	}
	calls, status := 0, 200
	n := New(nil)
	n.client.Transport = phoneTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != "https://ntfy.sh/" || r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" {
			t.Fatalf("unexpected request %v", r.URL)
		}
		b, err := io.ReadAll(r.Body)
		if err != nil || strings.Contains(string(b), private) || json.Unmarshal(b, &last) != nil {
			t.Fatal("bad payload or leak")
		}
		if last.Topic != topic || last.Title != "OraxBAK" || last.Message == "" {
			t.Fatal("invalid message")
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Location": {"https://invalid.example/"}}, Body: io.NopCloser(strings.NewReader(topic))}, nil
	})
	ctx := context.Background()
	ev := Event{Kind: "backup", Status: "failed", Title: private, Error: private, URL: private, Fields: map[string]string{"Host": private}}
	if err := n.deliver(ctx, ch, &ev); err != nil || calls != 1 || last.Priority != 4 || !strings.Contains(last.Message, "فشل") {
		t.Fatalf("failed alert: %v", err)
	}
	for _, e := range []Event{{Kind: "backup", Status: "success"}, {Kind: "restore", Status: "failed"}, {Kind: "unexpected", Status: "failed"}} {
		if err := n.deliver(ctx, ch, &e); err != nil || calls != 1 {
			t.Fatalf("disabled alert delivered: %v", err)
		}
	}
	if err := n.Test(ctx, ch); err != nil || calls != 2 || last.Priority != 3 {
		t.Fatalf("test: %v", err)
	}
	if !WantsReport(*ch, "daily_ar") || WantsReport(*ch, "digest") {
		t.Fatal("daily report filter")
	}
	d := &Digest{Daily: true, Jobs: []DigestJob{{Name: private, OK: 7, Failed: 2}}}
	if err := n.SendDigest(ctx, ch, d); err != nil || last.Priority != 2 || !strings.Contains(last.Message, "7") {
		t.Fatalf("summary: %v", err)
	}
	ch.Enabled = false
	if WantsReport(*ch, "daily_ar") {
		t.Fatal("disabled channel got a summary")
	}
	for _, code := range []int{307, 429, 503} {
		status = code
		before := calls
		if err := n.Test(ctx, ch); err == nil || strings.Contains(err.Error(), topic) || calls != before+1 {
			t.Fatalf("unsafe error or redirect for %d", status)
		}
	}
}

func TestNtfyRules(t *testing.T) {
	a, b := NewPhoneTopic(), NewPhoneTopic()
	if link, err := PhoneLink(a); a == b || err != nil || link != "ntfy://ntfy.sh/"+a {
		t.Fatal("invalid link or repeated topic")
	}
	for _, topic := range []string{"public", a + "?secure=false", "../topic", ""} {
		if err := ValidatePhone(map[string]string{"topic": topic}); err == nil {
			t.Fatal("accepted invalid phone topic")
		}
	}
	for _, v := range []string{"-1", "6", "01", "urgent", "", "  "} {
		if err := ValidatePhone(map[string]string{"topic": a, "backup_failed": v}); err == nil {
			t.Fatalf("accepted %q", v)
		}
	}
	for i := 0; i <= 5; i++ {
		v := string(rune('0' + i))
		cfg := map[string]string{"topic": a, "backup_failed": v}
		if err := ValidatePhone(cfg); err != nil || phonePriority(cfg, phoneRules[0]) != i {
			t.Fatalf("priority %d: %v", i, err)
		}
	}
}
