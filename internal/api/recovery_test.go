package api

import (
	"net/http/httptest"
	"strings"
	"testing"

	"dumpcat/internal/store"
)

func TestRecoveryMaintenance(t *testing.T) {
	f := newMCPFixture(t)
	post := func(token, body string, status int) {
		t.Helper()
		req := httptest.NewRequest("POST", "/api/settings/maintenance", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("maintenance %s: got %d, want %d: %s", body, w.Code, status, w.Body.String())
		}
	}
	operator := f.token(store.RoleOperator, store.TokenFull)
	admin := f.token(store.RoleAdmin, store.TokenFull)
	post(operator, `{"minutes":15}`, 403)
	if f.st.MaintenanceActive() {
		t.Fatal("operator changed maintenance")
	}
	post(admin, `{"minutes":1440}`, 200)
	until := f.st.MaintenanceUntil()
	if !f.st.MaintenanceActive() {
		t.Fatal("maintenance not active")
	}
	for _, body := range []string{`{}`, `{"minutes":null}`, `{"minutes":1441}`, `{"minutes":-1}`, `{"minutes":"bad"}`} {
		post(admin, body, 400)
		if f.st.MaintenanceUntil() != until {
			t.Fatal("invalid duration changed existing window")
		}
	}
	post(admin, `{"minutes":0}`, 200)
	if f.st.MaintenanceActive() {
		t.Fatal("maintenance not cleared")
	}
}

func TestDeletionPreview(t *testing.T) {
	id := int64(11)
	run := store.Run{ID: 1, Locations: []store.RunLocation{
		{ID: 1, Status: store.LocOK, StorageID: &id, SizeBytes: 81},
		{ID: 2, Status: store.LocFailed, StorageID: &id, SizeBytes: 78},
	}}
	dep := store.Run{ID: 2, Locations: []store.RunLocation{{ID: 3, Status: store.LocOK, StorageID: &id, SizeBytes: 48}}}
	items := deletionPreview(&run, []store.Run{dep})
	if len(items) != 2 || items[0]["size"] != int64(81) || items[1]["run_id"] != dep.ID || items[1]["size"] != int64(48) {
		t.Fatalf("preview %#v", items)
	}
}
