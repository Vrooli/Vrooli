package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSnippetSubmissionCannotSelfCertify(t *testing.T) {
	for _, claim := range []string{"tested", "official"} {
		payload := `{"title":"Example","code":"sample","language":"go","snippet_type":"basic_request","` + claim + `":true}`
		w := httptest.NewRecorder()
		createSnippetHandler(w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(payload)))
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "review") {
			t.Errorf("unexpected response for %s: %d %s", claim, w.Code, w.Body.String())
		}
	}
}

func TestMissingVoteDoesNotCountAsNegative(t *testing.T) {
	w := httptest.NewRecorder()
	voteSnippetHandler(w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader("{}")))
	if w.Code != http.StatusBadRequest {
		t.Errorf("unexpected status %d", w.Code)
	}
}
