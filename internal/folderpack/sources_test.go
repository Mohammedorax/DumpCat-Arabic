package folderpack

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestExplicitSiblingSources(t *testing.T) {
	root := t.TempDir()
	a := filepath.Join(root, "a")
	ab := filepath.Join(root, "ab")
	x := filepath.Join(a, "invoice")
	y := filepath.Join(ab, "invoice")
	z := filepath.Join(a, "invoice2")
	for _, dir := range []string{a, ab} {
		must(t, os.Mkdir(dir, 0700))
	}
	for _, f := range []string{x, y, z} {
		must(t, os.WriteFile(f, []byte(f), 0600))
	}
	for _, sources := range [][]string{{x, x}, {a, x}, {x, a}, {ab, a, y}, {a, ab, a}, {x, filepath.Join(a, "INVOICE")}} {
		_, _, err := scan(context.Background(), Options{Sources: sources, Dest: filepath.Join(root, "dest")})
		if err == nil || err.Error() != "مصادر مكررة أو متداخلة" {
			t.Fatalf("%v: got %v", sources, err)
		}
	}
	// Siblings with shared prefixes are distinct. Equal leaf names in
	// separate directories retain their input order and archive aliases.
	files, _, err := scan(context.Background(), Options{Sources: []string{x, z, y}, Dest: filepath.Join(root, "dest")})
	must(t, err)
	if len(files) != 3 || files[0].Name != "invoice" || files[1].Name != "invoice2" || files[2].Name != "invoice-2" {
		t.Fatal(files)
	}
	if _, _, err := scan(context.Background(), Options{Sources: []string{x, z}, Dest: a}); err == nil {
		t.Fatal("source inside destination accepted")
	}
}
