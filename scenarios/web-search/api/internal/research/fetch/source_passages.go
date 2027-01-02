package fetch

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"

	"golang.org/x/net/html"

	"web-search/internal/evidence"
	internalresearch "web-search/internal/research"
)

func (f *HTTPFetcher) FetchExactSource(ctx context.Context, fetchURL, locator string) internalresearch.ExactSourceObservation {
	bounded := *f
	if bounded.MaxBodyBytes > evidence.MaxContentBytes {
		bounded.MaxBodyBytes = evidence.MaxContentBytes
	}
	response, err := bounded.fetchPage(ctx, fetchURL, HTTPValidators{})
	out := internalresearch.ExactSourceObservation{Observation: response.observation, Access: response.access, HTTPStatus: response.statusCode}
	if err != nil || out.Access != internalresearch.SourceReadable {
		return out
	}
	var locatorHTML []byte
	if locator != "" && response.mediaType != "text/plain" {
		var restricted bool
		locatorHTML, restricted = inspectSourceHTML(response.body, locator)
		if restricted {
			out.Access = internalresearch.SourceAccessRestricted
			return out
		}
	}
	text := extractResponseText(response.body)
	if text == "" {
		out.Access = internalresearch.SourceEmptyContent
		return out
	}
	if len(text) > evidence.MaxContentBytes {
		out.Access = internalresearch.SourceContentTooLarge
		return out
	}
	out.Observation.Content = []byte(text)
	out.Observation.Retention = "metadata-and-extracted-content"
	out.EndByte = len(text)
	if locator == "" {
		return out
	}
	// Pin only a unique exact span of the retained extraction. Empty and
	// ambiguous locators cannot establish which bytes support the citation.
	located := extractResponseText(locatorHTML)
	start := strings.Index(text, located)
	if located == "" || start < 0 || strings.LastIndex(text, located) != start {
		out.Access = internalresearch.SourceLocatorUnavailable
		out.EndByte = 0
		return out
	}
	out.StartByte, out.EndByte = start, start+len(located)
	return out
}

// inspectSourceHTML finds the complete element selected by the HTML id. It
// also respects the publisher's machine-readable non-free access marker.
func inspectSourceHTML(body []byte, locator string) (fragment []byte, restricted bool) {
	tokens := html.NewTokenizer(bytes.NewReader(body))
	var anchorTag string
	var jsonLD bool
	var offset, start, nesting, matches int
	for {
		kind := tokens.Next()
		if kind == html.ErrorToken {
			if matches != 1 {
				return nil, false
			}
			return fragment, false
		}
		rawStart := offset
		offset += len(tokens.Raw())
		switch kind {
		case html.StartTagToken, html.SelfClosingTagToken:
			token := tokens.Token()
			if token.Data == "meta" && strings.EqualFold(attribute(token, "itemprop"), "isAccessibleForFree") && explicitlyFalse(attribute(token, "content")) {
				return nil, true
			}
			if token.Data == "script" && kind == html.StartTagToken {
				jsonLD = strings.EqualFold(attribute(token, "type"), "application/ld+json")
			}
			if nesting > 0 && kind == html.StartTagToken && token.Data == anchorTag {
				nesting++
			}
			if locator != "" && attribute(token, "id") == locator {
				matches++
				if matches == 1 && kind == html.StartTagToken {
					anchorTag, start, nesting = token.Data, rawStart, 1
				}
			}
		case html.EndTagToken:
			token := tokens.Token()
			if token.Data == "script" {
				jsonLD = false
			}
			if nesting > 0 && token.Data == anchorTag {
				nesting--
				if nesting == 0 {
					fragment = body[start:offset]
				}
			}
		case html.TextToken:
			if jsonLD {
				var payload any
				if json.Unmarshal(tokens.Raw(), &payload) == nil && hasNonFreeAccess(payload) {
					return nil, true
				}
			}
		}
	}
}

func attribute(token html.Token, key string) string {
	for _, attr := range token.Attr {
		if attr.Key == key {
			return attr.Val
		}
	}
	return ""
}

func explicitlyFalse(value string) bool {
	return strings.EqualFold(strings.TrimSpace(value), "false")
}

func hasNonFreeAccess(value any) bool {
	switch value := value.(type) {
	case map[string]any:
		for key, field := range value {
			if key == "isAccessibleForFree" {
				switch flag := field.(type) {
				case bool:
					if !flag {
						return true
					}
				case string:
					if explicitlyFalse(flag) {
						return true
					}
				}
			}
			if hasNonFreeAccess(field) {
				return true
			}
		}
	case []any:
		for _, member := range value {
			if hasNonFreeAccess(member) {
				return true
			}
		}
	}
	return false
}

var _ internalresearch.ExactSourceFetcher = (*HTTPFetcher)(nil)
var _ internalresearch.ExactSourceFetcher = (*EscalatingFetcher)(nil)
