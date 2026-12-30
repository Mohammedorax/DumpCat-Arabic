package store

import (
	"path/filepath"
	"testing"
)

func TestRunHistoryBrokenLinks(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "history.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, err = s.db.Exec("INSERT INTO runs(id,uuid,method,status,started_at,parent_id) VALUES(1,'one','physical','deleted',1,2),(2,'two','physical','failed',2,1)")
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.GetRun(1)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.RunHistory(run); len(got) != 500 || got[0].ID != 2 || got[499].ID != 1 {
		t.Fatal("cycle limit or order changed")
	}
	if _, err := s.db.Exec("DELETE FROM runs WHERE id=2"); err != nil {
		t.Fatal(err)
	}
	if got := s.RunHistory(run); len(got) != 1 || got[0].ID != 1 {
		t.Fatal("missing parent should end history")
	}
}
