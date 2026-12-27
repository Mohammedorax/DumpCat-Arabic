package api

import (
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"dumpcat/internal/store"
)

func TestRecoveryRequestScope(t *testing.T) {
	for _, valid := range []struct {
		body     string
		location int64
		cascade  bool
	}{
		{"", 0, false},
		{`{}`, 0, false},
		{`{"location_id":42}`, 42, false},
		{`{"cascade":false,"location_id":2}`, 2, false},
		{`{"cascade":true}`, 0, true},
	} {
		req := httptest.NewRequest("POST", "/", strings.NewReader(valid.body))
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
		location, cascade, err := deletionScope(req)
		if err != nil || location != valid.location || cascade != valid.cascade {
			t.Fatalf("scope %q returned %d, %t, %v", valid.body, location, cascade, err)
		}
	}
	f := newMCPFixture(t)
	token := f.token(store.RoleAdmin, store.TokenFull)
	url := fmt.Sprintf("/api/runs/%d/delete", f.run.ID)
	request := func(body string) int {
		req := httptest.NewRequest("POST", url, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, req)
		return w.Code
	}
	for _, body := range []string{`{"storage_id":3}`, `null`, `{"location_id":null}`, `{"location_id":0}`, `{"location_id":1,"location_id":0}`, `{"cascade":null}`, `{"cascade":true,"cascade":false}`, `{"cascade":true,"location_id":1}`, `{"cascade":false} {}`, `{}junk`, `[]`} {
		if status := request(body); status != 400 {
			t.Fatalf("unexpected HTTP %d for %s", status, body)
		}
		if _, err := f.st.GetRun(f.run.ID); err != nil {
			t.Fatal("invalid request removed run", err)
		}
	}
	if status := request(`{"cascade":false}`); status != 200 {
		t.Fatalf("ordinary delete HTTP %d", status)
	}
}

func TestRecoveryProfilePaths(t *testing.T) {
	f := newMCPFixture(t)
	token := f.token(store.RoleAdmin, store.TokenFull)
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	st := f.st.GetSettings()
	st.ToolPaths = map[string]string{"mysql": path}
	if err = f.st.SaveSettings(st); err != nil {
		t.Fatal(err)
	}
	put := func(body string) store.Settings {
		t.Helper()
		req := httptest.NewRequest("PUT", "/api/settings", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		f.h.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("PUT: %d %s", w.Code, w.Body.String())
		}
		return f.st.GetSettings()
	}
	got := put(`{"max_concurrent":3}`)
	if got.MaxConcurrent != 3 || got.ToolPaths["mysql"] != path {
		t.Fatal("partial update lost tool paths or did not save preferences")
	}
	st = got
	st.ToolPaths["old-tool"] = path + ".missing"
	if err = f.st.SaveSettings(st); err != nil {
		t.Fatal(err)
	}
	got = put(fmt.Sprintf(`{"tool_path_changes":{"pg_ctl":%q,"mysql":""}}`, path))
	if _, found := got.ToolPaths["mysql"]; found || got.ToolPaths["pg_ctl"] != path || got.ToolPaths["old-tool"] != path+".missing" {
		t.Fatal("tool path edits were not scoped to the selected fields")
	}
	if len(put(`{"tool_paths":{}}`).ToolPaths) != 0 {
		t.Fatal("explicit clear ignored")
	}
}
