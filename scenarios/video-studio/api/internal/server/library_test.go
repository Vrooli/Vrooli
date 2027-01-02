package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestLibraryResources(t *testing.T) {
	w := httptest.NewRecorder()
	(&Server{}).Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/library", nil))
	var data libraryResponse
	if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil || w.Code != 200 || len(data.Targets) == 0 {
		t.Fatalf("library status %d, targets %d, decode %v", w.Code, len(data.Targets), err)
	}
	if len(data.Formats) < 37 || len(data.Skills) < 13 || !strings.Contains(data.Formats["in-this-town-roblox"], "Hook and structure") {
		t.Fatalf("missing guides, got %d formats and %d skills", len(data.Formats), len(data.Skills))
	}
	for _, name := range []string{"video-studio-minecraft", "video-studio-roblox"} {
		body, err := os.ReadFile("../../../skills/" + name + "/SKILL.md")
		if err != nil || data.Skills[name] != string(body) {
			t.Errorf("incomplete %s, read error %v", name, err)
		}
	}
}
