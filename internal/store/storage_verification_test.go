package store

import (
	"errors"
	"path/filepath"
	"testing"

	"dumpcat/internal/secret"
)

func TestRecoveryStorageVerification(t *testing.T) {
	dir := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	key, err := secret.Load(filepath.Join(dir, "master.key"), "")
	must(err)
	s, err := Open(filepath.Join(dir, "catalog.db"), key)
	must(err)
	defer s.Close()
	a := &Storage{Name: "disk", Type: "local", Config: map[string]string{"path": dir}}
	b := &Storage{Name: "mirror", Type: "local", Config: map[string]string{"path": t.TempDir()}}
	must(s.CreateStorage(a))
	must(s.CreateStorage(b))
	must(s.RecordStorageTest(a, true, "connected"))
	run := &Run{UUID: "backup", Method: MethodMSSQL, Status: StatusSuccess}
	must(s.CreateRun(run))
	add := func(st *Storage) int64 {
		t.Helper()
		loc := &RunLocation{RunID: run.ID, StorageID: &st.ID, StorageType: st.Type, Status: LocOK, Path: "backup"}
		must(s.AddLocation(loc))
		must(s.RecordCopyCheck(loc.ID, ""))
		must(s.RefreshCopyChecks(run.ID))
		return loc.ID
	}
	first := add(a)
	second := add(b)
	check := func(want string, num int) *Run {
		t.Helper()
		r, err := s.GetRun(run.ID)
		must(err)
		if r.VerifyStatus != want || len(r.Locations) != num {
			t.Fatalf("wanted %q with %d copies, got %q with %d", want, num, r.VerifyStatus, len(r.Locations))
		}
		return r
	}
	a.Name = "renamed"
	must(s.UpdateStorage(a))
	b.Config["token"] = "refreshed"
	must(s.UpdateStorageConfig(b.ID, b.Config))
	check("ok", 2)
	disk, err := s.GetStorage(a.ID)
	must(err)
	if disk.LastTestOK == nil || !*disk.LastTestOK {
		t.Fatal("rename discarded connection test")
	}
	a.Config["path"] = t.TempDir()
	s.SetRunVerify(run.ID, "running", "")
	if !errors.Is(s.UpdateStorage(a), ErrStorageBusy) || !errors.Is(s.DeleteStorage(a.ID), ErrStorageBusy) {
		t.Fatal("changed storage during verification")
	}
	must(s.RefreshCopyChecks(run.ID))
	a.Name = b.Name
	if s.UpdateStorage(a) == nil {
		t.Fatal("accepted duplicate name")
	}
	check("ok", 2)
	disk, err = s.GetStorage(a.ID)
	must(err)
	if disk.Config["path"] != dir || disk.LastTestOK == nil {
		t.Fatal("failed edit did not roll back connection state")
	}
	a.Name = "renamed"
	must(s.UpdateStorage(a))
	stale := &RunLocation{RunID: run.ID, StorageID: &a.ID, StorageType: disk.Type, Status: LocUploading, Path: "old"}
	if err := s.AddUploadLocation(stale, disk); !errors.Is(err, ErrStorageChanged) || stale.ID != 0 {
		t.Fatalf("stale upload registered: %v", err)
	}
	if err := s.RecordStorageTest(disk, true, "old path"); !errors.Is(err, ErrStorageChanged) {
		t.Fatalf("stale test result accepted: %v", err)
	}
	r := check("partial", 2)
	for _, loc := range r.Locations {
		if loc.ID == first && (loc.Verification != "" || loc.CheckedAt != 0 || loc.CheckError != "") {
			t.Fatal("new path inherited old verification")
		}
		if loc.ID == second && loc.Verification != "ok" {
			t.Fatal("lost unaffected copy proof")
		}
	}
	disk, err = s.GetStorage(a.ID)
	must(err)
	if disk.LastTestOK != nil || disk.LastTestAt != nil || disk.LastTestMsg != "" {
		t.Fatal("new path inherited old connection test")
	}
	must(s.RecordCopyCheck(first, ""))
	must(s.RecordCopyCheck(second, "bad checksum"))
	must(s.RefreshCopyChecks(run.ID))
	a.Type = "rclone"
	must(s.UpdateStorage(a))
	r = check("failed", 2)
	if r.Locations[0].Verification != "" || r.Locations[0].StorageType != a.Type || r.Locations[1].CheckError != "bad checksum" {
		t.Fatal("incorrect copy proofs after changing storage type")
	}
	must(s.RecordCopyCheck(second, ""))
	must(s.DeleteStorage(a.ID))
	check("ok", 1)
	if err := s.RecordStorageTest(a, true, "deleted"); !errors.Is(err, ErrStorageChanged) {
		t.Fatalf("deleted storage accepted a result: %v", err)
	}
	upload := &RunLocation{RunID: run.ID, StorageID: &b.ID, StorageType: b.Type, Status: LocUploading, Path: "new"}
	must(s.AddUploadLocation(upload, b))
	check("partial", 2)
	if !errors.Is(s.DeleteStorage(b.ID), ErrStorageBusy) {
		t.Fatal("deleted storage during upload")
	}
	must(s.DeleteLocation(upload.ID))
	must(s.DeleteStorage(b.ID))
	if check("", 0).VerifiedAt != nil {
		t.Fatal("verified timestamp without any copies")
	}
}
