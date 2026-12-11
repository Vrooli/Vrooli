package gmail

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

var ErrReadUnavailable = errors.New("Gmail read unavailable")
var ErrMessageGone = errors.New("Gmail message no longer exists")
var ErrMessageTooLarge = errors.New("Gmail message exceeds the retrieval limit")
var ErrHistoryExpired = errors.New("Gmail history cursor expired; full sync required")

// ReadGateway invokes the fixed Hub read proxy without disclosing Google tokens.
type ReadGateway interface {
	Read(context.Context, string, string, url.Values, int64) (int, []byte, error)
}
type Reader struct{ Gateway ReadGateway }
type MessageRef struct {
	ID       string `json:"id"`
	ThreadID string `json:"threadId"`
}
type MessagePage struct {
	Messages           []MessageRef `json:"messages"`
	NextPageToken      string       `json:"nextPageToken"`
	ResultSizeEstimate uint64       `json:"resultSizeEstimate"`
}
type HistoryChange struct {
	Message  MessageRef `json:"message"`
	LabelIDs []string   `json:"labelIds"`
}
type HistoryRecord struct {
	ID              string          `json:"id"`
	MessagesAdded   []HistoryChange `json:"messagesAdded"`
	MessagesDeleted []HistoryChange `json:"messagesDeleted"`
	LabelsAdded     []HistoryChange `json:"labelsAdded"`
	LabelsRemoved   []HistoryChange `json:"labelsRemoved"`
}
type HistoryPage struct {
	History       []HistoryRecord `json:"history"`
	NextPageToken string          `json:"nextPageToken"`
	HistoryID     string          `json:"historyId"`
}

// ListMessages obtains one bounded page; callers must follow NextPageToken.
func (r Reader) ListMessages(ctx context.Context, bindingID, pageToken string, maxResults int) (MessagePage, error) {
	var page MessagePage
	if maxResults < 1 || maxResults > 500 || len(pageToken) > 4096 {
		return page, ErrReadUnavailable
	}
	q := url.Values{"maxResults": {strconv.Itoa(maxResults)}, "includeSpamTrash": {"true"}}
	if pageToken != "" {
		q.Set("pageToken", pageToken)
	}
	if err := r.get(ctx, bindingID, "/messages", q, &page, "", maxResponseBytes); err != nil {
		return MessagePage{}, err
	}
	for _, item := range page.Messages {
		if strings.TrimSpace(item.ID) == "" || strings.TrimSpace(item.ThreadID) == "" {
			return MessagePage{}, ErrReadUnavailable
		}
	}
	return page, nil
}

// ListHistory retains the caller's starting cursor across all pages. The
// returned HistoryID is a checkpoint only after the final page has been applied.
func (r Reader) ListHistory(ctx context.Context, bindingID, startHistoryID, pageToken string, maxResults int) (HistoryPage, error) {
	var page HistoryPage
	if strings.TrimSpace(startHistoryID) == "" || len(startHistoryID) > 256 || len(pageToken) > 4096 || maxResults < 1 || maxResults > 500 {
		return page, ErrReadUnavailable
	}
	q := url.Values{"startHistoryId": {startHistoryID}, "maxResults": {strconv.Itoa(maxResults)}}
	if pageToken != "" {
		q.Set("pageToken", pageToken)
	}
	if err := r.get(ctx, bindingID, "/history", q, &page, "history", maxResponseBytes); err != nil {
		return HistoryPage{}, err
	}
	for _, record := range page.History {
		if strings.TrimSpace(record.ID) == "" {
			return HistoryPage{}, ErrReadUnavailable
		}
		for _, changes := range [][]HistoryChange{record.MessagesAdded, record.MessagesDeleted, record.LabelsAdded, record.LabelsRemoved} {
			for _, change := range changes {
				if strings.TrimSpace(change.Message.ID) == "" {
					return HistoryPage{}, ErrReadUnavailable
				}
			}
		}
	}
	if page.NextPageToken == "" && strings.TrimSpace(page.HistoryID) == "" {
		return HistoryPage{}, ErrReadUnavailable
	}
	return page, nil
}

// Profile gives the mailbox history position before a full scan starts; the
// sync engine must replay history from it after the scan before checkpointing.
type Profile struct {
	EmailAddress string `json:"emailAddress"`
	HistoryID    string `json:"historyId"`
}

