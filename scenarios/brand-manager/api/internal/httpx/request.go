package httpx

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

// ReadJSON accepts one complete non-null JSON value. Read to EOF before
// decoding so an interrupted or oversized body cannot commit a valid prefix.
// The destination type owns field validation and compatibility.
func ReadJSON(w http.ResponseWriter, r *http.Request, limit int64, dst any) error {
	return readJSON(w, r, limit, dst, false)
}

// ReadStrictJSON is for commands where an unknown field could silently
// broaden the requested operation, such as an ignored rule filter.
func ReadStrictJSON(w http.ResponseWriter, r *http.Request, limit int64, dst any) error {
	return readJSON(w, r, limit, dst, true)
}

func readJSON(w http.ResponseWriter, r *http.Request, limit int64, dst any, strict bool) error {
	if r.ContentLength > limit {
		return &http.MaxBytesError{Limit: limit}
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		return err
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return errors.New("expected a non-null JSON value")
	}
	if !strict {
		return json.Unmarshal(raw, dst)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if dec.Decode(new(any)) != io.EOF {
		return errors.New("expected one document")
	}
	return nil
}

// WriteInputError gives size violations a different remedy from malformed JSON.
func WriteInputError(w http.ResponseWriter, err error, invalid, tooLarge string) {
	var oversized *http.MaxBytesError
	if errors.As(err, &oversized) {
		WriteError(w, http.StatusRequestEntityTooLarge, "payload_too_large", tooLarge)
		return
	}
	WriteError(w, http.StatusBadRequest, "invalid_request", invalid)
}
