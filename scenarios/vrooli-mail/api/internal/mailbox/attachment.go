package mailbox

import (
	"context"
	"encoding/base64"
	"reflect"
	"strings"

	"vrooli-mail/internal/gmail"
)

type AttachmentReader interface {
	GetAttachment(context.Context, string, string, string) ([]byte, error)
}

// AttachmentService reads only a part referenced by the current captured
// message, and rechecks the grant, binding and captured evidence afterwards.
type AttachmentService struct {
	Messages ReadService
	Accounts AccountReader
	Provider AttachmentReader
}

type Attachment struct {
	Filename, MediaType string
	Bytes               []byte
}

func (s AttachmentService) Get(ctx context.Context, account, messageID, attachmentID string) (Attachment, error) {
	if s.Accounts == nil || !valid(attachmentID, 263) {
		return Attachment{}, ErrMessageDenied
	}
	message, err := s.Messages.Get(ctx, account, messageID)
	if err != nil {
		return Attachment{}, ErrMessageDenied
	}
	var found *gmail.MessagePart
	inline := strings.HasPrefix(attachmentID, "inline:")
	partID := strings.TrimPrefix(attachmentID, "inline:")
	var visit func(*gmail.MessagePart) bool
	visit = func(part *gmail.MessagePart) bool {
		isAttachment := part.Filename != ""
		for _, header := range part.Headers {
			if strings.EqualFold(header.Name, "Content-Disposition") && strings.EqualFold(strings.TrimSpace(strings.SplitN(header.Value, ";", 2)[0]), "attachment") {
				isAttachment = true
			}
			if strings.EqualFold(header.Name, "Content-ID") && strings.TrimSpace(header.Value) != "" {
				isAttachment = true
			}
		}
		match := (!inline && part.Body.AttachmentID == attachmentID) || (inline && part.PartID == partID && part.Body.AttachmentID == "" && isAttachment)
		if match {
			if found != nil {
				return false
			}
			found = part
		}
		for i := range part.Parts {
			if !visit(&part.Parts[i]) {
				return false
			}
		}
		return true
	}
	if !visit(message.Message.Payload) || found == nil || found.Body.Size < 0 || found.Body.Size > 20<<20 {
		return Attachment{}, ErrMessageDenied
	}
	accountBefore, err := s.Accounts.Get(ctx, account)
	if err != nil || accountBefore.ID != account || !valid(accountBefore.BindingID, 128) {
		return Attachment{}, ErrMessageDenied
	}
	var data []byte
	if inline {
		if len(found.Body.Data) > base64.URLEncoding.EncodedLen(20<<20) {
			return Attachment{}, ErrMessageDenied
		}
		data, err = base64.RawURLEncoding.DecodeString(found.Body.Data)
		if err != nil {
			data, err = base64.URLEncoding.DecodeString(found.Body.Data)
		}
	} else {
		if s.Provider == nil {
			return Attachment{}, ErrMessageDenied
		}
		data, err = s.Provider.GetAttachment(ctx, accountBefore.BindingID, messageID, attachmentID)
	}
	if err != nil || int64(len(data)) != found.Body.Size {
		return Attachment{}, ErrMessageDenied
	}
	current, err := s.Messages.Get(ctx, account, messageID)
	if err != nil || !reflect.DeepEqual(current, message) {
		return Attachment{}, ErrMessageDenied
	}
	accountAfter, err := s.Accounts.Get(ctx, account)
	if err != nil || accountAfter != accountBefore {
		return Attachment{}, ErrMessageDenied
	}
	return Attachment{Filename: found.Filename, MediaType: found.MimeType, Bytes: data}, nil
}
