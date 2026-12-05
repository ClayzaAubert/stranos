package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stranos/stranos/internal/apperr"
)

func TestRespondErrorEnvelope(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
	req = req.WithContext(context.WithValue(req.Context(), ctxRequestID, "req_test_123"))

	cases := []struct {
		name       string
		err        error
		status     int
		code       string
		message    string
		details    map[string]any
		requestID  string
		wantNoBody bool
	}{
		{
			name:    "typed validation error keeps details",
			err:     apperr.ErrValidation.WithDetails(map[string]any{"field": "confirm"}),
			status:  http.StatusUnprocessableEntity,
			code:    "validation_failed",
			message: "Validation failed.",
			details: map[string]any{"field": "confirm"},
		},
		{
			name:    "not found",
			err:     apperr.ErrNotFound,
			status:  http.StatusNotFound,
			code:    "not_found",
			message: "Not found.",
		},
		{
			name:    "untyped error becomes internal without leaking cause",
			err:     errors.New("database password=hunter2"),
			status:  http.StatusInternalServerError,
			code:    "internal",
			message: "Internal error.",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			respondError(rec, req, tc.err)

			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d", rec.Code, tc.status)
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
				t.Fatalf("content type = %q", ct)
			}
			var body struct {
				Error struct {
					Code      string         `json:"code"`
					Message   string         `json:"message"`
					Details   map[string]any `json:"details"`
					RequestID string         `json:"request_id"`
				} `json:"error"`
			}
			if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
				t.Fatalf("decode body: %v", err)
			}
			if body.Error.Code != tc.code || body.Error.Message != tc.message {
				t.Fatalf("error = %+v", body.Error)
			}
			if body.Error.RequestID != "req_test_123" || body.Error.RequestID != requestIDFrom(req.Context()) {
				t.Fatalf("request id = %q", body.Error.RequestID)
			}
			if len(tc.details) != 0 {
				if len(body.Error.Details) != len(tc.details) || body.Error.Details["field"] != tc.details["field"] {
					t.Fatalf("details = %+v", body.Error.Details)
				}
			}
			if strings.Contains(rec.Body.String(), "hunter2") {
				t.Fatal("internal cause leaked to the client")
			}
		})
	}
}

func TestRespondErrorWithoutRequestID(t *testing.T) {
	rec := httptest.NewRecorder()
	respondError(rec, httptest.NewRequest(http.MethodGet, "/", nil), apperr.ErrBadRequest)
	var body map[string]map[string]any
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got := body["error"]["request_id"]; got != "" {
		t.Fatalf("request_id = %v, want empty", got)
	}
}

func TestRespondNoContent(t *testing.T) {
	rec := httptest.NewRecorder()
	respondNoContent(rec)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d", rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("body = %q", rec.Body.String())
	}
}

func TestDecodeJSON(t *testing.T) {
	type payload struct {
		Name string `json:"name"`
	}

	t.Run("valid", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"web"}`))
		var out payload
		if err := decodeJSON(rec, req, &out, 128); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if out.Name != "web" {
			t.Fatalf("name = %q", out.Name)
		}
	})

	t.Run("unknown field rejected", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"web","token":"secret"}`))
		var out payload
		err := decodeJSON(rec, req, &out, 128)
		if err == nil {
			t.Fatal("expected error")
		}
		if got := apperr.From(err).Code; got != "bad_request" {
			t.Fatalf("code = %q", got)
		}
	})

	t.Run("malformed json rejected", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":`))
		var out payload
		if err := decodeJSON(rec, req, &out, 128); err == nil {
			t.Fatal("expected error")
		}
	})

	t.Run("oversized body rejected", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"`+strings.Repeat("a", 256)+`"}`))
		var out payload
		err := decodeJSON(rec, req, &out, 64)
		if err == nil {
			t.Fatal("expected error")
		}
		if got := apperr.From(err).Code; got != "bad_request" {
			t.Fatalf("code = %q", got)
		}
	})
}

func TestPagination(t *testing.T) {
	cases := []struct {
		query      string
		wantLimit  int
		wantCursor string
	}{
		{"", 20, ""},
		{"?limit=5", 5, ""},
		{"?limit=500", 100, ""},
		{"?limit=-1", 20, ""},
		{"?limit=abc", 20, ""},
		{"?cursor=01ABC", 20, "01ABC"},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/projects"+tc.query, nil)
		limit, cursor := pagination(req)
		if limit != tc.wantLimit || cursor != tc.wantCursor {
			t.Fatalf("%q: got (%d, %q), want (%d, %q)", tc.query, limit, cursor, tc.wantLimit, tc.wantCursor)
		}
	}
}
