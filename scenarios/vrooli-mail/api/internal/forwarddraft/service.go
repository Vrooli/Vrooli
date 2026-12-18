// Package forwarddraft prepares unsent forwards from authorized captured mail.
package forwarddraft

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"html"
	"mime"
	"net/mail"
	"reflect"
	"strings"
	"unicode/utf8"

	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/communication"
	"vrooli-mail/internal/drafts"
	"vrooli-mail/internal/gmail"
	"vrooli-mail/internal/mailbox"
	"vrooli-mail/internal/mailtext"
)

var ErrUnavailable = errors.New("forward draft unavailable or source content unsupported")

type attachmentPart struct{ id, contentID string }

type Messages interface {
	Get(context.Context, string, string) (mailbox.CapturedMessage, error)
}
type Accounts interface {
	Get(context.Context, string) (accounts.Account, error)
}
type Attachments interface {
	Get(context.Context, string, string, string) (mailbox.Attachment, error)
}
type Drafts interface {
	Create(context.Context, string, string, drafts.Content) (drafts.Draft, error)
	UploadAttachment(context.Context, string, string, string, []byte) (drafts.Attachment, error)
}
type Service struct {
	Messages    Messages
	Accounts    Accounts
	Attachments Attachments
	Drafts      Drafts
}

// Create copies bounded, captured text and HTML plus every recognized
// attachment. It does not select recipients or send a message. Every copied
// byte is later included in the ordinary exact-content decision.
func (s Service) Create(ctx context.Context, accountID, draftID, messageID string) (drafts.Draft, error) {
	if s.Messages == nil || s.Accounts == nil || s.Drafts == nil || strings.TrimSpace(accountID) == "" || strings.TrimSpace(draftID) == "" || strings.TrimSpace(messageID) == "" {
		return drafts.Draft{}, ErrUnavailable
	}
	message, err := s.Messages.Get(ctx, accountID, messageID)
	if err != nil || message.AccountID != accountID || message.Message.ID != messageID {
		return drafts.Draft{}, ErrUnavailable
	}
	account, err := s.Accounts.Get(ctx, accountID)
	if err != nil || account.ID != accountID || account.BindingID == "" {
		return drafts.Draft{}, ErrUnavailable
	}
	content, ids, err := prepare(account, message.Message)
	if err != nil {
		return drafts.Draft{}, ErrUnavailable
	}
	if len(ids) > 0 && s.Attachments == nil {
		return drafts.Draft{}, ErrUnavailable
	}
	var size int64
	for _, part := range ids {
		item, err := s.Attachments.Get(ctx, accountID, messageID, part.id)
		if err != nil || int64(len(item.Bytes)) > 20<<20 {
			return drafts.Draft{}, ErrUnavailable
		}
		size += int64(len(item.Bytes))
		if size > drafts.MaxAttachmentBytes {
			return drafts.Draft{}, ErrUnavailable
		}
		filename := item.Filename
		if filename == "" && part.contentID != "" {
			sum := sha256.Sum256([]byte(part.contentID))
			filename = fmt.Sprintf("inline-%x", sum[:8])
		}
		stored, err := s.Drafts.UploadAttachment(ctx, accountID, filename, item.MediaType, item.Bytes)
		if err != nil || stored.Ref == "" {
			return drafts.Draft{}, ErrUnavailable
		}
		content.AttachmentRefs = append(content.AttachmentRefs, stored.Ref)
		content.AttachmentContentIDs = append(content.AttachmentContentIDs, part.contentID)
	}
	if len(content.AttachmentContentIDs) > 0 {
		hasInline := false
		for _, id := range content.AttachmentContentIDs {
			if id != "" {
				hasInline = true
				break
			}
		}
		if !hasInline {
			content.AttachmentContentIDs = nil
		}
	}
	again, err := s.Messages.Get(ctx, accountID, messageID)
	if err != nil || !reflect.DeepEqual(again, message) {
		return drafts.Draft{}, ErrUnavailable
	}
	current, err := s.Accounts.Get(ctx, accountID)
	if err != nil || current != account {
		return drafts.Draft{}, ErrUnavailable
	}
	return s.Drafts.Create(ctx, accountID, draftID, content)
}

