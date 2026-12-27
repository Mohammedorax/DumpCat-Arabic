package vault

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"dumpcat/internal/folderpack"
	"dumpcat/internal/secret"
	"dumpcat/internal/store"
)

func deliveryOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func deliveryReceiver(t *testing.T) (*Manager, string, string) {
	t.Helper()
	k := strings.Repeat("AAAAAAA-", 7) + "AAAAAAA"
	root := t.TempDir()
	box, err := secret.Load(filepath.Join(root, "key"), "")
	deliveryOK(t, err)
	db, err := store.Open(filepath.Join(root, "db"), box)
	deliveryOK(t, err)
	t.Cleanup(func() { db.Close() })
	m := &Manager{root: root, ctx: t.Context(), st: db}
	m.Enabled = true
	m.Devices = []*Device{{ID: k}}
	deliveryOK(t, os.MkdirAll(m.out(k), 0700))
	deliveryOK(t, os.MkdirAll(m.in(k), 0700))
	return m, k, t.TempDir()
}

func TestDeliveryRequestsLostParts(t *testing.T) {
	src := t.TempDir()
	deliveryOK(t, os.WriteFile(filepath.Join(src, "note"), []byte("payload"), 0600))
	file, err := folderpack.Backup(t.Context(), folderpack.Options{
		Sources: []string{src}, Dest: t.TempDir(), Format: "zip", SplitMB: 1,
	})
	deliveryOK(t, err)
	o, err := describe(t.Context(), id(), Archive{File: file, Name: "docs", Job: id()})
	deliveryOK(t, err)
	if len(o.Parts) != 2 {
		t.Fatal("expected one volume and its index")
	}
	for i, name := range []string{"payload", "index"} {
		t.Run(name, func(t *testing.T) {
			m, k, dir := deliveryReceiver(t)
			cached, wanted := o.Parts[i], o.Parts[1-i]
			target := filepath.Join(dir, k, o.Job, cached.Path)
			send := func(p part) {
				deliveryOK(t, copyPart(t.Context(), filepath.Dir(file), p.Path, filepath.Join(m.in(k), o.ID, p.Hash), p))
			}
			deliveryOK(t, copyPart(t.Context(), filepath.Dir(file), cached.Path, target, cached))
			deliveryOK(t, m.receive(k, dir, o))
			var need []string
			deliveryOK(t, read(m.out(k), o.ID+".need", &need))
			if !slices.Equal(need, []string{wanted.Hash}) {
				t.Fatalf("wrong initial request: %v", need)
			}
			deliveryOK(t, os.Remove(target))
			send(wanted)
			deliveryOK(t, m.receive(k, dir, o))
			deliveryOK(t, read(m.out(k), o.ID+".need", &need))
			if !slices.Contains(need, cached.Hash) {
				t.Fatal("missing part was not requested again")
			}
			if _, err := os.Stat(filepath.Join(m.out(k), o.ID+".ok")); !os.IsNotExist(err) || len(m.Archives) != 0 {
				t.Fatal("premature receipt")
			}
			send(cached)
			deliveryOK(t, m.receive(k, dir, o))
			var ack string
			deliveryOK(t, read(m.out(k), o.ID+".ok", &ack))
			if ack != o.Parts[1].Hash || len(m.Archives) != 1 {
				t.Fatal("invalid receipt")
			}
			deliveryOK(t, folderpack.Restore(t.Context(), m.Archives[0].File, filepath.Join(dir, "restore"), "", nil))
		})
	}
}

func TestDeliveryOutOfOrderRetention(t *testing.T) {
	m, k, dir := deliveryReceiver(t)
	m.Retention = 1
	alerts := 0
	m.alert = func(kind, status string) {
		if kind == "receive" && status == "success" {
			alerts++
		}
	}
	src, sourceDir, job := t.TempDir(), t.TempDir(), id()
	deliveryOK(t, os.WriteFile(filepath.Join(src, "shared"), []byte("common data"), 0600))
	var files []string
	for range 4 {
		file, err := folderpack.Backup(t.Context(), folderpack.Options{Sources: []string{src}, Dest: sourceDir, Format: "zstd"})
		deliveryOK(t, err)
		files = append(files, file)
	}
	slices.Sort(files)
	// The newest remains protected while older, explicitly requested snapshots arrive.
	for i, index := range []int{2, 1, 0, 3} {
		o, err := describe(t.Context(), id(), Archive{File: files[index], Job: job, Name: "docs"})
		deliveryOK(t, err)
		deliveryOK(t, m.receive(k, dir, o))
		var need []string
		deliveryOK(t, read(m.out(k), o.ID+".need", &need))
		for _, p := range o.Parts {
			if slices.Contains(need, p.Hash) {
				deliveryOK(t, copyPart(t.Context(), sourceDir, filepath.FromSlash(p.Path), filepath.Join(m.in(k), o.ID, p.Hash), p))
			}
		}
		deliveryOK(t, m.receive(k, dir, o))
		deliveryOK(t, m.receive(k, dir, o))
		var ack string
		deliveryOK(t, read(m.out(k), o.ID+".ok", &ack))
		a := m.archive(k + "-" + o.ID)
		if a == nil || alerts != i+1 || ack != o.Parts[len(o.Parts)-1].Hash {
			t.Fatalf("receipt replay or immediate deletion on arrival %d", i)
		}
		want := 1
		if index < 2 {
			want = 2
		}
		if len(m.Archives) != want {
			t.Fatalf("kept %d, want %d", len(m.Archives), want)
		}
		if _, err := os.Stat(filepath.Join(dir, k, job, filepath.Base(files[max(index, 2)]))); err != nil {
			t.Fatal("lost newest snapshot", err)
		}
		for _, v := range m.Archives {
			deliveryOK(t, folderpack.Restore(t.Context(), v.File, filepath.Join(t.TempDir(), "restore"), "", nil))
		}
	}
}
