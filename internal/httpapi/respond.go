// Package httpapi implements the dashboard, CI, webhook, and public HTTP API.
package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/stranos/stranos/internal/apperr"
)

// respondJSON writes a JSON response.
func respondJSON(w http.ResponseWriter, r *http.Request, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v == nil {
		return
	}
	if err := json.NewEncoder(w).Encode(v); err != nil {
		_ = err
	}
}

// respondError maps an error to the documented envelope.
func respondError(w http.ResponseWriter, r *http.Request, err error) {
	e := apperr.From(err)
	if e == nil {
		e = apperr.ErrInternal
	}
	if e.Status >= 500 {
		if lg := loggerFrom(r.Context()); lg != nil {
			lg.Error("api error", "code", e.Code, "err", e.Err)
		}
	}
	type body struct {
		Code      string         `json:"code"`
		Message   string         `json:"message"`
		Details   map[string]any `json:"details,omitempty"`
		RequestID string         `json:"request_id"`
	}
	respondJSON(w, r, e.Status, map[string]any{"error": body{
		Code: e.Code, Message: e.Message, Details: e.Details, RequestID: requestIDFrom(r.Context()),
	}})
}

func respondNoContent(w http.ResponseWriter) {
	w.WriteHeader(http.StatusNoContent)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, v any, max int64) error {
	if max <= 0 {
		max = 1 << 20
	}
	r.Body = http.MaxBytesReader(w, r.Body, max)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return apperr.ErrBadRequest.Wrap(err)
	}
	return nil
}

func pathID(r *http.Request, name string) string {
	return r.PathValue(name)
}

// pagination parses limit and cursor.
func pagination(r *http.Request) (limit int, cursor string) {
	limit = 20
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	if limit > 100 {
		limit = 100
	}
	return limit, r.URL.Query().Get("cursor")
}

// Time formatting helpers.
func ts(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

func tsPtr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return ts(*t)
}

func strPtr(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

func isFinal(status string) bool {
	return status == "ready" || status == "failed" || status == "canceled"
}
