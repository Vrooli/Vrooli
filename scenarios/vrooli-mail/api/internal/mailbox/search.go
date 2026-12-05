package mailbox

import (
	"encoding/base64"
	"mime"
	"strings"
	"unicode/utf8"

	"vrooli-mail/internal/gmail"
)

// MatchesCaptured performs bounded literal search on already-authorized local
// content. Unsupported or large bodies are not searched; the caller must expose
// incomplete coverage. It never extracts attachments or renders HTML.
func MatchesCaptured(message gmail.Message, query string) bool {
	needle := strings.ToLower(query)
	if needle == "" {
		return true
	}
	contains := func(s string) bool { return strings.Contains(strings.ToLower(s), needle) }
	if contains(message.Snippet) {
		return true
	}
	if message.Payload == nil {
		return false
	}
	for _, h := range message.Payload.Headers {
		if strings.EqualFold(h.Name, "From") || strings.EqualFold(h.Name, "To") || strings.EqualFold(h.Name, "Cc") || strings.EqualFold(h.Name, "Subject") {
			if contains(h.Value) {
				return true
			}
		}
	}
	parts, bytes := 0, 0
	var visit func(*gmail.MessagePart, int) bool
	visit = func(part *gmail.MessagePart, depth int) bool {
		if part == nil || depth > 50 || parts >= 1000 || bytes >= 256<<10 {
			return false
		}
		parts++
		for _, h := range part.Headers {
			if strings.EqualFold(h.Name, "Content-Disposition") {
				disposition, _, e := mime.ParseMediaType(h.Value)
				if e == nil && strings.EqualFold(disposition, "attachment") {
					return false
				}
			}
		}
		kind, _, err := mime.ParseMediaType(part.MimeType)
		if err == nil && strings.EqualFold(kind, "text/plain") && part.Filename == "" && len(part.Body.Data) <= 90_000 {
			decoded, e := base64.RawURLEncoding.DecodeString(part.Body.Data)
			if e == nil && len(decoded) <= 64<<10 && utf8.Valid(decoded) {
				bytes += len(decoded)
				if contains(string(decoded)) {
					return true
				}
			}
		}
		for i := range part.Parts {
			if visit(&part.Parts[i], depth+1) {
				return true
			}
		}
		return false
	}
	return visit(message.Payload, 0)
}
