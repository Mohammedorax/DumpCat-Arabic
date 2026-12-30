package api

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"dumpcat/internal/store"
)

func catalogPageFixture(t testing.TB, n, width int) *Server {
	t.Helper()
	db, e := store.Open(filepath.Join(t.TempDir(), "catalog.db"), nil)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	files := make([]store.BackupFile, width)
	for i := range files {
		files[i] = store.BackupFile{Name: fmt.Sprintf("table-%d.sql.zst", i), Size: 512, SHA256: fmt.Sprintf("%064x", i)}
	}
	for i := 0; i < n; i++ {
		r := store.Run{
			UUID: fmt.Sprint(i), JobName: fmt.Sprintf("job-%d", i),
			ServerName: "source", StartedAt: time.Unix(1000, 0),
			Method: "mydumper", Type: "full", Status: "success", Files: files,
			Databases: []store.DBEntry{{Name: "db"}}, Meta: map[string]any{"x": "sample"},
			Encrypted: true, SizeBytes: 1500, RawBytes: 1800,
		}
		if i == 1 {
			r.Status = "deleted"
		}
		if e := db.CreateRun(&r); e != nil {
			t.Fatal(e)
		}
		if e := db.AddLocation(&store.RunLocation{RunID: r.ID, StorageName: "local", Status: store.LocOK}); e != nil {
			t.Fatal(e)
		}
	}
	return &Server{Store: db}
}

func catalogRead(t testing.TB, s *Server, q string) []byte {
	t.Helper()
	w := httptest.NewRecorder()
	if err := s.runsList(w, httptest.NewRequest("GET", "/api/runs?"+q, nil)); err != nil || w.Code != 200 {
		t.Fatal(err, w.Code)
	}
	return w.Body.Bytes()
}

func BenchmarkCatalogPage(b *testing.B) {
	for _, tc := range []struct{ limit, width int }{{50, 1}, {50, 2000}, {30, 2000}} {
		b.Run(fmt.Sprintf("limit=%d/files=%d", tc.limit, tc.width), func(b *testing.B) {
			s := catalogPageFixture(b, 52, tc.width)
			q := fmt.Sprintf("view=summary&limit=%d", tc.limit)
			if tc.limit == 30 {
				q += "&live=1"
			}
			var data []byte
			for b.Loop() {
				data = catalogRead(b, s, q)
			}
			if !json.Valid(data) {
				b.Fatal("invalid response")
			}
			b.ReportMetric(float64(len(data)), "response-B")
		})
	}
}

func TestCatalogSummary(t *testing.T) {
	s := catalogPageFixture(t, 5, 3)
	type page struct {
		Items []map[string]any
		Total int
	}
	read := func(q string) page {
		var p page
		if err := json.Unmarshal(catalogRead(t, s, q), &p); err != nil || p.Items == nil {
			t.Fatal(q, err)
		}
		return p
	}
	keys := []string{"id", "job_name", "server_name", "method", "type", "status", "trigger", "triggered_by", "started_at", "finished_at", "size_bytes", "raw_bytes", "error", "encrypted", "verify_status", "verify_msg", "drill_status", "drill_msg", "locations"}
	for _, q := range []string{"", "limit=2&offset=1", "live=1", "q=job-2", "status=deleted", "method=mydumper", "job_id=42", "q=missing"} {
		full := read(q)
		if !reflect.DeepEqual(full, read(q+"&view=unknown")) {
			t.Fatal("unexpected default change")
		}
		brief := read(q + "&view=summary")
		if brief.Total != full.Total || len(brief.Items) != len(full.Items) {
			t.Fatal(q)
		}
		for i, record := range full.Items {
			if record["meta"] == nil || record["files"] == nil || record["databases"] == nil {
				t.Fatal("lost manifest")
			}
			want := map[string]any{}
			for _, k := range keys {
				want[k] = record[k]
			}
			if !reflect.DeepEqual(want, brief.Items[i]) {
				t.Fatalf("fields differ on %q: %v", q, brief.Items[i])
			}
		}
	}
}
