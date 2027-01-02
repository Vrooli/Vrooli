package gmail

import (
	"bytes"
	"context"
	"io"
	"net/mail"
	"net/textproto"
	"reflect"

	"encoding/base64"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"vrooli-mail/internal/communication"
)

var rfcMessageIDPattern = regexp.MustCompile("^<[A-Za-z0-9.!#$%&'*+\\-/=?^_`{|}~]+@[A-Za-z0-9.-]+>$")

// FindSentCandidates queries one page of the exact RFC Message-ID under SENT.
// An empty page is never proof that a submission failed; callers must not retry
// solely because the provider has not indexed a message yet.
func (r Reader) FindSentCandidates(ctx context.Context, bindingID, messageID, pageToken string, limit int) (MessagePage, error) {
	var page MessagePage
	if len(messageID) > 512 || !rfcMessageIDPattern.MatchString(messageID) || len(pageToken) > 4096 || limit < 1 || limit > 100 {
		return page, ErrReadUnavailable
	}
	q := url.Values{"rfcMessageId": {messageID}, "maxResults": {strconv.Itoa(limit)}}
	if pageToken != "" {
		q.Set("pageToken", pageToken)
	}
	if err := r.get(ctx, bindingID, "/sent-lookup", q, &page, "", maxResponseBytes); err != nil {
		return MessagePage{}, err
	}
	for _, msg := range page.Messages {
		if !validProviderID(msg.ID) || !validProviderID(msg.ThreadID) {
			return MessagePage{}, ErrReadUnavailable
		}
	}
	return page, nil
}

type RawSentMessage struct {
	ID, ThreadID string
	Raw          []byte
}

// GetRawSentMessage requires the provider's SENT label on the retrieved message.
func (r Reader) GetRawSentMessage(ctx context.Context, bindingID, id string) (RawSentMessage, error) {
	var raw struct {
		ID       string   `json:"id"`
		ThreadID string   `json:"threadId"`
		LabelIDs []string `json:"labelIds"`
		Raw      string   `json:"raw"`
	}
	if !validProviderID(id) {
		return RawSentMessage{}, ErrReadUnavailable
	}
	if err := r.get(ctx, bindingID, "/raw/"+id, nil, &raw, "message", 32<<20); err != nil {
		return RawSentMessage{}, err
	}
	sent := false
	for _, label := range raw.LabelIDs {
		if label == "SENT" {
			sent = true
		}
	}
	if raw.ID != id || !validProviderID(raw.ThreadID) || !sent || strings.TrimSpace(raw.Raw) == "" {
		return RawSentMessage{}, ErrReadUnavailable
	}
	content, err := base64.RawURLEncoding.DecodeString(raw.Raw)
	if err != nil || len(content) == 0 || len(content) > 24<<20 {
		return RawSentMessage{}, ErrReadUnavailable
	}
	return RawSentMessage{ID: raw.ID, ThreadID: raw.ThreadID, Raw: content}, nil
}

// SentFinder accepts exactly one matching SENT message whose retained content
// and delivery headers agree with the constructed approved message. Gmail can
// rewrite or omit data (notably Bcc); such cases remain uncertain.
type SentFinder struct {
	Reader      Reader
	Attachments communication.AttachmentSource
}

func (f SentFinder) FindSent(ctx context.Context, bindingID, messageID string, snapshot communication.Snapshot) (communication.ProviderReceipt, error) {
	expected, err := communication.BuildMIME(ctx, snapshot, messageID, f.Attachments)
	if err != nil {
		return communication.ProviderReceipt{}, ErrReadUnavailable
	}
	page, err := f.Reader.FindSentCandidates(ctx, bindingID, messageID, "", 100)
	if err != nil || page.NextPageToken != "" || len(page.Messages) != 1 {
		return communication.ProviderReceipt{}, ErrReadUnavailable
	}
	candidate := page.Messages[0]
	actual, err := f.Reader.GetRawSentMessage(ctx, bindingID, candidate.ID)
	if err != nil || actual.ThreadID != candidate.ThreadID || (snapshot.ThreadID != "" && actual.ThreadID != snapshot.ThreadID) || !sameSentMessage(expected, actual.Raw) {
		return communication.ProviderReceipt{}, ErrReadUnavailable
	}
	return communication.ProviderReceipt{MessageID: actual.ID, ThreadID: actual.ThreadID}, nil
}

func sameSentMessage(expected, actual []byte) bool {
	want, e := mail.ReadMessage(bytes.NewReader(expected))
	if e != nil {
		return false
	}
	got, e := mail.ReadMessage(bytes.NewReader(actual))
	if e != nil {
		return false
	}
	for key := range got.Header {
		if strings.HasPrefix(strings.ToLower(key), "resent-") {
			return false
		}
	}
	for _, key := range []string{"From", "Sender", "To", "Cc", "Bcc", "Subject", "Message-Id", "In-Reply-To", "References", "Mime-Version", "Content-Type", "Content-Transfer-Encoding"} {
		if !reflect.DeepEqual(want.Header[textproto.CanonicalMIMEHeaderKey(key)], got.Header[textproto.CanonicalMIMEHeaderKey(key)]) {
			return false
		}
	}
	wantBody, e := io.ReadAll(want.Body)
	if e != nil {
		return false
	}
	gotBody, e := io.ReadAll(got.Body)
	return e == nil && bytes.Equal(wantBody, gotBody)
}
