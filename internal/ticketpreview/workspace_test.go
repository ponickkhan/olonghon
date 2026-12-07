package ticketpreview

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type testSnapshots struct {
	draft     json.RawMessage
	revision  int64
	snapshots map[string]json.RawMessage
	id        string
	record    json.RawMessage
}

func (s *testSnapshots) ShareReview(_ context.Context, id string, record json.RawMessage) (string, error) {
	s.id = id
	if s.snapshots == nil {
		s.snapshots = make(map[string]json.RawMessage)
	}
	s.snapshots[id] = record
	s.record = record
	return id, nil
}
func (s *testSnapshots) ReadReview(_ context.Context, id string) (json.RawMessage, error) {
	return s.snapshots[id], nil
}

func (s *testSnapshots) ReadReviewDraft(context.Context, string) (json.RawMessage, int64, error) {
	return s.draft, s.revision, nil
}
func (s *testSnapshots) SaveReviewDraft(_ context.Context, _ string, rev int64, record json.RawMessage) (bool, error) {
	if rev != s.revision {
		return false, nil
	}
	s.draft = record
	s.revision++
	return true, nil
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
	rev := fmt.Sprintf("%x-0", sha256.Sum256([]byte(record)))
	if r := do("POST", "/share", url.Values{"revision": {rev}}, op); r.Code != 303 || store.id == "" {
		t.Fatal("operator share failed")
	}
	shared := "/reviews/" + store.id
	if r := do("GET", shared, nil, nil); r.Code != 303 {
		t.Fatal("shared link bypassed sign-in")
	}
	if r := do("GET", shared, nil, reader); r.Code != 200 || !strings.Contains(r.Body.String(), "725") || strings.Contains(r.Body.String(), `id="share"`) {
		t.Fatal("invalid reviewer snapshot")
	}
	form := url.Values{"revision": {rev}, "terms_state": {"yes"}, "terms_ref": {"Signed terms, section 2"}, "period_state": {"unknown"}, "settled_state": {"unknown"}, "requested": {"7.25"}, "limit": {"25.00"}, "charge": {"1"}}
	if r := do("POST", "/evidence", form, reader); r.Code != 403 {
		t.Fatal("reviewer could edit evidence")
	}
	if r := do("POST", "/evidence", form, nil); r.Code != 403 {
		t.Fatal("anonymous user could edit evidence")
	}
	if r := do("POST", "/evidence", form, op); r.Code != 303 {
		t.Fatalf("save evidence: %d", r.Code)
	}
	if r := do("GET", "/", nil, op); !strings.Contains(r.Body.String(), "Signed terms, section 2") || !strings.Contains(r.Body.String(), `"charge":725`) {
		t.Fatal("draft lost the finding or changed the original charge")
	}
	for _, action := range []string{"/share", "/evidence"} {
		if r := do("POST", action, form, op); r.Code != 409 {
			t.Fatalf("stale %s accepted", action)
		}
	}
	form.Set("revision", fmt.Sprintf("%x-1", sha256.Sum256([]byte(record))))
	if r := do("POST", "/share", form, op); r.Code != 303 {
		t.Fatal("could not share updated review")
	}
	if r := do("GET", "/reviews/"+store.id, nil, reader); !strings.Contains(r.Body.String(), "Signed terms, section 2") || strings.Contains(r.Body.String(), `id="editEvidence"`) {
		t.Fatal("invalid updated reviewer view")
	}
	if r := do("GET", shared, nil, reader); strings.Contains(r.Body.String(), "Signed terms, section 2") {
		t.Fatal("old snapshot changed")
	}
	do("POST", "/logout", nil, reader)
	if r := do("GET", shared, nil, reader); r.Code != 303 {
		t.Fatal("session survived logout")
	}
}
