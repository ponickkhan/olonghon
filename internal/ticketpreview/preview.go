// Package ticketpreview serves a local-first billing evidence worksheet.
package ticketpreview

import (
	_ "embed"
	"net/http"
)

//go:embed preview.html
var page []byte

func Serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'none'; form-action 'none'; base-uri 'none'; frame-ancestors 'none'")
	_, _ = w.Write(page)
}
