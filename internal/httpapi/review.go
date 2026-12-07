package httpapi

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"

	"github.com/ponickkhan/olonghon/action"
	"github.com/ponickkhan/olonghon/sandbox"
)

//go:embed review.html
var reviewHTML string

var reviewTemplate = template.Must(template.New("review").Funcs(template.FuncMap{
	"pretty": func(raw json.RawMessage) string {
		var b bytes.Buffer
		if json.Indent(&b, raw, "", "  ") != nil {
			return string(raw)
		}
		return b.String()
	},
	"label": func(status string) string {
		switch status {
		case action.Unknown:
			return "Awaiting verification"
		case action.NeedsReview:
			return "Evidence mismatch"
		case action.Verified:
			return "Verified"
		case action.Denied:
			return "Denied"
		default:
			return status
		}
	},
}).Parse(reviewHTML))

type reviewView struct {
	Page    action.ReviewPage
	Receipt *action.Receipt
	Checked bool
}

func showReview(w http.ResponseWriter, view reviewView, err error) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	if err != nil {
		switch {
		case errors.Is(err, action.ErrMissing):
			http.Error(w, "Receipt not found", http.StatusNotFound)
		case errors.Is(err, action.ErrInvalid):
			http.Error(w, "Invalid review request", http.StatusBadRequest)
		default:
			http.Error(w, "Could not load the journal", http.StatusInternalServerError)
		}
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	reviewTemplate.Execute(w, view)
}

func registerReview(mux *http.ServeMux, e *action.Engine) {
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/review", http.StatusFound)
	})
	mux.HandleFunc("GET /review", func(w http.ResponseWriter, r *http.Request) {
		page, err := e.Review(r.Context(), sandbox.Actor, r.URL.Query().Get("after"))
		showReview(w, reviewView{Page: page}, err)
	})
	mux.HandleFunc("GET /review/{id}", func(w http.ResponseWriter, r *http.Request) {
		receipt, err := e.GetContext(r.Context(), sandbox.Actor, r.PathValue("id"))
		showReview(w, reviewView{Receipt: &receipt, Checked: r.URL.Query().Get("checked") == "1"}, err)
	})
	mux.HandleFunc("POST /review/{id}/reconcile", func(w http.ResponseWriter, r *http.Request) {
		receipt, err := e.Reconcile(r.Context(), sandbox.Actor, r.PathValue("id"))
		if err != nil {
			showReview(w, reviewView{}, err)
			return
		}
		http.Redirect(w, r, "/review/"+receipt.ID+"?checked=1", http.StatusSeeOther)
	})
}
