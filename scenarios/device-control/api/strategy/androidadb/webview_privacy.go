package androidadb

import (
	"net/url"
	"strings"
)

// sanitizeWebViewRendererURL retains only the renderer origin. Paths, query
// values, fragments and userinfo can contain account or page content and are
// not needed to identify the attached WebView process.
func sanitizeWebViewRendererURL(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme == "" {
		return ""
	}
	if parsed.Host != "" {
		return parsed.Scheme + "://" + parsed.Host
	}
	if strings.EqualFold(parsed.Scheme, "file") {
		return "file://"
	}
	return parsed.Scheme + ":"
}
