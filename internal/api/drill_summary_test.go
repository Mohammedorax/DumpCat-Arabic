package api

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"dumpcat/internal/store"
)

func TestDrillSummaryParity(t *testing.T) {
	s := drillPageFixture(t, 4, 5)
	id := int64(1)
	newer := store.DrillRun{DrillID: &id, StartedAt: time.Unix(20, 0), Status: "running", Trigger: "manual", Leftover: []string{"pending"}}
	if err := s.Store.CreateDrillRun(&newer); err != nil {
		t.Fatal(err)
	}
	if s.Store.LastDrillSummary(99) != nil {
		t.Fatal("nonexistent drill")
	}
	for _, n := range []int64{1, 2, 3, 4} {
		old := s.Store.LastDrillRun(n)
		got := s.Store.LastDrillSummary(n)
		if old == nil || got == nil || old.ID != got.ID || old.Status != got.Status || !reflect.DeepEqual(old.FinishedAt, got.FinishedAt) {
			t.Fatal(n)
		}
	}
	type page struct {
		Items []map[string]any
		Total int
	}
	read := func(q string) page {
		w := httptest.NewRecorder()
		if err := s.drillRunsList(w, httptest.NewRequest("GET", "/api/drill-runs?"+q, nil)); err != nil {
			t.Fatal(err)
		}
		var v page
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || v.Items == nil {
			t.Fatal(err)
		}
		return v
	}
	for _, q := range []string{"", "limit=2&offset=1", "drill_id=1", "job_id=1", "run_id=55"} {
		full := read(q)
		if !reflect.DeepEqual(full, read(q+"&view=unknown")) {
			t.Fatal("default changed")
		}
		for _, item := range full.Items {
			for _, k := range []string{"checks", "databases", "leftover"} {
				if _, ok := item[k]; !ok {
					t.Fatal("missing full field", k)
				}
				delete(item, k)
			}
		}
		if !reflect.DeepEqual(full, read(q+"&view=summary")) {
			t.Fatal("summary mismatch", q)
		}
	}
}
