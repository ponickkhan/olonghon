package httpapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ponickkhan/olonghon/action"
	"github.com/ponickkhan/olonghon/internal/httpapi"
	"github.com/ponickkhan/olonghon/sandbox"
)

func TestOperatorChecksLostReply(t *testing.T) {
	dir := t.TempDir()
	p, err := sandbox.Open(filepath.Join(dir, "provider.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	e, err := action.Open(filepath.Join(dir, "journal.db"), map[string]action.Contract{sandbox.Name: p}, sandbox.Policy)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	host := "127.0.0.1:8787"
	handler := httpapi.New(e, host)
	request := func(method, path string, want int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(method, "http://"+host+path, nil))
		if w.Code != want {
			t.Fatalf("%s %s: got %d: %s", method, path, w.Code, w.Body.String())
		}
		return w
	}
	p.LoseNextReply()
	req := action.Request{ID: "ticket-402", Action: sandbox.Name, Input: []byte(`{"account":"demo-account","units":25}`)}
	r, err := e.Submit(context.Background(), sandbox.Actor, req)
	if err != nil || r.Status != action.Unknown {
		t.Fatalf("%v %v", r, err)
	}
	for _, path := range []string{"/review", "/review/ticket-402"} {
		body := request("GET", path, 200).Body.String()
		if !strings.Contains(body, "ticket-402") || !strings.Contains(body, "Awaiting verification") {
			t.Fatal(path, body)
		}
	}
	if r, err = e.Get(sandbox.Actor, req.ID); err != nil || r.Status != action.Unknown {
		t.Fatalf("view changed receipt: %v %v", r, err)
	}
	rq := httptest.NewRequest("POST", "http://"+host+"/review/ticket-402/reconcile", nil)
	rq.Header.Set("Origin", "http://other.example")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, rq)
	if w.Code != http.StatusForbidden {
		t.Fatal(w.Code)
	}
	location := request("POST", "/review/ticket-402/reconcile", 303).Header().Get("Location")
	body := request("GET", location, 200).Body.String()
	if !strings.Contains(body, "Verified") || !strings.Contains(body, "Provider reference") {
		t.Fatal(body)
	}
	if strings.Contains(request("GET", "/review", 200).Body.String(), req.ID) {
		t.Fatal("verified item in queue")
	}
	request("POST", "/review/ticket-402/reconcile", 303)
	if n, err := p.Count(); err != nil || n != 1 {
		t.Fatalf("provider effects: %d, %v", n, err)
	}
	request("GET", "/review/missing", 404)
	request("GET", "/review?after=bad", 400)
}
