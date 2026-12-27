package vault

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"dumpcat/internal/folderpack"
)

// Exercise repeated delivery and catalog reloads without starting transport
// or background jobs. This is a cycle test, not a wall-clock soak.
func TestDeliveryRecoveryCycles(t *testing.T) {
	const cycles, keep = 128, 3
	m, device, dest := deliveryReceiver(t)
	m.Retention = keep
	alerts := 0
	m.alert = func(kind, status string) {
		if kind == "receive" && status == "success" {
			alerts++
		}
	}
	ctx, job := t.Context(), id()
	src, packed := filepath.Join(t.TempDir(), "docs"), t.TempDir()
	deliveryOK(t, os.Mkdir(src, 0700))
	files := make([]string, cycles)
	expected := make(map[string]string, cycles)
	for i := range files {
		payload := fmt.Sprintf("نسخة %d", i)
		deliveryOK(t, os.WriteFile(filepath.Join(src, "note"), []byte(payload), 0600))
		file, err := folderpack.Backup(ctx, folderpack.Options{
			Sources: []string{src}, Dest: packed, Format: "zip", SplitMB: 1,
		})
		deliveryOK(t, err)
		files[i] = file
		expected[filepath.Base(file)] = payload
	}
	// Retention uses filename order, including a random suffix for timestamp ties.
	slices.Sort(files)
	for i, file := range files {
		o, err := describe(ctx, id(), Archive{File: file, Name: "docs", Job: job})
		deliveryOK(t, err)
		if len(o.Parts) != 2 {
			t.Fatalf("cycle %d: expected payload and index", i)
		}
		deliveryOK(t, m.receive(device, dest, o))
		send := func(p part) {
			deliveryOK(t, copyPart(ctx, packed, filepath.FromSlash(p.Path), filepath.Join(m.in(device), o.ID, p.Hash), p))
		}
		// Alternate the order and deliver the same incomplete offer twice.
		send(o.Parts[i%2])
		for range 2 {
			deliveryOK(t, m.receive(device, dest, o))
		}
		receipt := filepath.Join(m.out(device), o.ID+".ok")
		if _, err := os.Stat(receipt); !os.IsNotExist(err) || alerts != i || m.archive(device+"-"+o.ID) != nil {
			t.Fatalf("cycle %d: incomplete delivery acknowledged", i)
		}
		send(o.Parts[1-i%2])
		deliveryOK(t, m.receive(device, dest, o))
		deliveryOK(t, os.Remove(receipt))

		// Discard in-memory state before replaying the lost acknowledgement.
		raw, ok := m.st.GetKV("vault250")
		if !ok {
			t.Fatalf("cycle %d: missing durable catalog", i)
		}
		m = &Manager{root: m.root, ctx: ctx, st: m.st, alert: m.alert}
		deliveryOK(t, json.Unmarshal([]byte(raw), &m.persistent))
		for range 2 {
			deliveryOK(t, m.receive(device, dest, o))
		}
		var ack string
		deliveryOK(t, read(m.out(device), o.ID+".ok", &ack))
		count := min(i+1, keep)
		if ack != o.Parts[1].Hash || alerts != i+1 || len(m.Archives) != count {
			t.Fatalf("cycle %d: wrong receipt, alerts=%d, retained=%d", i, alerts, len(m.Archives))
		}
		for offset, a := range m.Archives {
			if filepath.Base(a.File) != filepath.Base(files[i-offset]) {
				t.Fatalf("cycle %d: unexpected archive at offset %d", i, offset)
			}
		}
		entries, err := os.ReadDir(filepath.Join(dest, device, job))
		deliveryOK(t, err)
		if len(entries) != 2*count {
			t.Fatalf("cycle %d: %d archive files, expected %d", i, len(entries), 2*count)
		}
		// Restore each archive just before expiry, including all final survivors.
		for offset, a := range m.Archives {
			if i != cycles-1 && offset != keep-1 {
				continue
			}
			out := filepath.Join(t.TempDir(), "restore")
			deliveryOK(t, folderpack.Restore(ctx, a.File, out, "", nil))
			b, err := os.ReadFile(filepath.Join(out, "docs", "note"))
			deliveryOK(t, err)
			if string(b) != expected[filepath.Base(a.File)] {
				t.Fatalf("cycle %d: restored data mismatch", i)
			}
		}
	}
	t.Logf("%d deliveries, lost receipts, catalog reloads and verified restores", cycles)
}
