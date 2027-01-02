package library

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
)

// Authorize before reading a request body. Each command accepts exactly one
// JSON value, bounded by the original limit for that operation.
func (h *HTTPHandler) catalogWrite(w http.ResponseWriter, r *http.Request, input any, limit int64, invalid string) (string, bool) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return "", false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	if !singleCatalogValue(decoder, input) {
		http.Error(w, invalid, http.StatusBadRequest)
		return "", false
	}
	return owner, true
}

func singleCatalogValue(decoder *json.Decoder, input any) bool {
	return decoder.Decode(input) == nil && decoder.Decode(&struct{}{}) == io.EOF
}

func catalogResult(w http.ResponseWriter, status int, body any, err error) {
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return
	}
	writeJSON(w, status, body)
}

// Catalog endpoints accept positive page sizes. The repository caps the
// effective limit, preserving existing callers that request a larger page.
func catalogPageSize(r *http.Request) (int, bool) {
	raw := r.URL.Query().Get("limit")
	if raw == "" {
		return 50, true
	}
	n, err := strconv.Atoi(raw)
	return n, err == nil && n > 0
}
