package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dumpcat/internal/notify"
	"dumpcat/internal/storage"
	"dumpcat/internal/store"
)

func TestNtfyPairAndSave(t *testing.T) {
	f := newMCPFixture(t)
	admin := f.token(store.RoleAdmin, store.TokenFull)
	const pair = "/api/notifications/ntfy-pair"
	call := func(method, path, token, body string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, r)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s: %d (want %d)", method, path, w.Code, want)
		}
		return w.Body.String()
	}
	call("POST", pair, f.token(store.RoleViewer, store.TokenFull), "{}", 403)
	call("POST", pair, f.token(store.RoleAdmin, store.TokenRead), "{}", 403)
	p := map[string]string{}
	if err := json.Unmarshal([]byte(call("POST", pair, admin, "{}", 200)), &p); err != nil {
		t.Fatal(err)
	}
	link, err := notify.PhoneLink(p["topic"])
	if err != nil {
		t.Fatal(err)
	}
	buf, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(p["qr"], "data:image/png;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := png.Decode(bytes.NewReader(buf)); err != nil {
		t.Fatal(err)
	}
	// Optional independent QR decoder in CI, temporary test topic only.
	if dir := os.Getenv("NTFY_TEST_QR_DIR"); dir != "" {
		if err := os.WriteFile(filepath.Join(dir, "phone.png"), buf, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "expected.txt"), []byte(link), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if channels, err := f.st.ListChannels(); err != nil || len(channels) != 0 {
		t.Fatal("pair preview saved a channel")
	}
	save := func(topic, priority string) string {
		b, _ := json.Marshal(channelInput{Type: "ntfy", Enabled: true, Config: map[string]string{"topic": topic, "backup_failed": priority}})
		return string(b)
	}
	const path = "/api/notifications"
	call("POST", path, admin, save(p["topic"], "7"), 400)
	body := call("POST", path, admin, save(p["topic"], "4"), 200)
	var saved store.NotifyChannel
	if err := json.Unmarshal([]byte(body), &saved); err != nil || saved.ID == 0 || saved.Config["topic"] != storage.SecretMask {
		t.Fatal("missing saved id or unmasked topic")
	}
	if strings.Contains(call("GET", path, admin, "", 200), p["topic"]) {
		t.Fatal("topic leaked in list")
	}
	url := fmt.Sprintf("%s/%d", path, saved.ID)
	call("PUT", url, admin, save(storage.SecretMask, "0"), 200)
	ch, err := f.st.GetChannel(saved.ID)
	if err != nil || ch.Config["topic"] != p["topic"] || ch.Config["backup_failed"] != "0" {
		t.Fatal("masked update lost the original topic or priority")
	}
	body = call("POST", pair, admin, fmt.Sprintf(`{"id":%d}`, saved.ID), 200)
	if !strings.Contains(body, p["topic"]) {
		t.Fatal("reopening changed the saved subscription")
	}
	next := notify.NewPhoneTopic()
	call("PUT", url, admin, save(next, "5"), 200)
	ch, err = f.st.GetChannel(saved.ID)
	if err != nil || ch.Config["topic"] != next {
		t.Fatal("rotation did not persist")
	}
}
