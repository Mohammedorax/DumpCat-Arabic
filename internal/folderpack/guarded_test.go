package folderpack

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckedSnapshotReuse(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "file")
	must(t, os.WriteFile(src, []byte("isolated fixture"), 0600))
	opt := Options{Sources: []string{src}, Dest: filepath.Join(root, "repo"), Format: "zstd", Threads: 1, Password: "fixture only"}
	file, err := Backup(context.Background(), opt)
	must(t, err)
	var guard checkedSnapshot
	_, key, err := decodeSnapshot(file, opt.Password, &guard)
	must(t, err)
	_, again, err := decodeSnapshot(file, opt.Password, &guard)
	must(t, err)
	if key == nil || again != key {
		t.Fatal("expected same operation to reuse the validated index")
	}
	if _, _, err := decodeSnapshot(file, "different", &guard); err == nil {
		t.Fatal("wrong password accepted")
	}
	original, err := unpack(file)
	must(t, err)
	for _, test := range []struct {
		name string
		edit func(*envelope)
	}{
		{"missing object", func(e *envelope) { e.Objects = nil }},
		{"different object", func(e *envelope) { e.Objects = []string{strings.Repeat("0", 64)} }},
		{"unencrypted", func(e *envelope) { e.Encrypted = false }},
		{"corrupt body", func(e *envelope) { e.Body = []byte("invalid") }},
		{"different body", func(e *envelope) { e.Body = []byte("not encrypted"); e.Checksum = digest(e.Body) }},
		{"changed version", func(e *envelope) { e.Version++ }},
	} {
		t.Run(test.name, func(t *testing.T) {
			e := original
			test.edit(&e)
			b, err := json.Marshal(e)
			must(t, err)
			must(t, os.WriteFile(file, b, 0600))
			if _, _, err := decodeSnapshot(file, opt.Password, &guard); err == nil {
				t.Fatal("modified index accepted")
			}
		})
	}
	b, err := json.Marshal(original)
	must(t, err)
	must(t, os.WriteFile(file, b, 0600))
	must(t, os.Remove(object(opt.Dest, original.Objects[0])))
	opt.Baseline = file
	if _, err := Backup(context.Background(), opt); err == nil {
		t.Fatal("missing payload ignored")
	}
}
