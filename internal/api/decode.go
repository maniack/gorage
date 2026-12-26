package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// maxJSONBody bounds JSON request bodies; uploads have their own limits.
const maxJSONBody = 64 << 10

// decodeJSON reads exactly one JSON object into dst, rejecting unknown
// fields, trailing data and oversized bodies. On failure it writes the error
// response and returns false.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSONBody))
	dec.DisallowUnknownFields()
	err := dec.Decode(dst)
	if err == nil {
		if dec.Decode(&struct{}{}) != io.EOF {
			err = errors.New("unexpected data after the JSON object")
		}
	}
	if err == nil {
		return true
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeError(w, r, http.StatusRequestEntityTooLarge, CodeTooLarge, fmt.Sprintf("request body exceeds %d bytes", maxJSONBody))
		return false
	}
	writeError(w, r, http.StatusBadRequest, CodeInvalidRequest, "invalid JSON body: "+describe(err))
	return false
}

// describe keeps decoder messages that name fields and types, and hides the
// rest (they may echo input).
func describe(err error) string {
	var syntax *json.SyntaxError
	var typ *json.UnmarshalTypeError
	switch {
	case errors.As(err, &typ):
		return fmt.Sprintf("field %q has the wrong type", typ.Field)
	case errors.As(err, &syntax), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		return "malformed JSON"
	}
	msg := err.Error()
	// "json: unknown field \"x\"" is safe and useful.
	if len(msg) < 200 {
		return msg
	}
	return "malformed JSON"
}