func (r Reader) GetProfile(ctx context.Context, bindingID string) (Profile, error) {
	var p Profile
	if err := r.get(ctx, bindingID, "/profile", nil, &p, "", maxResponseBytes); err != nil {
		return Profile{}, err
	}
	if strings.TrimSpace(p.EmailAddress) == "" || strings.TrimSpace(p.HistoryID) == "" {
		return Profile{}, ErrReadUnavailable
	}
	return p, nil
}

type MessageHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}
type PartBody struct {
	AttachmentID string `json:"attachmentId"`
	Size         int64  `json:"size"`
	Data         string `json:"data"`
}
type MessagePart struct {
	PartID   string          `json:"partId"`
	MimeType string          `json:"mimeType"`
	Filename string          `json:"filename"`
	Headers  []MessageHeader `json:"headers"`
	Body     PartBody        `json:"body"`
	Parts    []MessagePart   `json:"parts"`
}
type Message struct {
	ID           string       `json:"id"`
	ThreadID     string       `json:"threadId"`
	LabelIDs     []string     `json:"labelIds"`
	Snippet      string       `json:"snippet"`
	HistoryID    string       `json:"historyId"`
	InternalDate string       `json:"internalDate"`
	SizeEstimate int64        `json:"sizeEstimate"`
	Payload      *MessagePart `json:"payload"`
}

// GetMessage returns Gmail's parsed MIME structure. Bodies remain encoded and
// untrusted; attachment IDs are references, not downloaded attachments.
func (r Reader) GetMessage(ctx context.Context, bindingID, messageID string) (Message, error) {
	var message Message
	if !validProviderID(messageID) {
		return message, ErrReadUnavailable
	}
	if err := r.get(ctx, bindingID, "/messages/"+messageID, url.Values{"format": {"full"}}, &message, "message", 32<<20); err != nil {
		return Message{}, err
	}
	if message.ID != messageID || strings.TrimSpace(message.ThreadID) == "" || message.Payload == nil {
		return Message{}, ErrReadUnavailable
	}
	return message, nil
}

// GetAttachment reads at most 20 MiB of untrusted bytes from the fixed Gmail
// attachment endpoint. Callers must authorize both the account and the exact
// captured message part before invoking it and again before exposing bytes.
func (r Reader) GetAttachment(ctx context.Context, bindingID, messageID, attachmentID string) ([]byte, error) {
	if !validProviderID(messageID) || !validProviderID(attachmentID) {
		return nil, ErrReadUnavailable
	}
	var body PartBody
	if err := r.get(ctx, bindingID, "/attachments/"+messageID+"/"+attachmentID, nil, &body, "attachment", 32<<20); err != nil {
		return nil, err
	}
	const maxAttachmentBytes = 20 << 20
	if body.Size < 0 || body.Size > maxAttachmentBytes || len(body.Data) > base64.URLEncoding.EncodedLen(maxAttachmentBytes) {
		return nil, ErrMessageTooLarge
	}
	data, err := base64.RawURLEncoding.DecodeString(body.Data)
	if err != nil {
		data, err = base64.URLEncoding.DecodeString(body.Data)
	}
	if err != nil || int64(len(data)) != body.Size || len(data) > maxAttachmentBytes {
		return nil, ErrReadUnavailable
	}
	return data, nil
}
func validProviderID(id string) bool {
	if len(id) == 0 || len(id) > 256 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func (r Reader) get(ctx context.Context, bindingID, path string, q url.Values, result any, kind string, limit int64) error {
	if r.Gateway == nil || strings.TrimSpace(bindingID) == "" {
		return ErrReadUnavailable
	}
	status, data, err := r.Gateway.Read(ctx, bindingID, path, q, limit)
	if err != nil {
		return ErrReadUnavailable
	}
	if status == http.StatusNotFound && kind == "history" {
		return ErrHistoryExpired
	}
	if status == http.StatusNotFound && (kind == "message" || kind == "attachment") {
		return ErrMessageGone
	}
	if status != http.StatusOK || int64(len(data)) > limit || json.Unmarshal(data, result) != nil {
		return ErrReadUnavailable
	}
	return nil
}
