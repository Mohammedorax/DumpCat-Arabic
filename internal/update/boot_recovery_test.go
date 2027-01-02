package update

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestRetryBeforeDatabaseOnStagingFailure(t *testing.T) {
	e := installed(t)
	b := StartBoot(e.data, "1.1.0", e.exe, e.db)
	block := NewPath(e.exe) + ".tmp"
	if err := os.Mkdir(block, 0700); err != nil {
		t.Fatal(err)
	}
	if again, err := b.Fail("migration"); again || err == nil {
		t.Fatal("staging unexpectedly succeeded")
	}
	if restoreValue(t, e.db) != "db v2 (half migrated)" || read(t, e.exe) != "new binary" {
		t.Fatal("changed before staging")
	}
	if err := os.Remove(block); err != nil {
		t.Fatal(err)
	}
	b = StartBoot(e.data, "1.1.0", e.exe, e.db)
	if !b.GaveUp() {
		t.Fatal("retry not required", b.Err())
	}
	if again, err := b.Fail("retry"); !again || err != nil {
		t.Fatal(err)
	}
	if restoreValue(t, e.db) != "db v1" || read(t, e.exe) != "old binary" {
		t.Fatal("missing rollback")
	}
}

func TestHealthyResultFailurePreservesRecovery(t *testing.T) {
	e := installed(t)
	b := StartBoot(e.data, "1.1.0", e.exe, e.db)
	if err := os.Mkdir(filepath.Join(Dir(e.data), "last.json.tmp"), 0700); err != nil {
		t.Fatal(err)
	}
	b.Healthy()
	if b.Err() == nil || b.Active() {
		t.Fatal("ignored result failure")
	}
	if p, err := LoadPending(e.data); p == nil || err != nil || read(t, PreviousExe(e.data)) != "old binary" {
		t.Fatal("lost recovery", err)
	}
}

func TestRecoveryRejectsWrongDB(t *testing.T) {
	e := installed(t)
	p, err := LoadPending(e.data)
	if err != nil {
		t.Fatal(err)
	}
	p.Restoring = true
	p.DBPath = filepath.Join(e.data, "unrelated.db")
	if err := SavePending(e.data, p); err != nil {
		t.Fatal(err)
	}
	b := StartBoot(e.data, "1.1.0", e.exe, e.db)
	if b.Err() == nil || b.Active() {
		t.Fatal("accepted incorrect DB")
	}
	if restoreValue(t, e.db) != "db v2 (half migrated)" {
		t.Fatal("changed database")
	}
}

func TestForcedReinstallAndManualRetry(t *testing.T) {
	e := installed(t)
	p, err := LoadPending(e.data)
	if err != nil {
		t.Fatal(err)
	}
	p.ToVersion = p.FromVersion
	if err := SavePending(e.data, p); err != nil {
		t.Fatal(err)
	}
	b := StartBoot(e.data, "1.0.0", e.exe, e.db)
	if !b.Active() || b.GaveUp() {
		t.Fatal(b.Err())
	}
	b.Healthy()
	if b.Err() != nil {
		t.Fatal(b.Err())
	}
	p.Kind = "rollback"
	p.Previous = ""
	p.Restoring = true
	if err := SavePending(e.data, p); err != nil {
		t.Fatal(err)
	}
	b = StartBoot(e.data, "1.0.0", e.exe, e.db)
	if !b.GaveUp() {
		t.Fatal("missing retry")
	}
	if again, err := b.Fail("retry"); !again || err != nil {
		t.Fatal(err)
	}
	b = StartBoot(e.data, "1.0.0", e.exe, e.db)
	if !b.Active() || b.GaveUp() {
		t.Fatal("loop", b.Err())
	}
	b.Healthy()
	if b.Err() != nil || restoreValue(t, e.db) != "db v1" || read(t, e.exe) != "old binary" {
		t.Fatal("reinstall recovery", b.Err())
	}
}

func TestOfflineSwapFailureAfterRestore(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows rename obstruction")
	}
	e := installed(t)
	b := StartBoot(e.data, "1.1.0", e.exe, e.db)
	b.Healthy()
	if b.Err() != nil {
		t.Fatal(b.Err())
	}
	block := e.exe + ".old"
	if err := os.Mkdir(block, 0700); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(block, "block")
	if err := os.WriteFile(keep, []byte("lock"), 0600); err != nil {
		t.Fatal(err)
	}
	o := Offline{Version: "1.1.0", Exe: e.exe, DBPath: e.db, DataDir: e.data}
	if _, err := o.Rollback("operator"); err == nil {
		t.Fatal("expected blocked binary swap")
	}
	if restoreValue(t, e.db) != "db v1" || read(t, e.exe) != "new binary" {
		t.Fatal("unexpected intermediate state")
	}
	p, err := LoadPending(e.data)
	if err != nil || p == nil || !p.Restoring {
		t.Fatal("missing intent", err)
	}
	if err := os.Remove(keep); err != nil {
		t.Fatal(err)
	}
	if version, err := o.Rollback("operator"); err != nil || version != "1.0.0" {
		t.Fatal(version, err)
	}
	if p, err := LoadPending(e.data); err != nil || p != nil {
		t.Fatal("pending retained", err)
	}
	if read(t, e.exe) != "old binary" || restoreValue(t, e.db) != "db v1" {
		t.Fatal("incomplete retry")
	}
}

func TestInvalidManualSnapshotDoesNotArmRetry(t *testing.T) {
	e := installed(t)
	b := StartBoot(e.data, "1.1.0", e.exe, e.db)
	b.Healthy()
	if b.Err() != nil {
		t.Fatal(b.Err())
	}
	snap := LoadResult(e.data).Snapshot
	if err := os.WriteFile(snap, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	o := Offline{Version: "1.1.0", Exe: e.exe, DBPath: e.db, DataDir: e.data}
	if _, err := o.Rollback("operator"); err == nil {
		t.Fatal("accepted broken snapshot")
	}
	if p, err := LoadPending(e.data); err != nil || p != nil {
		t.Fatal("pending armed", err)
	}
	if read(t, e.exe) != "new binary" || restoreValue(t, e.db) != "db v2 (half migrated)" {
		t.Fatal("live data changed")
	}
}
