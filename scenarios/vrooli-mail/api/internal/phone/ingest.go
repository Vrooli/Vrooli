package phone

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"
)

// IngestRequest is the normalized shape of an inbound forwarder post. iOS
// Shortcuts and Android forwarders both map onto it; the raw request body is
// decoded by the transport and never trusted for anything but these fields.
type IngestRequest struct {
	AccountID  string `json:"account_id"`
	Platform   string `json:"platform"`
	Source     string `json:"source"`
	Sender     string `json:"sender"`
	ReceivedAt string `json:"received_at"`
	Body       string `json:"body"`
	MessageID  string `json:"message_id"`
}

var (
	ErrIngestUnauthorized = errors.New("phone ingest unauthorized")
	ErrIngestInvalid      = errors.New("phone ingest payload invalid")
)

// IngestAuthorizer decides whether one inbound post may be stored. The
// default is a shared bearer token; a scenario authenticator principal with
// the phone-ingest capability is accepted as well.
type IngestAuthorizer interface {
	Authorize(ctx context.Context, token string) error
}

// BearerAuthorizer accepts an exact shared token. A blank configured token
// denies every request, so an unconfigured channel never accepts webhooks.
type BearerAuthorizer struct{ Token string }

func (a BearerAuthorizer) Authorize(_ context.Context, token string) error {
	if strings.TrimSpace(a.Token) == "" || strings.TrimSpace(token) == "" {
		return ErrIngestUnauthorized
	}
	if subtle.ConstantTimeCompare([]byte(a.Token), []byte(token)) != 1 {
		return ErrIngestUnauthorized
	}
	return nil
}

// AuthorizeFunc adapts a function to IngestAuthorizer.
type AuthorizeFunc func(context.Context, string) error

func (f AuthorizeFunc) Authorize(ctx context.Context, token string) error { return f(ctx, token) }

// IngestService stores authorized inbound messages, resolving the target
// account from the request.
type IngestService struct {
	Accounts Repository
	Messages MessageStore
	Auth     IngestAuthorizer
	Now      func() time.Time
}

func (s IngestService) now() time.Time {
	if s.Now == nil {
		return time.Now()
	}
	return s.Now()
}

// Ingest authorizes and stores one normalized inbound message. It never stores
// a verification code as a credential: the body is captured text only, and the
// code is extracted on demand by PhoneCodeService.
func (s IngestService) Ingest(ctx context.Context, token string, req IngestRequest) (Message, error) {
	if s.Auth == nil {
		return Message{}, ErrIngestUnauthorized
	}
	if err := s.Auth.Authorize(ctx, token); err != nil {
		return Message{}, ErrIngestUnauthorized
	}
	msg, err := s.normalize(ctx, req)
	if err != nil {
		return Message{}, err
	}
	if err := s.Messages.Ingest(ctx, msg); err != nil {
		return Message{}, err
	}
	return msg, nil
}

func (s IngestService) normalize(ctx context.Context, req IngestRequest) (Message, error) {
	accountID := strings.TrimSpace(req.AccountID)
	if accountID == "" {
		// Fall back to the single registered account so a forwarder need not
		// know the local account id.
		all, err := s.Accounts.List(ctx)
		if err != nil {
			return Message{}, err
		}
		if len(all) != 1 {
			return Message{}, ErrIngestInvalid
		}
		accountID = all[0].ID
	}
	if _, err := s.Accounts.Get(ctx, accountID); err != nil {
		return Message{}, ErrIngestInvalid
	}
	sender := strings.TrimSpace(req.Sender)
	body := strings.TrimSpace(req.Body)
	if sender == "" || body == "" {
		return Message{}, ErrIngestInvalid
	}
	received := parseReceivedAt(req.ReceivedAt, s.now())
	messageID := strings.TrimSpace(req.MessageID)
	if messageID == "" {
		sum := sha256.Sum256([]byte(sender + "\x00" + req.ReceivedAt + "\x00" + body))
		messageID = "ingest:" + hex.EncodeToString(sum[:16])
	}
	source := strings.TrimSpace(req.Source)
	if source == "" {
		source = defaultSource(req.Platform)
	}
	return Message{
		AccountID:      accountID,
		MessageID:      messageID,
		Source:         source,
		Sender:         sender,
		ReceivedUnixMS: received,
		Body:           body,
		Platform:       NormalizePlatform(req.Platform),
	}, nil
}

func defaultSource(platform string) string {
	switch NormalizePlatform(platform) {
	case PlatformIOS:
		return SourceWebhookIOS
	case PlatformAndroid:
		return SourceWebhookAndroid
	default:
		return SourceReader
	}
}

// parseReceivedAt accepts an RFC3339 timestamp or Unix seconds; an empty or
// unparseable value falls back to the ingest time so a message is never lost.
func parseReceivedAt(raw string, fallback time.Time) int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback.UnixMilli()
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.UnixMilli()
	}
	if secs, err := strconv.ParseInt(raw, 10, 64); err == nil && secs > 0 {
		return secs * 1000
	}
	return fallback.UnixMilli()
}
