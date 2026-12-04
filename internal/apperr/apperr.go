// Package apperr defines typed application errors mapped to API error codes.
package apperr

import (
	"errors"
	"fmt"
	"net/http"
)

// Error is a domain error with an HTTP status and stable API code.
type Error struct {
	Status  int
	Code    string
	Message string
	Details map[string]any
	Err     error
}

func (e *Error) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %v", e.Code, e.Err)
	}
	return e.Code + ": " + e.Message
}

func (e *Error) Unwrap() error { return e.Err }

// New creates an Error.
func New(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

// Wrap attaches a cause.
func (e *Error) Wrap(err error) *Error {
	c := *e
	c.Err = err
	return &c
}

// WithDetails attaches field details.
func (e *Error) WithDetails(d map[string]any) *Error {
	c := *e
	c.Details = d
	return &c
}

var (
	ErrBadRequest    = New(http.StatusBadRequest, "bad_request", "Invalid request.")
	ErrUnauthorized  = New(http.StatusUnauthorized, "unauthorized", "Authentication required.")
	ErrOIDCInvalid   = New(http.StatusUnauthorized, "oidc_invalid", "Invalid OIDC token.")
	ErrForbidden     = New(http.StatusForbidden, "forbidden", "Not allowed.")
	ErrNotFound      = New(http.StatusNotFound, "not_found", "Not found.")
	ErrConflict      = New(http.StatusConflict, "conflict", "Conflict.")
	ErrSlugTaken     = New(http.StatusConflict, "slug_taken", "Slug is already taken.")
	ErrNotDeployable = New(http.StatusConflict, "release_not_deployable", "Release cannot be deployed.")
	ErrTooLarge      = New(http.StatusRequestEntityTooLarge, "payload_too_large", "Payload too large.")
	ErrValidation    = New(http.StatusUnprocessableEntity, "validation_failed", "Validation failed.")
	ErrSlugReserved  = New(http.StatusUnprocessableEntity, "slug_reserved", "Slug is reserved.")
	ErrFramework     = New(http.StatusUnprocessableEntity, "framework_unsupported", "Framework is not supported.")
	ErrArtifact      = New(http.StatusUnprocessableEntity, "artifact_invalid", "Artifact is invalid.")
	ErrLimit         = New(http.StatusUnprocessableEntity, "limit_reached", "Limit reached.")
	ErrRateLimited   = New(http.StatusTooManyRequests, "rate_limited", "Too many requests.")
	ErrGitHub        = New(http.StatusBadGateway, "github_error", "GitHub request failed.")
	ErrUnavailable   = New(http.StatusServiceUnavailable, "unavailable", "Service unavailable.")
	ErrInternal      = New(http.StatusInternalServerError, "internal", "Internal error.")
)

// From maps any error to an *Error, defaulting to internal.
func From(err error) *Error {
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return ErrInternal.Wrap(err)
}
