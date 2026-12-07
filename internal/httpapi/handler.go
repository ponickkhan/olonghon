package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/ponickkhan/olonghon/action"
	"github.com/ponickkhan/olonghon/sandbox"
)

func reply(w http.ResponseWriter, result any, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err == nil {
		json.NewEncoder(w).Encode(result)
		return
	}
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, action.ErrInvalid):
		status = http.StatusBadRequest
	case errors.Is(err, action.ErrMissing):
		status = http.StatusNotFound
	case errors.Is(err, action.ErrConflict):
		status = http.StatusConflict
	}
	message := err.Error()
	if status == http.StatusInternalServerError {
		message = "runtime error"
	}
	body := map[string]string{"error": message}
	if status == http.StatusConflict {
		body["code"] = "operation_conflict"
	}
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

func New(e *action.Engine, host string) http.Handler {
	mux := http.NewServeMux()
	registerReview(mux, e)
	mux.HandleFunc("POST /v1/operations", func(w http.ResponseWriter, r *http.Request) {
		media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || media != "application/json" {
			http.Error(w, "JSON required", 415)
			return
		}
		var req action.Request
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64*1024))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&req) != nil || decoder.Decode(&struct{}{}) != io.EOF {
			reply(w, action.Receipt{}, action.ErrInvalid)
			return
		}
		result, err := e.Submit(r.Context(), sandbox.Actor, req)
		reply(w, result, err)
	})
	mux.HandleFunc("GET /v1/operations/{id}", func(w http.ResponseWriter, r *http.Request) {
		result, err := e.GetContext(r.Context(), sandbox.Actor, r.PathValue("id"))
		reply(w, result, err)
	})
	mux.HandleFunc("GET /v1/operations/{id}/conflict", func(w http.ResponseWriter, r *http.Request) {
		result, err := e.GetConflict(r.Context(), sandbox.Actor, r.PathValue("id"))
		reply(w, result, err)
	})
	mux.HandleFunc("POST /v1/operations/{id}/reconcile", func(w http.ResponseWriter, r *http.Request) {
		result, err := e.Reconcile(r.Context(), sandbox.Actor, r.PathValue("id"))
		reply(w, result, err)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+host) {
			http.Error(w, "local client required", 403)
			return
		}
		mux.ServeHTTP(w, r)
	})
}
