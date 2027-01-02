package agentpolicy

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"strings"

	"brand-manager/internal/httpx"
	"brand-manager/internal/workspace"
)

func guide(w http.ResponseWriter, id string) {
	data, err := workspace.Approved(id, 0)
	var b document
	if errors.Is(err, fs.ErrNotExist) {
		httpx.WriteError(w, 404, "not_found", "No approved guide was found. Check the brand ID and approval status.")
		return
	}
	if errors.Is(err, fs.ErrInvalid) {
		httpx.WriteError(w, 400, "invalid_identifier", "Use a valid brand ID.")
		return
	}
	if err != nil || json.Unmarshal(data, &b) != nil || !validGuide(b) {
		httpx.WriteError(w, 503, "guide_unavailable", "Cannot read the approved guide. Check library storage before retrying.")
		return
	}
	out := document{}
	for _, key := range []string{"name", "line", "story", "voice", "type", "cols", "ver", "approvedIcon", "approvedDark"} {
		out[key] = b[key]
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

func validGuide(b document) bool {
	name, _ := b["name"].(string)
	version, _ := b["ver"].(float64)
	return strings.TrimSpace(name) != "" && version > 0 && workspace.ValidateReviewFields(b) == nil
}
