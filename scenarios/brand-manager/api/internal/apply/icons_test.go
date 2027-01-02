package apply

import (
	"strings"
	"testing"
)

func TestRewriteMetaImageAddsMissingSocialTags(t *testing.T) {
	document := `<html><head><title>API Library</title></head><body></body></html>`
	document = rewriteMetaImage(document, "og:image", "/public/og-image.png")
	document = rewriteMetaImage(document, "twitter:image", "/public/og-image.png")
	for _, want := range []string{
		`<meta property="og:image" content="/public/og-image.png" />`,
		`<meta name="twitter:image" content="/public/og-image.png" />`,
	} {
		if !strings.Contains(document, want) {
			t.Fatalf("social image tag missing: %s", want)
		}
	}
}

func TestRewriteMetaImageUpdatesExistingTagWithoutDuplicate(t *testing.T) {
	document := `<html><head><meta property="og:image" content="/old.png" /></head></html>`
	got := rewriteMetaImage(document, "og:image", `/public/image?x="quoted"`)
	if strings.Count(got, `property="og:image"`) != 1 {
		t.Fatalf("expected one Open Graph image tag, got %s", got)
	}
	if !strings.Contains(got, `/public/image?x=&#34;quoted&#34;`) {
		t.Fatalf("updated image URL was not HTML-escaped: %s", got)
	}
}
