package folderpack

import (
	"os"
	"path/filepath"
	"testing"
)

func TestVerifyObjectBoundaries(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "chunk")
	for _, size := range []int{0, 1, 32767, 32768, 32769, blockSize * 2} {
		data := make([]byte, size)
		must(t, os.WriteFile(path, data, 0600))
		id := digest(data)
		must(t, verifyObject(path, id))
		if err := verifyObject(path, digest([]byte("other"))); err == nil {
			t.Fatal("accepted corrupt object", size)
		}
	}
	if err := verifyObject(root, ""); err == nil {
		t.Fatal("accepted directory")
	}
	must(t, os.Truncate(path, blockSize*2+1))
	if err := verifyObject(path, digest(make([]byte, blockSize*2+1))); err == nil {
		t.Fatal("accepted oversized object")
	}
}
