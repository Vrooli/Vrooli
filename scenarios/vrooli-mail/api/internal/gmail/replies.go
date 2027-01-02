package gmail

import "strings"

// PossibleReplyTo reports an unverified exact header reference. It does not
// authenticate the sender or prove that mailbox capture is complete.
func PossibleReplyTo(m Message, id string) bool {
	if id == "" || m.Payload == nil {
		return false
	}
	for _, label := range m.LabelIDs {
		if label == "SENT" || label == "DRAFT" {
			return false
		}
	}
	for _, h := range m.Payload.Headers {
		if strings.EqualFold(h.Name, "In-Reply-To") || strings.EqualFold(h.Name, "References") {
			for _, token := range strings.Fields(h.Value) {
				if token == id {
					return true
				}
			}
		}
	}
	return false
}
