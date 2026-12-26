package peer

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPeerPolicy(t *testing.T) {
	local := strings.Repeat("AAAAAAA-", 7) + "AAAAAAA"
	remote := strings.Repeat("BBBBBBB-", 7) + "BBBBBBB"
	cfg := object{"defaults": object{"device": object{}, "folder": object{}}, "options": object{"setting": "preserved"}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "test-key" {
			w.WriteHeader(401)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /rest/config":
			json.NewEncoder(w).Encode(cfg)
		case "PUT /rest/config":
			var next object
			if err := json.NewDecoder(r.Body).Decode(&next); err != nil {
				t.Error(err)
			}
			cfg = next
		case "GET /rest/db/completion":
			if r.URL.Query().Get("folder") != folderID(local, remote) {
				t.Error("wrong transfer direction")
			}
			json.NewEncoder(w).Encode(object{"globalBytes": 40000000000, "needBytes": 300})
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	e := &Engine{ctx: context.Background(), client: server.Client(), key: "test-key", base: server.URL + "/rest/", id: local}
	root := t.TempDir()
	send, receive := filepath.Join(root, "out"), filepath.Join(root, "in")
	for _, bad := range []string{"", local, "bad/../id", remote + "?x=1"} {
		if e.Pair(bad, "", send, receive) == nil {
			t.Fatal("accepted invalid peer")
		}
	}
	if e.Pair(remote, "", send, filepath.Join(send, "nested")) == nil {
		t.Fatal("accepted nested folder")
	}
	if _, err := StartLab(context.Background(), root, "10.10.0.1", "127.0.0.1"); err == nil {
		t.Fatal("lab endpoint not restricted")
	}
	for range 2 {
		if err := e.Pair(remote, "جهاز", send, receive); err != nil {
			t.Fatal(err)
		}
	}
	var state object
	if err := e.call("GET", "config", nil, &state); err != nil {
		t.Fatal(err)
	}
	f := state["folders"].([]any)
	if len(f) != 2 || len(state["devices"].([]any)) != 1 || f[0].(object)["type"] != "sendonly" || f[1].(object)["type"] != "receiveonly" || f[0].(object)["id"] != folderID(local, remote) || f[1].(object)["id"] != folderID(remote, local) {
		t.Fatal("pairing did not produce two directed folders")
	}
	if state["options"].(object)["setting"] != "preserved" {
		t.Fatal("lost settings")
	}
	if done, total, err := e.Progress(remote); err != nil || done != 39999999700 || total != 40000000000 {
		t.Fatal(done, total, err)
	}
	if err := e.Remove(remote); err != nil {
		t.Fatal(err)
	}
	if err := e.call("GET", "config", nil, &state); err != nil {
		t.Fatal(err)
	}
	if len(state["folders"].([]any))+len(state["devices"].([]any)) != 0 {
		t.Fatal("pair not removed")
	}
}

// DUMPCAT_TEST_SYNCTHING points to the same verified binary as the release.
// Both nodes are temporary and restricted to authenticated loopback TCP.
func TestPeerIntegration(t *testing.T) {
	exe := os.Getenv("DUMPCAT_TEST_SYNCTHING")
	if exe == "" {
		t.Skip("packaging integration only")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	endpoints := func() string {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		must(err)
		defer l.Close()
		return "tcp://" + l.Addr().String()
	}
	a, b := endpoints(), endpoints()
	for a == b {
		b = endpoints()
	}
	root1, root2 := t.TempDir(), t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 210*time.Second)
	defer cancel()
	node1, err := start(ctx, root1, exe, a, b)
	must(err)
	defer node1.Close()
	node2, err := start(ctx, root2, exe, b, a)
	must(err)
	defer func() {
		if node2 != nil {
			node2.Close()
		}
	}()
	x, y := node1.ID(), node2.ID()
	s1, r1 := t.TempDir(), t.TempDir()
	s2, r2 := t.TempDir(), t.TempDir()
	must(node1.Pair(y, "Receiver", s1, r1))
	must(node2.Pair(x, "Sender", s2, r2))
	must(node1.Limits(0, 0))
	wait := func(path string, data []byte) {
		t.Helper()
		for {
			if b, er := os.ReadFile(path); er == nil {
				if !bytes.Equal(data, b) {
					t.Fatal("received bytes differ")
				}
				return
			}
			select {
			case <-ctx.Done():
				t.Fatal("transfer timeout")
			case <-time.After(time.Second):
			}
		}
	}
	data := make([]byte, 8<<20)
	_, err = rand.Read(data)
	must(err)
	const file = "بيانات.bin"
	must(os.WriteFile(filepath.Join(s1, file), data, 0600))
	wait(filepath.Join(r2, file), data)
	online, kind, err := node1.Status(y)
	must(err)
	if !online || !strings.HasPrefix(kind, "tcp") {
		t.Fatalf("expected direct TCP, got %v %s", online, kind)
	}
	t.Logf("PASS directional transfer %d bytes SHA-256 %x", len(data), sha256.Sum256(data))
	must(node1.Pause(y, true))
	node2.Close()
	must(os.WriteFile(filepath.Join(s1, "next"), []byte("next"), 0600))
	node2, err = start(ctx, root2, exe, b, a)
	must(err)
	if node2.ID() != y {
		t.Fatal("identity changed")
	}
	must(node1.Pause(y, false))
	wait(filepath.Join(r2, "next"), []byte("next"))
	must(os.WriteFile(filepath.Join(s2, "receipt"), []byte("receipt"), 0600))
	wait(filepath.Join(r1, "receipt"), []byte("receipt"))
	must(node1.Remove(y))
	must(node2.Remove(x))
	t.Log("PASS pairing persisted across restart and verified reverse receipt")
}
