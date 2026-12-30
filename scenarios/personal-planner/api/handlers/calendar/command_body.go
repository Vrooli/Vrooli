package calendar

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"personal-planner/internal/httpx"
)

// Calendar commands accept a single object. A truncated body must never look
// complete simply because an additional value fell beyond the byte limit.
func decodeCommand[T any](w http.ResponseWriter, r *http.Request, target *T, limit int64) bool {
	body := http.MaxBytesReader(w, r.Body, limit)
	defer body.Close()
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	// Decode through the pointer so an explicit null cannot become a zero-value command.
	if err := decoder.Decode(&target); err != nil || target == nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "Calendar request is invalid.")
		return false
	}
	if err := decoder.Decode(new(json.RawMessage)); !errors.Is(err, io.EOF) {
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "Send one calendar command within the request size limit.")
		return false
	}
	return true
}
