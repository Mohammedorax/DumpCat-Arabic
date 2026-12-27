package vault

import (
	"bytes"
	"context"
	"dumpcat/internal/folderpack"
	"dumpcat/internal/secret"
	"dumpcat/internal/store"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVault(t *testing.T) {
	root := t.TempDir()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	box, e := secret.Load(filepath.Join(root, "master.key"), "")
	must(e)
	db, e := store.Open(filepath.Join(root, "db"), box)
	must(e)
	defer db.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events := make(chan string, 8)
	alert := func(kind, status string) { events <- kind + "_" + status }
	m := NewWithAlerts(ctx, db, filepath.Join(root, "profile"), alert)
	defer func() { cancel(); m.Wait() }()
	var s State
	state := func() { must(json.Unmarshal(m.Snapshot(), &s)) }
	do := func(q Request) { _, e := m.Do(q); must(e) }
	src := filepath.Join(root, "projects")
	must(os.MkdirAll(src, 0700))
	data := bytes.Repeat([]byte("مشروع 123"), 9000)
	must(os.WriteFile(filepath.Join(src, "test.txt"), data, 0600))
	pass := "testing-only-1234"
	do(Request{Action: "save", Job: Job{Name: "test", Sources: []string{src}, Dest: filepath.Join(root, "local"), Encrypted: true, Format: "zstd", Keep: 2}, Password: pass})
	state()
	do(Request{Action: "run", ID: s.Jobs[0].ID})
	wait := func() {
		for i := 0; i < 300 && m.Busy(); i++ {
			time.Sleep(50 * time.Millisecond)
		}
		state()
	}
	wait()
	if len(s.Archives) != 1 || strings.Contains(string(m.Snapshot()), pass) {
		t.Fatalf("failed backup %s", s.Jobs[0].Error)
	}
	a := s.Archives[0]
	o, e := describe(ctx, id(), *a)
	must(e)
	if !o.valid() {
		t.Fatal("invalid offer")
	}
	k := strings.Repeat("AAAAAAA-", 7) + "AAAAAAA"
	r := &Manager{ctx: ctx, root: filepath.Join(root, "rx"), st: db, alert: alert}
	r.Devices = []*Device{{ID: k}}
	r.Enabled = true
	r.Mode = "receive"
	dest := filepath.Join(root, "remote")
	must(os.MkdirAll(r.in(k), 0700))
	must(os.MkdirAll(r.out(k), 0700))
	must(r.receive(k, dest, o))
	if len(r.Archives) > 0 {
		t.Fatal("premature acknowledgement")
	}
	for _, p := range o.Parts {
		must(copyPart(ctx, filepath.Dir(a.File), filepath.FromSlash(p.Path), filepath.Join(r.in(k), o.ID, p.Hash), p))
	}
	must(r.receive(k, dest, o))
	must(r.receive(k, dest, o))
	if len(r.Archives) != 1 {
		t.Fatal("receipt not idempotent")
	}
	if len(events) != 2 || <-events != "files_success" || <-events != "receive_success" {
		t.Fatal("expected one backup and one verified receipt notification")
	}
	var ack string
	must(read(r.out(k), o.ID+".ok", &ack))
	if ack != o.Parts[len(o.Parts)-1].Hash {
		t.Fatal("ack digest")
	}
	clean(r.in(k), o.ID)
	restored := filepath.Join(root, "restored")
	must(folderpack.Restore(ctx, r.Archives[0].File, restored, pass, nil))
	b, e := os.ReadFile(filepath.Join(restored, "projects", "test.txt"))
	must(e)
	if !bytes.Equal(b, data) {
		t.Fatal("restore mismatch")
	}
	bad := o
	bad.Job = "../evil"
	if bad.valid() {
		t.Fatal("accepted traversal")
	}
	bad = o
	bad.Parts[0].Hash = strings.Repeat("0", 64)
	if copyPart(ctx, src, "test.txt", filepath.Join(root, "bad"), part{Hash: bad.Parts[0].Hash, Size: int64(len(data))}) == nil {
		t.Fatal("accepted corruption")
	}
	t.Log("PASS encrypted snapshot delivery, delayed receipt, recovery after sender cleanup, traversal and corruption rejection")
}
