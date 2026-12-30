package vault

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dumpcat/internal/folderpack"
)

func TestLargeDeliveryWait(t *testing.T) {
	m, k, dest := deliveryReceiver(t)
	src := filepath.Join(t.TempDir(), "docs")
	deliveryOK(t, os.Mkdir(src, 0700))
	for i := range 65 {
		name := fmt.Sprintf("item-%d", i)
		deliveryOK(t, os.WriteFile(filepath.Join(src, name), []byte(name), 0600))
	}
	file, err := folderpack.Backup(t.Context(), folderpack.Options{Sources: []string{src}, Dest: t.TempDir(), Format: "zstd", Threads: 1})
	deliveryOK(t, err)
	o, err := describe(t.Context(), id(), Archive{File: file, Job: id(), Name: "docs"})
	deliveryOK(t, err)
	if len(o.Parts) < 64 || !o.valid() {
		t.Fatal("invalid fixture")
	}
	send := func(p part) {
		deliveryOK(t, copyPart(t.Context(), filepath.Dir(file), p.Path, filepath.Join(m.in(k), o.ID, p.Hash), p))
	}
	checkPending := func() {
		if _, err := os.Stat(filepath.Join(m.out(k), o.ID+".ok")); !os.IsNotExist(err) || len(m.Archives) != 0 {
			t.Fatal("premature receipt")
		}
	}
	deliveryOK(t, m.receive(k, dest, o))
	for _, p := range o.Parts[:len(o.Parts)-1] {
		send(p)
	}
	deliveryOK(t, m.receive(k, dest, o))
	checkPending()
	var requested []string
	deliveryOK(t, read(m.out(k), o.ID+".need", &requested))
	if !waitingForParts(m.in(k), o.ID, requested) {
		t.Fatal("missing final part")
	}
	bad := append([]string(nil), requested...)
	bad[12] = "../invalid"
	deliveryOK(t, put(m.out(k), o.ID+".need", bad))
	if err := m.receive(k, dest, o); err == nil || err.Error() != "invalid digest" {
		t.Fatal(err)
	}
	checkPending()
	deliveryOK(t, put(m.out(k), o.ID+".need", requested))
	final := o.Parts[len(o.Parts)-1]
	broken := filepath.Join(m.in(k), o.ID, final.Hash)
	deliveryOK(t, os.WriteFile(broken, make([]byte, final.Size), 0600))
	if err := m.receive(k, dest, o); err == nil {
		t.Fatal("accepted corrupt index")
	}
	checkPending()
	deliveryOK(t, os.Remove(broken))
	send(final)
	deliveryOK(t, m.receive(k, dest, o))
	var receipt string
	deliveryOK(t, read(m.out(k), o.ID+".ok", &receipt))
	if receipt != final.Hash || len(m.Archives) != 1 {
		t.Fatal("bad receipt")
	}
	output := filepath.Join(dest, "restore")
	deliveryOK(t, folderpack.Restore(t.Context(), m.Archives[0].File, output, "", nil))
	for i := range 65 {
		name := fmt.Sprintf("item-%d", i)
		data, err := os.ReadFile(filepath.Join(output, "docs", name))
		if err != nil || string(data) != name {
			t.Fatal(name, err)
		}
	}
}

func TestMissingProbeFallback(t *testing.T) {
	in := t.TempDir()
	k := id()
	want := []string{strings.Repeat("a", 64)}
	if waitingForParts(in, k, want) {
		t.Fatal("absent directory")
	}
	dir := filepath.Join(in, k)
	deliveryOK(t, os.Mkdir(dir, 0700))
	for _, file := range []string{"one", "two"} {
		deliveryOK(t, os.WriteFile(filepath.Join(dir, file), nil, 0600))
	}
	if waitingForParts(in, k, want) {
		t.Fatal("oversized listing")
	}
}
