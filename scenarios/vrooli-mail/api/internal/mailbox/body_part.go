package mailbox

import (
	"mime"
	"strings"

	"vrooli-mail/internal/gmail"
)

// excludedBodyPart prunes an entire MIME subtree if it is an attachment or
// its disposition cannot be interpreted safely. A nested text part does not
// become message body merely because it lacks its parent's attachment marker.
func excludedBodyPart(part *gmail.MessagePart) bool {
	if part == nil || part.Filename != "" || part.Body.AttachmentID != "" {
		return true
	}
	for _, h := range part.Headers {
		if strings.EqualFold(h.Name, "Content-Disposition") {
			disposition, _, err := mime.ParseMediaType(h.Value)
			if err != nil || strings.EqualFold(disposition, "attachment") {
				return true
			}
		}
	}
	return false
}
