package vault

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dumpcat/internal/folderpack"
	"dumpcat/internal/secret"
	"dumpcat/internal/store"
)

func TestSplitDeliveryRejectsChangedPart(t *testing.T) {
	ctx := context.Background()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	src, root := t.TempDir(), t.TempDir()
	must(os.WriteFile(filepath.Join(src, "note"), []byte("تجربة"), 0600))
	file, err := folderpack.Backup(ctx, folderpack.Options{
		Sources: []string{src}, Dest: t.TempDir(), Format: "zip", SplitMB: 1,
	})
	must(err)
	a := Archive{File: file, Name: "docs", Job: id()}
	o, err := describe(ctx, id(), a)
	must(err)
	payload := file + ".001"
	b, err := os.ReadFile(payload)
	must(err)
	b[0] ^= 1
	must(os.WriteFile(payload, b, 0600))
	if _, err := describe(ctx, id(), a); err == nil {
		t.Error("sender accepted bytes differing from the split index")
	}

	// An older sender may have computed a new transfer checksum for a
	// corrupted part. Even when that checksum matches, never acknowledge it.
	changed, err := checksum(ctx, payload)
	must(err)
	o.Parts[0].Hash = changed.Hash
	k := strings.Repeat("AAAAAAA-", 7) + "AAAAAAA"
	box, err := secret.Load(filepath.Join(root, "key"), "")
	must(err)
	db, err := store.Open(filepath.Join(root, "db"), box)
	must(err)
	defer db.Close()
	m := &Manager{root: root, ctx: ctx, st: db}
	m.Enabled = true
	m.Devices = []*Device{{ID: k}}
	must(os.MkdirAll(m.out(k), 0700))
	must(os.MkdirAll(m.in(k), 0700))
	dest := t.TempDir()
	must(m.receive(k, dest, o))
	for _, p := range o.Parts {
		must(copyPart(ctx, filepath.Dir(file), p.Path, filepath.Join(m.in(k), o.ID, p.Hash), p))
	}
	if err := m.receive(k, dest, o); err == nil || len(m.Archives) != 0 {
		t.Fatal("receiver accepted a damaged split archive")
	}
	if _, err := os.Stat(filepath.Join(m.out(k), o.ID+".ok")); !os.IsNotExist(err) {
		t.Fatal("acknowledged corrupted transfer")
	}
	// The rejected data must not obstruct a corrected retry.
	b[0] ^= 1
	must(os.WriteFile(payload, b, 0600))
	next, err := describe(ctx, id(), a)
	must(err)
	must(m.receive(k, dest, next))
	for _, p := range next.Parts {
		must(copyPart(ctx, filepath.Dir(file), p.Path, filepath.Join(m.in(k), next.ID, p.Hash), p))
	}
	must(m.receive(k, dest, next))
	if len(m.Archives) != 1 {
		t.Fatal("valid retry was not accepted")
	}
	var ack string
	data, err := os.ReadFile(filepath.Join(m.out(k), next.ID+".ok"))
	must(err)
	must(json.Unmarshal(data, &ack))
	if ack != next.Parts[len(next.Parts)-1].Hash {
		t.Fatal("bad receipt")
	}
	must(folderpack.Restore(ctx, m.Archives[0].File, filepath.Join(root, "restored"), "", nil))
}
