package modelrender

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"audio-tools/internal/catalog"
)

func TestDocsMatchRenderer(t *testing.T) {
	want := RenderMarkdown(catalog.DefaultModels())
	path := filepath.Join("..", "..", "..", "docs", "reference", "models.md")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(raw) != want {
		t.Fatalf("%s is stale; regenerate with: cd api && go run ./cmd/render-models", path)
	}
}

func TestGPTPricingRenders(t *testing.T) {
	doc := RenderMarkdown(catalog.DefaultModels())
	for _, want := range []string{"gpt-live-1.1", "$0.05 active / $0.02 standby USD/min", "[source](https://developers.openai.com/api/docs/pricing)", "candidate"} {
		if !strings.Contains(doc, want) {
			t.Errorf("generated docs missing %q", want)
		}
	}
}
