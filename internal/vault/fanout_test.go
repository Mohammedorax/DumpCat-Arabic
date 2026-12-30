package vault

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"

	"dumpcat/internal/store"
)

func TestVaultFanout(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "state.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := &Archive{ID: "latest", Name: "backup", Size: 8192}
	for _, mode := range []string{"both", "send", "receive"} {
		for _, devices := range [][]string{nil, {"one"}, {"missing"}, {"one", "two", "one", "missing", "three", "four", "five", "missing", "two"}} {
			makeManager := func() *Manager {
				m := &Manager{st: db}
				m.Mode = mode
				m.Devices = []*Device{{ID: "one"}, {ID: "two"}, {ID: "three"}, {ID: "four"}, {ID: "five"}}
				m.Transfers = []*Transfer{
					{Archive: a.ID, Device: "one", Status: "received"},
					{Archive: a.ID, Device: "two", Status: "paused"},
					{Archive: a.ID, Device: "three", Status: "failed", RetryAt: 42},
					{Archive: a.ID, Device: "four", Status: "canceled"},
					{Archive: "older", Device: "five", Status: "queued"},
				}
				return m
			}
			want, got := makeManager(), makeManager()
			var last error
			for _, d := range devices {
				if e := want.queue(a, d); e != nil {
					last = e
				}
			}
			if e := got.queueAll(a, devices); fmt.Sprint(e) != fmt.Sprint(last) {
				t.Fatalf("%s %v: error %v want %v", mode, devices, e, last)
			}
			if err := got.save(); err != nil {
				t.Fatal(err)
			}
			raw, ok := db.GetKV("vault250")
			var saved persistent
			if !ok || json.Unmarshal([]byte(raw), &saved) != nil || !reflect.DeepEqual(saved.Transfers, got.Transfers) {
				t.Fatal("saved queue mismatch")
			}
			n := len(got.Transfers)
			got.queueAll(a, devices)
			if len(got.Transfers) != n {
				t.Fatal("repeated queue created duplicates")
			}
			for _, m := range []*Manager{want, got} {
				seen := map[string]bool{}
				for _, tr := range m.Transfers {
					if tr.Archive == a.ID && tr.Status == "queued" {
						if tr.ID == "" || seen[tr.ID] || tr.Time == 0 {
							t.Fatal("invalid queued transfer")
						}
						seen[tr.ID] = true
						tr.ID, tr.Time = "", 0
					}
				}
			}
			if !reflect.DeepEqual(got.Transfers, want.Transfers) {
				t.Fatalf("%s %v order or fields changed", mode, devices)
			}
		}
	}
}
