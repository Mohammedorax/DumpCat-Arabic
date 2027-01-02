package store

import (
	"errors"
	"path/filepath"
	"reflect"
	"testing"
)

func TestRunNoticeParity(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "catalog.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.RunNotice(22); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	r := Run{UUID: "test", Method: MethodMSSQL, Type: TypeFull, Status: StatusSuccess, Databases: []DBEntry{{Name: "db"}}, Files: []BackupFile{{Name: "db.bak"}}}
	if err := s.CreateRun(&r); err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		full, err := s.GetRun(r.ID)
		if err != nil {
			t.Fatal(err)
		}
		notice, err := s.RunNotice(r.ID)
		if err != nil {
			t.Fatal(err)
		}
		if notice.ID != full.ID || notice.VerifyStatus != full.VerifyStatus || notice.VerifyMsg != full.VerifyMsg || !reflect.DeepEqual(notice.Locations, full.Locations) {
			t.Fatalf("unexpected notice %+v", notice)
		}
		if notice.Files != nil || notice.Databases != nil {
			t.Fatal("loaded manifest")
		}
	}
	check()
	for _, status := range []string{"ok", "failed", "deleted"} {
		if err := s.AddLocation(&RunLocation{RunID: r.ID, StorageName: "بيانات " + status, Status: status, Path: status}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec("UPDATE runs SET verify_status=?, verify_msg=? WHERE id=?", status, "فحص "+status, r.ID); err != nil {
			t.Fatal(err)
		}
		check()
	}
}
