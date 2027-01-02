package update

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestRestoreDBWithoutDeleteSharing(t *testing.T) {
	dir := t.TempDir()
	live, snap := filepath.Join(dir, "live.db"), filepath.Join(dir, "snap.db")
	makeRestoreDB(t, live, "v2")
	makeRestoreDB(t, snap, "v1")
	name, err := windows.UTF16PtrFromString(live)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(h)
	if err := os.Rename(live, live+".other"); err == nil {
		t.Fatal("test did not block rename")
	}
	if err := RestoreDB(live, snap); err != nil {
		t.Fatal(err)
	}
	if got := restoreValue(t, live); got != "v1" {
		t.Fatal(got)
	}
}
