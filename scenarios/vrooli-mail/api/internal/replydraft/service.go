// Package replydraft prepares local reply drafts from authorized captured mail.
package replydraft

import (
	"context"
	"errors"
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

var ErrUnavailable = errors.New("reply draft unavailable")

type MessageReader interface {
	Get(context.Context, string, string) (mailbox.CapturedMessage, error)
}
type AccountReader interface {
	Get(context.Context, string) (accounts.Account, error)
}
type DraftCreator interface {
	Create(context.Context, string, string, drafts.Content) (drafts.Draft, error)
}

type Service struct {
	Messages MessageReader
	Accounts AccountReader
	Drafts   DraftCreator
}

// Create uses an authorized cached message and creates only an unsent draft.
// The source headers are untrusted and do not establish the sender's identity.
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
	content, err := prepare(account, message.Message)
	if err != nil {
		return drafts.Draft{}, ErrUnavailable
	}
	again, err := s.Messages.Get(ctx, accountID, messageID)
	if err != nil || !reflect.DeepEqual(message, again) {
		return drafts.Draft{}, ErrUnavailable
	}
	current, err := s.Accounts.Get(ctx, accountID)
	if err != nil || current != account {
		return drafts.Draft{}, ErrUnavailable
	}
	return s.Drafts.Create(ctx, accountID, draftID, content)
}

func prepare(account accounts.Account, msg gmail.Message) (drafts.Content, error) {
	if msg.Payload == nil || !providerID(msg.ThreadID) {
		return drafts.Content{}, ErrUnavailable
	}
	for _, label := range msg.LabelIDs {
		if strings.EqualFold(label, "SENT") || strings.EqualFold(label, "DRAFT") {
			return drafts.Content{}, ErrUnavailable
		}
	}
	headers := map[string]string{}
	for _, header := range msg.Payload.Headers {
		name := strings.ToLower(header.Name)
		if name != "from" && name != "reply-to" && name != "subject" && name != "message-id" && name != "references" {
			continue
		}
		if _, exists := headers[name]; exists || len(header.Value) > 8192 || !utf8.ValidString(header.Value) || strings.ContainsAny(header.Value, "\x00\r\n") {
			return drafts.Content{}, ErrUnavailable
		}
		headers[name] = header.Value
	}
	original := strings.TrimSpace(headers["message-id"])
	if len(original) > 256 || !communication.ValidMessageID(original) {
		return drafts.Content{}, ErrUnavailable
	}
	recipient := headers["reply-to"]
	if recipient == "" {
		recipient = headers["from"]
	}
	addresses, ok := mailtext.ParseAddressList(recipient)
	if !ok || len(addresses) != 1 || addresses[0].Address == "" {
		return drafts.Content{}, ErrUnavailable
	}
	sender, err := mail.ParseAddress(account.Address)
	if err != nil || sender.Address != account.Address {
		return drafts.Content{}, ErrUnavailable
	}
	decodedSubject, ok := mailtext.DecodeHeader(headers["subject"])
	if !ok {
		return drafts.Content{}, ErrUnavailable
	}
	subject := strings.TrimSpace(decodedSubject)
	if len(subject) > 900 {
		return drafts.Content{}, ErrUnavailable
	}
	if !strings.HasPrefix(strings.ToLower(subject), "re:") {
		subject = "Re: " + subject
	}
	refs := strings.Fields(headers["references"])
	if len(refs) > 63 {
		return drafts.Content{}, ErrUnavailable
	}
	for _, ref := range refs {
		if len(ref) > 256 || !communication.ValidMessageID(ref) {
			return drafts.Content{}, ErrUnavailable
		}
	}
	if len(refs) == 0 || refs[len(refs)-1] != original {
		refs = append(refs, original)
	}
	return drafts.Content{Sender: sender.Address, To: []string{addresses[0].Address}, Subject: subject, ThreadID: msg.ThreadID, InReplyTo: original, References: refs}, nil
}

func providerID(value string) bool {
	if len(value) == 0 || len(value) > 256 {
		return false
	}
	for _, c := range value {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}
