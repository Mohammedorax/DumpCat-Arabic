package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dumpcat/internal/secret"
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
	ev.SQLBundle = true
	if err := n.deliver(ctx, ch, &ev); err != nil || calls != 3 || last.Priority != 4 || !strings.Contains(last.Message, "BAK") {
		t.Fatalf("failed SQL archive alert: %v", err)
	}
	ev.Status = "success"
	ev.SQLVerified = true
	if err := n.deliver(ctx, ch, &ev); err != nil || calls != 3 {
		t.Fatalf("SQL archive ignored muted successes: %v", err)
	}
	cfg["backup_success"] = "2"
	if err := n.deliver(ctx, ch, &ev); err != nil || calls != 4 || last.Priority != 2 || !strings.Contains(last.Message, "جميع الوجهات") {
		t.Fatalf("verified SQL archive alert: %v", err)
	}
	if !strings.Contains(last.Message, "احتُفظ") {
		t.Fatal("unclear cleanup-disabled result")
	}
	ev.SQLCleanup = true
	if err := n.deliver(ctx, ch, &ev); err != nil || calls != 5 || !strings.Contains(last.Message, "حُذفت") {
		t.Fatal("incorrect successful cleanup alert")
	}
	ev.Status = "partial"
	if err := n.deliver(ctx, ch, &ev); err != nil || calls != 6 || last.Priority != 4 || !strings.Contains(last.Message, "تعذّر إكمال حذف") {
		t.Fatal("cleanup failure not distinguished")
	}
	ev.SQLVerified = false
	if err := n.deliver(ctx, ch, &ev); err != nil || calls != 7 || !strings.Contains(last.Message, "لم يبدأ") {
		t.Fatal("partial destination result not distinguished")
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

func TestNtfyStoreDispatch(t *testing.T) {
	dir := t.TempDir()
	box, err := secret.Load(filepath.Join(dir, "key"), "")
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(filepath.Join(dir, "db"), box)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	topic := NewPhoneTopic()
	for _, c := range []store.NotifyChannel{
		{Type: "ntfy", Enabled: true, Config: map[string]string{"topic": topic, "backup_failed": "4", "daily_ar": "2"}},
		{Type: "ntfy", Enabled: false, Config: map[string]string{"topic": NewPhoneTopic(), "daily_ar": "4"}},
		{Type: "ntfy", Enabled: true, Config: map[string]string{"topic": NewPhoneTopic(), "backup_failed": "0", "receive_success": "0"}},
	} {
		if err := db.SaveChannel(&c); err != nil {
			t.Fatal(err)
		}
	}
	type push struct {
		Topic    string
		Priority int
	}
	deliveries := make(chan push, 12)
	n := New(db)
	n.client.Transport = phoneTransport(func(r *http.Request) (*http.Response, error) {
		var p push
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			return nil, err
		}
		deliveries <- p
		return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
	})
	expect := func(priority int) {
		t.Helper()
		select {
		case p := <-deliveries:
			if p.Topic != topic || p.Priority != priority {
				t.Fatal("unexpected subscription or priority")
			}
		case <-time.After(3 * time.Second):
			t.Fatal("missing notification")
		}
	}
	n.Send(Event{Kind: "backup", Status: "failed"})
	expect(4)
	n.FileEvent("receive", "success")
	expect(3)
	n.SendDigestAll(context.Background(), &Digest{Daily: true})
	expect(2)
	n.SendDigestAll(context.Background(), &Digest{})
	select {
	case <-deliveries:
		t.Fatal("disabled event, channel or summary was delivered")
	case <-time.After(100 * time.Millisecond):
	}
}
