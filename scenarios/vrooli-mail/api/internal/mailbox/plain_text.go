package mailbox

import (
	"mime"
	"strings"

	"vrooli-mail/internal/gmail"
	"vrooli-mail/internal/mailtext"
)

// PlainText returns the first bounded, explicitly decodable captured plain-text
// body. It never treats attached text files as the message body.
func PlainText(root *gmail.MessagePart) (string, bool) {
	visited := 0
	var find func(*gmail.MessagePart, int) (string, bool)
	find = func(part *gmail.MessagePart, depth int) (string, bool) {
		if part == nil || depth > 50 || visited >= 1000 {
			return "", false
		}
		visited++
		if excludedBodyPart(part) {
			return "", false
		}
		kind, _, err := mime.ParseMediaType(part.MimeType)
		if err == nil && strings.EqualFold(kind, "text/plain") {
			return mailtext.DecodePart(part, 64<<10, 64<<10, false)
		}
		for i := range part.Parts {
			if text, ok := find(&part.Parts[i], depth+1); ok {
				return text, true
			}
		}
		return "", false
	}
	return find(root, 0)
}
