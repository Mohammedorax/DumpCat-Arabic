package api

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"dumpcat/internal/runner"
	"dumpcat/internal/store"
)

func historyFixture(t testing.TB, count, width int) (*Server, int64) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "history.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	files := make([]store.BackupFile, width)
	for i := range files {
		files[i] = store.BackupFile{Name: fmt.Sprintf("table-%d.sql.zst", i), Size: 2048, SHA256: fmt.Sprintf("%064x", i)}
	}
	var parent int64
	for i := 0; i < count; i++ {
		r := store.Run{UUID: fmt.Sprintf("run-%d", i), DirName: fmt.Sprintf("copy-%d", i), StartedAt: time.Unix(1000000+int64(i), 0), Method: "physical", Status: store.StatusSuccess, Type: store.TypeFull, Files: files}
		if i > 0 {
			r.Type = store.TypeIncremental
			r.ParentID = &parent
		}
		if err := db.CreateRun(&r); err != nil {
			t.Fatal(err)
		}
		parent = r.ID
	}
	return &Server{Store: db, Runner: &runner.Runner{}}, parent
}

func TestRunHistoryOrder(t *testing.T) {
	for _, n := range []int{1, 3, 501} {
		s, id := historyFixture(t, n, 2)
		req := httptest.NewRequest("GET", "/api/runs/", nil)
		req.SetPathValue("id", fmt.Sprint(id))
		rec := httptest.NewRecorder()
		if err := s.runGet(rec, req); err != nil {
			t.Fatal(err)
		}
		var response struct {
			Run   store.Run
			Chain []map[string]any
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		if response.Run.ID != id || len(response.Run.Files) != 2 {
			t.Fatal("missing current run fields")
		}
		if n == 1 {
			if response.Chain != nil {
				t.Fatal("full backup acquired chain")
			}
			continue
		}
		if len(response.Chain) != min(n, 500) {
			t.Fatal(len(response.Chain))
		}
		for i, m := range response.Chain {
			k := n - len(response.Chain) + i
			typ := store.TypeIncremental
			if k == 0 {
				typ = store.TypeFull
			}
			if len(m) != 4 || m["id"] != float64(k+1) || m["dir_name"] != fmt.Sprintf("copy-%d", k) || m["type"] != typ || m["status"] != store.StatusSuccess {
				t.Fatalf("wrong chain entry %v", m)
			}
		}
	}
}

func BenchmarkRunHistory(b *testing.B) {
	for _, tc := range [][2]int{{2, 1}, {100, 1000}, {500, 1}} {
		b.Run(fmt.Sprintf("runs=%d/files=%d", tc[0], tc[1]), func(b *testing.B) {
			s, id := historyFixture(b, tc[0], tc[1])
			req := httptest.NewRequest("GET", "/api/runs/", nil)
			req.SetPathValue("id", fmt.Sprint(id))
			for b.Loop() {
				rec := httptest.NewRecorder()
				if err := s.runGet(rec, req); err != nil || rec.Code != 200 || rec.Body.Len() < 200 {
					b.Fatal(err)
				}
			}
		})
	}
}
