package store

import (
	"database/sql"
	"testing"
	"time"
)

func TestVolumeGrowthLookup(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	s := Store{db: db}
	now := time.Now().Unix()
	if _, err := db.Exec("CREATE TABLE run_locations(storage_id INTEGER, status TEXT, created_at INTEGER, size_bytes INTEGER); INSERT INTO run_locations VALUES(1,'ok',?1,5),(1,'ok',?1,11),(1,'pending',?1,8),(1,'failed',?1,7),(1,'ok',1,300),(2,'ok',?1,99),(NULL,'ok',?1,33),(3,'ok',?1,0)", now); err != nil {
		t.Fatal(err)
	}
	items := make([]Storage, 100)
	for i := range items {
		items[i] = Storage{Type: "local", Config: map[string]string{"path": "data"}}
	}
	items[0].Type = "remote"
	items[1].Config["path"] = ""
	items[2].Config["path"] = "\\server"
	for _, n := range []int{1, 4, 7, 100} {
		growth := s.VolumeGrowthLookup(items[:n])
		for id := int64(1); id <= 4; id++ {
			if got, want := growth(id), s.VolumeGrowth(id); got != want {
				t.Fatalf("storage %d: got %d want %d", id, got, want)
			}
		}
	}
	if got := s.recentVolumeTotals(now)[1]; got != 16 {
		t.Fatalf("inclusive boundary: %d", got)
	}
	if got := len(s.recentVolumeTotals(now + 1)); got != 0 {
		t.Fatalf("exclusive boundary: %d", got)
	}
	if _, err := db.Exec("INSERT INTO run_locations VALUES(1,'ok',?1,1)", now); err != nil {
		t.Fatal(err)
	}
	if got := s.VolumeGrowthLookup(items)(1); got != 17 {
		t.Fatalf("stale snapshot: %d", got)
	}
	if _, err := db.Exec("INSERT INTO run_locations VALUES(4,'ok',?1,9223372036854775807),(4,'ok',?1,1)", now); err != nil {
		t.Fatal(err)
	}
	if s.recentVolumeTotals(now) != nil {
		t.Fatal("partial results after overflow")
	}
	if got := s.VolumeGrowthLookup(items)(2); got != 99 {
		t.Fatalf("fallback: %d", got)
	}
}
