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

type SnapshotStore interface {
	ShareReview(context.Context, string, json.RawMessage) (string, error)
	ReadReview(context.Context, string) (json.RawMessage, error)
}

type session struct {
	role    string
	expires time.Time
}
type workspace struct {
	store     SnapshotStore
	record    json.RawMessage
	passwords map[string][32]byte
	mu        sync.Mutex
	sessions  map[string]session
	ui        *template.Template
	css       template.CSS
}
type view struct {
	Style                                    template.CSS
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
		store: store, record: record, ui: ui, css: template.CSS(css),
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
	out.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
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
	record := w.record
	if shared {
		var err error
		record, err = w.store.ReadReview(r.Context(), strings.TrimPrefix(path, "/reviews/"))
		if errors.Is(err, pgx.ErrNoRows) {
			http.NotFound(out, r)
			return
		}
		if err != nil {
			http.Error(out, "Could not read review", 500)
			return
		}
	}
	operator := role == "operator"
	label := "Reviewer"
	if operator {
		label = "Operator"
	}
	w.render(out, "workspace.html", 200, view{Record: record, Role: label, Operator: operator, Shared: shared, ShowLink: operator && shared && r.URL.Query().Get("shared") == "1"})
}

func (w *workspace) post(out http.ResponseWriter, r *http.Request, cookieName, sid, role string) {
	if r.Header.Get("Origin") != "http://"+r.Host {
		http.Error(out, "Invalid form origin", 403)
		return
	}
	r.Body = http.MaxBytesReader(out, r.Body, 4096)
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
	case "/share":
		if role != "operator" {
			http.Error(out, "Operator sign-in required", 403)
			return
		}
		id, err := w.store.ShareReview(r.Context(), token(18), w.record)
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
