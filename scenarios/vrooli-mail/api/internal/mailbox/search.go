package mailbox

import (
	"mime"
	"strings"

	"vrooli-mail/internal/gmail"
	"vrooli-mail/internal/mailtext"
)

// MatchEvidence identifies the captured source that matched a literal query.
// PartPath is a zero-based path through MIME children for plain text only.
// The corresponding message remains the source of truth; no extracted text is
// persisted, sent to a model, or treated as trusted markup.
type MatchEvidence struct {
	Source   string
	PartPath []uint32
}

// MatchesCaptured performs bounded literal search on already-authorized local
// content. Unsupported or large bodies are not searched; the caller must expose
// incomplete coverage. It never extracts attachments or renders HTML.
func MatchesCaptured(message gmail.Message, query string) bool {
	_, ok := MatchCaptured(message, query)
	return ok
}

func MatchCaptured(message gmail.Message, query string) (MatchEvidence, bool) {
	needle := strings.ToLower(query)
	if needle == "" {
		return MatchEvidence{}, true
	}
	contains := func(s string) bool { return strings.Contains(strings.ToLower(s), needle) }
	if contains(message.Snippet) {
		return MatchEvidence{Source: "snippet"}, true
	}
	if message.Payload == nil {
		return MatchEvidence{}, false
	}
	for _, h := range message.Payload.Headers {
		name := strings.ToLower(h.Name)
		switch name {
		case "from", "to", "cc", "subject":
			if contains(h.Value) {
				return MatchEvidence{Source: "header:" + name}, true
			}
			if decoded, ok := mailtext.DecodeHeader(h.Value); ok && contains(decoded) {
				return MatchEvidence{Source: "header:" + name}, true
			}
		}
	}
	parts, bytes := 0, 0
	var visit func(*gmail.MessagePart, int, []uint32) (MatchEvidence, bool)
	visit = func(part *gmail.MessagePart, depth int, path []uint32) (MatchEvidence, bool) {
		if part == nil || depth > 50 || parts >= 1000 || bytes >= 256<<10 {
			return MatchEvidence{}, false
		}
		parts++
		if excludedBodyPart(part) {
			return MatchEvidence{}, false
		}
		kind, _, err := mime.ParseMediaType(part.MimeType)
		if err == nil && strings.EqualFold(kind, "text/plain") {
			decoded, ok := mailtext.DecodePart(part, 64<<10, 64<<10, false)
			if ok && len(decoded) <= (256<<10)-bytes {
				bytes += len(decoded)
				if contains(decoded) {
					return MatchEvidence{Source: "plain_text", PartPath: append([]uint32(nil), path...)}, true
				}
			}
		}
		for i := range part.Parts {
			child := append(path, uint32(i))
			if match, ok := visit(&part.Parts[i], depth+1, child); ok {
				return match, true
			}
		}
		return MatchEvidence{}, false
	}
	return visit(message.Payload, 0, nil)
}
