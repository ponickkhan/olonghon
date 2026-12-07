package ticketpreview

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type testSnapshots struct {
	id     string
	record json.RawMessage
}

func (s *testSnapshots) ShareReview(_ context.Context, id string, record json.RawMessage) (string, error) {
	s.id = id
	s.record = record
	return id, nil
}
func (s *testSnapshots) ReadReview(_ context.Context, id string) (json.RawMessage, error) {
	return s.record, nil
}

func TestLocalWorkspaceHandoff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "case.json")
	const record = `{"version":1,"charge":725,"label":"Example <case>"}`
	if err := os.WriteFile(path, []byte(record), 0600); err != nil {
		t.Fatal(err)
	}
	store := new(testSnapshots)
	handler, err := NewWorkspace(store, path, "test_operator_password", "test_reviewer_password")
	if err != nil {
		t.Fatal(err)
	}
	const origin = "http://127.0.0.1:8788"
	do := func(method, path string, form url.Values, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, origin+path, strings.NewReader(form.Encode()))
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, req)
		return out
	}
	login := func(role string) *http.Cookie {
		t.Helper()
		result := do("POST", "/login", url.Values{"username": {role}, "password": {"test_" + role + "_password"}}, nil)
		if result.Code != 303 || len(result.Result().Cookies()) != 1 {
			t.Fatalf("login %s: %d", role, result.Code)
		}
		return result.Result().Cookies()[0]
	}
	if r := do("GET", "/", nil, nil); r.Code != 303 || strings.Contains(r.Body.String(), "725") {
		t.Fatal("anonymous case access")
	}
	op, reader := login("operator"), login("reviewer")
	if r := do("GET", "/", nil, op); r.Code != 200 || !strings.Contains(r.Body.String(), `"charge":725`) || strings.Contains(r.Body.String(), "<case>") {
		t.Fatalf("invalid embedded case, status %d", r.Code)
	}
	if r := do("GET", "/", nil, reader); r.Code != 200 || strings.Contains(r.Body.String(), "725") {
		t.Fatal("reviewer root exposed case")
	}
	if r := do("POST", "/share", nil, reader); r.Code != 403 {
		t.Fatal("reviewer share permitted")
	}
	if r := do("POST", "/share", nil, op); r.Code != 303 || store.id == "" {
		t.Fatal("operator share failed")
	}
	shared := "/reviews/" + store.id
	if r := do("GET", shared, nil, nil); r.Code != 303 {
		t.Fatal("shared link bypassed sign-in")
	}
	if r := do("GET", shared, nil, reader); r.Code != 200 || !strings.Contains(r.Body.String(), "725") || strings.Contains(r.Body.String(), `id="share"`) {
		t.Fatal("invalid reviewer snapshot")
	}
	do("POST", "/logout", nil, reader)
	if r := do("GET", shared, nil, reader); r.Code != 303 {
		t.Fatal("session survived logout")
	}
}
