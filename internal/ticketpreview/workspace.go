package ticketpreview

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

//go:embed account.html workspace.html workspace.css
var assets embed.FS

//go:embed Olonghon-River-Teal-Mark.svg
var markSVG []byte

// This URL contains only the bundled brand artwork.
var markURL = template.URL("data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(markSVG))

type SnapshotStore interface {
	ReadReviewDraft(context.Context, string) (json.RawMessage, int64, error)
	SaveReviewDraft(context.Context, string, int64, json.RawMessage) (bool, error)
	ShareReview(context.Context, string, json.RawMessage) (string, error)
	ReadReview(context.Context, string) (json.RawMessage, error)
}

type session struct {
	role    string
	expires time.Time
}
type workspace struct {
	store     SnapshotStore
	caseKey   string
	record    json.RawMessage
	passwords map[string][32]byte
	mu        sync.Mutex
	sessions  map[string]session
	ui        *template.Template
	css       template.CSS
}
type view struct {
	Mark                                     template.URL
	Style                                    template.CSS
	Saved                                    bool
	Revision                                 string
	Role, Title, Next, Error                 string
	Record                                   json.RawMessage
	Operator, Shared, ShowLink, ReviewerHome bool
}

var sharedPath = regexp.MustCompile(`^/reviews/[a-zA-Z0-9_-]{24}$`)

func NewWorkspace(store SnapshotStore, caseFile, operator, reviewer string) (http.Handler, error) {
	if len(operator) < 16 || len(reviewer) < 16 || operator == reviewer {
		return nil, errors.New("configure distinct operator and reviewer passwords of at least 16 characters")
	}
	record, err := os.ReadFile(caseFile)
	if err != nil {
		return nil, err
	}
	var info struct {
		Version, Charge int
		Label           string
	}
	if len(record) > 512000 || json.Unmarshal(record, &info) != nil || info.Version != 1 || info.Charge <= 0 || info.Label == "" {
		return nil, errors.New("expected a version 1 billing review file")
	}
	css, err := assets.ReadFile("workspace.css")
	if err != nil {
		return nil, err
	}
	ui, err := template.ParseFS(assets, "account.html", "workspace.html")
	if err != nil {
		return nil, err
	}
	// The offline worksheet and the signed-in workspace evaluate the same decision rules.
	_, tail, ok := strings.Cut(string(page), `<script id="review-rules">`)
	rules, _, end := strings.Cut(tail, "</script>")
	if !ok || !end {
		return nil, errors.New("missing ticket preview rules")
	}
	if _, err = ui.New("rules").Parse(rules); err != nil {
		return nil, err
	}
	w := &workspace{
		caseKey: fmt.Sprintf("%x", sha256.Sum256(record)), store: store, record: record, ui: ui, css: template.CSS(css),
		sessions: make(map[string]session),
		passwords: map[string][32]byte{
			"operator": sha256.Sum256([]byte(operator)),
			"reviewer": sha256.Sum256([]byte(reviewer)),
		},
	}
	return http.HandlerFunc(w.serve), nil
}

func token(size int) string {
	b := make([]byte, size)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (w *workspace) render(out http.ResponseWriter, name string, status int, v view) {
	v.Style = w.css
	v.Mark = markURL
	var buf bytes.Buffer
	if err := w.ui.ExecuteTemplate(&buf, name, v); err != nil {
		http.Error(out, "Could not display review", 500)
		return
	}
	out.Header().Set("Content-Type", "text/html; charset=utf-8")
	out.WriteHeader(status)
	out.Write(buf.Bytes())
}
func (w *workspace) serve(out http.ResponseWriter, r *http.Request) {
	out.Header().Set("Cache-Control", "private, no-store")
	out.Header().Set("Referrer-Policy", "same-origin")
	out.Header().Set("X-Content-Type-Options", "nosniff")
	out.Header().Set("Content-Security-Policy", "default-src 'none'; img-src data:; script-src 'unsafe-inline'; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
	host := (&url.URL{Host: r.Host}).Hostname()
	if host != "localhost" && !net.ParseIP(host).IsLoopback() {
		http.Error(out, "Local workspace only", 403)
		return
	}
	cookieName := "olonghon_review_" + (&url.URL{Host: r.Host}).Port()
	var sid, role string
	if c, err := r.Cookie(cookieName); err == nil {
		sid = c.Value
		w.mu.Lock()
		if s, ok := w.sessions[sid]; ok && time.Now().Before(s.expires) {
			role = s.role
		}
		w.mu.Unlock()
	}
	if r.Method == http.MethodPost {
		w.post(out, r, cookieName, sid, role)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(out, "Method not allowed", 405)
		return
	}
	path := r.URL.Path
	if path == "/login" {
		w.render(out, "account.html", 200, view{Title: "Sign in", Next: destination(r.URL.Query().Get("next"))})
		return
	}
	shared := sharedPath.MatchString(path)
	if path != "/" && !shared {
		http.NotFound(out, r)
		return
	}
	if role == "" {
		http.Redirect(out, r, "/login?next="+url.QueryEscape(path), 303)
		return
	}
	if role == "reviewer" && !shared {
		w.render(out, "account.html", 200, view{Title: "Reviewer workspace", ReviewerHome: true})
		return
	}
	var record json.RawMessage
	var revision int64
	var err error
	if shared {
		record, err = w.store.ReadReview(r.Context(), strings.TrimPrefix(path, "/reviews/"))
		if errors.Is(err, pgx.ErrNoRows) {
			http.NotFound(out, r)
			return
		}
	} else {
		record, revision, err = w.draft(r.Context())
	}
	if err != nil {
		http.Error(out, "Could not read review", 500)
		return
	}
	operator := role == "operator"
	label := "Reviewer"
	if operator {
		label = "Operator"
	}
	w.render(out, "workspace.html", 200, view{Saved: !shared && r.URL.Query().Get("saved") == "1", Revision: w.revisionToken(revision), Record: record, Role: label, Operator: operator, Shared: shared, ShowLink: operator && shared && r.URL.Query().Get("shared") == "1"})
}

func (w *workspace) post(out http.ResponseWriter, r *http.Request, cookieName, sid, role string) {
	if r.Header.Get("Origin") != "http://"+r.Host {
		http.Error(out, "Invalid form origin", 403)
		return
	}
	r.Body = http.MaxBytesReader(out, r.Body, 32768)
	if err := r.ParseForm(); err != nil {
		http.Error(out, "Invalid form", 400)
		return
	}
	switch r.URL.Path {
	case "/login":
		name := r.PostForm.Get("username")
		target := destination(r.PostForm.Get("next"))
		want, exists := w.passwords[name]
		got := sha256.Sum256([]byte(r.PostForm.Get("password")))
		if subtle.ConstantTimeCompare(want[:], got[:]) != 1 || !exists {
			w.render(out, "account.html", 401, view{Title: "Sign in", Next: target, Error: "Check your username and password."})
			return
		}
		id := token(32)
		now := time.Now()
		w.mu.Lock()
		delete(w.sessions, sid)
		for k, s := range w.sessions {
			if !now.Before(s.expires) {
				delete(w.sessions, k)
			}
		}
		w.sessions[id] = session{name, now.Add(8 * time.Hour)}
		w.mu.Unlock()
		http.SetCookie(out, &http.Cookie{Name: cookieName, Value: id, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: 28800})
		http.Redirect(out, r, target, 303)
	case "/logout":
		w.mu.Lock()
		delete(w.sessions, sid)
		w.mu.Unlock()
		http.SetCookie(out, &http.Cookie{Name: cookieName, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
		http.Redirect(out, r, "/login", 303)
	case "/share", "/evidence":
		if role != "operator" {
			http.Error(out, "Operator sign-in required", 403)
			return
		}
		record, revision, err := w.draft(r.Context())
		if err != nil {
			http.Error(out, "Could not load the current review", 500)
			return
		}
		if r.PostForm.Get("revision") != w.revisionToken(revision) {
			staleReview(out)
			return
		}
		if r.URL.Path == "/evidence" {
			updated, err := applyEvidence(record, r.PostForm)
			if err != nil {
				http.Error(out, err.Error(), 400)
				return
			}
			saved, err := w.store.SaveReviewDraft(r.Context(), w.caseKey, revision, updated)
			if err != nil {
				http.Error(out, "Could not save evidence. Go back and try again.", 500)
				return
			}
			if !saved {
				staleReview(out)
				return
			}
			http.Redirect(out, r, "/?saved=1", http.StatusSeeOther)
			return
		}
		id, err := w.store.ShareReview(r.Context(), token(18), record)
		if err != nil {
			http.Error(out, "Could not save review", 500)
			return
		}
		http.Redirect(out, r, "/reviews/"+id+"?shared=1", 303)
	default:
		http.NotFound(out, r)
	}
}

func destination(path string) string {
	if sharedPath.MatchString(path) {
		return path
	}
	return "/"
}

func (w *workspace) draft(ctx context.Context) (json.RawMessage, int64, error) {
	record, revision, err := w.store.ReadReviewDraft(ctx, w.caseKey)
	if err == nil && revision == 0 {
		record = w.record
	}
	return record, revision, err
}

func (w *workspace) revisionToken(revision int64) string {
	return fmt.Sprintf("%s-%d", w.caseKey, revision)
}

func staleReview(out http.ResponseWriter) {
	out.Header().Set("Content-Type", "text/html; charset=utf-8")
	out.WriteHeader(http.StatusConflict)
	out.Write([]byte(`<!doctype html><title>Review updated</title><main><h1>This review changed</h1><p>Another edit was saved. Open the latest review before saving or sharing.</p><a href="/">Open latest review</a></main>`))
}
