// Package httpx has helpers for JSON requests, answers and errors with a status.
package httpx

import (
	"encoding/json"
	"errors"
	"net/http"
)

// ------------------------------------------------------------- helpers

func WriteJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func WriteErr(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	var he *Error
	if errors.As(err, &he) {
		code = he.code
	}
	WriteJSON(w, code, map[string]string{"error": err.Error()})
}

func ReadJSON(r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(nil, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		return BadRequest("invalid JSON: " + err.Error())
	}
	return nil
}

type Error struct {
	code int
	msg  string
}

func (e *Error) Error() string { return e.msg }

func BadRequest(msg string) error { return NewError(400, msg) }

// NewError is an error with the HTTP status the API answers with.
func NewError(code int, msg string) error { return &Error{code, msg} }