// prepare refuses ambiguous headers, inaccessible bodies, malformed encodings,
// excessive trees and unaddressable attachments rather than producing a
// forward that silently loses part of the source.
func prepare(account accounts.Account, msg gmail.Message) (drafts.Content, []attachmentPart, error) {
	if msg.Payload == nil {
		return drafts.Content{}, nil, ErrUnavailable
	}
	sender, err := mail.ParseAddress(account.Address)
	if err != nil || sender.Address != account.Address {
		return drafts.Content{}, nil, ErrUnavailable
	}
	headers := map[string]string{}
	for _, h := range msg.Payload.Headers {
		name := strings.ToLower(h.Name)
		if name != "from" && name != "to" && name != "date" && name != "subject" {
			continue
		}
		if _, exists := headers[name]; exists || len(h.Value) > 8192 || !utf8.ValidString(h.Value) || strings.ContainsAny(h.Value, "\x00\r\n") {
			return drafts.Content{}, nil, ErrUnavailable
		}
		headers[name] = h.Value
	}
	for _, name := range []string{"from", "to", "subject"} {
		decoded, ok := mailtext.DecodeHeader(headers[name])
		if !ok {
			return drafts.Content{}, nil, ErrUnavailable
		}
		headers[name] = decoded
	}
	subject := strings.TrimSpace(headers["subject"])
	if len(subject) > 900 {
		return drafts.Content{}, nil, ErrUnavailable
	}
	if !strings.HasPrefix(strings.ToLower(subject), "fwd:") {
		subject = "Fwd: " + subject
	}
	var body, htmlBody string
	foundBody := false
	foundHTML := false
	plainGroup, htmlGroup, nextGroup := 0, 0, 0
	var ids []attachmentPart
	knownIDs := map[string]bool{}
	parts := 0
	var visit func(*gmail.MessagePart, int, int) error
	visit = func(part *gmail.MessagePart, depth int, alternativeGroup int) error {
		parts++
		if part == nil || depth > 50 || parts > 1000 {
			return ErrUnavailable
		}
		attachment := part.Filename != ""
		contentID := ""
		for _, h := range part.Headers {
			if strings.EqualFold(h.Name, "Content-ID") {
				if contentID != "" || !communication.ValidMessageID(strings.TrimSpace(h.Value)) {
					return ErrUnavailable
				}
				contentID = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(h.Value), "<"), ">")
				attachment = true
			}
			if strings.EqualFold(h.Name, "Content-Disposition") {
				disposition, _, e := mime.ParseMediaType(h.Value)
				if e != nil {
					return ErrUnavailable
				}
				attachment = attachment || strings.EqualFold(disposition, "attachment")
			}
		}
		if attachment {
			if len(part.Parts) != 0 || len(ids) >= 16 || (part.Filename == "" && contentID == "") || part.Body.Size < 0 || part.Body.Size > 20<<20 || (contentID != "" && knownIDs[contentID]) {
				return ErrUnavailable
			}
			id := part.Body.AttachmentID
			if id == "" {
				if part.PartID == "" {
					return ErrUnavailable
				}
				id = "inline:" + part.PartID
			}
			if contentID != "" {
				knownIDs[contentID] = true
			}
			ids = append(ids, attachmentPart{id: id, contentID: contentID})
			return nil
		}
		kind, _, e := mime.ParseMediaType(part.MimeType)
		if e != nil && part.MimeType != "" {
			return ErrUnavailable
		}
		if strings.EqualFold(kind, "text/plain") || strings.EqualFold(kind, "text/html") {
			isHTML := strings.EqualFold(kind, "text/html")
			if (isHTML && foundHTML) || (!isHTML && foundBody) || len(part.Parts) != 0 {
				return ErrUnavailable
			}
			data, ok := mailtext.DecodePart(part, 512<<10, 512<<10, true)
			if !ok {
				return ErrUnavailable
			}
			if isHTML {
				htmlBody, foundHTML, htmlGroup = data, true, alternativeGroup
			} else {
				body, foundBody, plainGroup = data, true, alternativeGroup
			}
			return nil
		}
		if len(part.Parts) == 0 || !strings.HasPrefix(strings.ToLower(kind), "multipart/") {
			return ErrUnavailable
		}
		group := 0
		if strings.EqualFold(kind, "multipart/related") {
			group = alternativeGroup
		}
		if strings.EqualFold(kind, "multipart/alternative") {
			nextGroup++
			group = nextGroup
		}
		for i := range part.Parts {
			if e := visit(&part.Parts[i], depth+1, group); e != nil {
				return e
			}
		}
		return nil
	}
	if err := visit(msg.Payload, 0, 0); err != nil || (!foundBody && !foundHTML) || (foundBody && foundHTML && (plainGroup == 0 || plainGroup != htmlGroup)) {
		return drafts.Content{}, nil, ErrUnavailable
	}
	// Ensure Content-ID references, including CSS escapes, resolve to captured parts.
	if foundHTML {
		if !communication.InlineReferencesValid(htmlBody, knownIDs) {
			return drafts.Content{}, nil, ErrUnavailable
		}
	} else if len(knownIDs) > 0 {
		return drafts.Content{}, nil, ErrUnavailable
	}
	if !foundBody {
		body = "The original message was captured as HTML. Its source follows:\n\n" + htmlBody
	}
	quoted := fmt.Sprintf("\n\n---------- Forwarded message ----------\nFrom: %s\nDate: %s\nTo: %s\nSubject: %s\n\n%s", headers["from"], headers["date"], headers["to"], headers["subject"], body)
	forwardHTML := ""
	if foundHTML {
		forwardHTML = fmt.Sprintf("<div>---------- Forwarded message ----------<br>From: %s<br>Date: %s<br>To: %s<br>Subject: %s</div>\n%s", html.EscapeString(headers["from"]), html.EscapeString(headers["date"]), html.EscapeString(headers["to"]), html.EscapeString(headers["subject"]), htmlBody)
	}
	return drafts.Content{Sender: sender.Address, Subject: subject, TextBody: quoted, HTMLBody: forwardHTML}, ids, nil
}
