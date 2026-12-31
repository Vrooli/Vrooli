package workspace

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

var errChanged = errors.New("This record changed in another editor. Keep a copy of your edits and reload before saving.")

// Hash the canonical document, independent of whitespace, field order and
// approval number. Two different drafts may share a single approval number.
func revision(b doc) string {
	data, _ := json.Marshal(b) // committed records contain only JSON values
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func setRevision(w http.ResponseWriter, b doc) {
	w.Header().Set("ETag", strconv.Quote(revision(b)))
}

// Call while holding the store lock, after replaying interrupted commits and
// before approving, archiving or writing any part of the submitted document.
func checkRevision(h http.Header, current doc) error {
	match, none := h.Get("If-Match"), h.Get("If-None-Match")
	if match == "" && none == "" {
		return nil
	}
	if match != "" && !matches(current, match, false) || none != "" && matches(current, none, true) {
		return errChanged
	}
	return nil
}

func matches(current doc, values string, weak bool) bool {
	if current == nil {
		return false
	}
	if strings.TrimSpace(values) == "*" {
		return true
	}
	tag := strconv.Quote(revision(current))
	for _, v := range strings.Split(values, ",") {
		v = strings.TrimSpace(v)
		if weak {
			v = strings.TrimPrefix(v, "W/")
		}
		if v == tag {
			return true
		}
	}
	return false
}
