package gmail

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/servicetoken"
)

const hubReadSubject = "vrooli-mail-gmail-reader"
const hubReadAudience = "scenario-authenticator:integration-hub"
const hubReadScope = "integration-hub:mail.read"
const hubReadPath = "/api/v1/internal/mail/read"

type BindingDB interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}
type HubGatewayConfig struct {
	ResolveURL   func(context.Context) (string, error)
	HTTPClient   *http.Client
	TokenOptions []servicetoken.Option
}
type HubGateway struct {
	db        BindingDB
	transport hubTransport
}

func NewHubGateway(db BindingDB, credential servicetoken.CredentialSource, cfg HubGatewayConfig) (*HubGateway, error) {
	if db == nil || credential == nil {
		return nil, ErrReadUnavailable
	}
	return &HubGateway{db: db, transport: newHubTransport(cfg, credential, "Mail Gmail reader", hubReadSubject, hubReadScope, 40*time.Second)}, nil
}

type hubReadRequest struct {
	Owner        string `json:"owner_subject"`
	Connection   string `json:"connection_id"`
	Binding      string `json:"binding_id"`
	Operation    string `json:"operation"`
	MessageID    string `json:"message_id,omitempty"`
	AttachmentID string `json:"attachment_id,omitempty"`
	RFCMessageID string `json:"rfc_message_id,omitempty"`
	PageToken    string `json:"page_token,omitempty"`
	HistoryID    string `json:"history_id,omitempty"`
	MaxResults   int    `json:"max_results,omitempty"`
}

// Read derives the exact owner and connection from local binding evidence and
// sends only typed fixed operations to Integration Hub, never a provider URL.
// Hub's Google broker has no paired test credential store, so test-routed calls
// fail closed instead of reaching an owner's real provider account.
func (g *HubGateway) Read(ctx context.Context, binding, path string, q url.Values, limit int64) (int, []byte, error) {
	if database.IsTestMode(ctx) || g == nil || g.db == nil || !g.transport.ready() || strings.TrimSpace(binding) == "" || len(binding) > 128 || limit < 1 || limit > 32<<20 {
		return 0, nil, ErrReadUnavailable
	}
	input := hubReadRequest{Binding: binding}
	switch {
	case path == "/profile":
		input.Operation = "profile"
	case path == "/sent-lookup":
		input.Operation = "sent_lookup"
		input.RFCMessageID = q.Get("rfcMessageId")
		input.PageToken = q.Get("pageToken")
		input.MaxResults, _ = strconv.Atoi(q.Get("maxResults"))
	case strings.HasPrefix(path, "/raw/") && validProviderID(strings.TrimPrefix(path, "/raw/")):
		input.Operation = "message_raw"
		input.MessageID = strings.TrimPrefix(path, "/raw/")
	case path == "/messages":
		input.Operation = "messages"
		input.PageToken = q.Get("pageToken")
		input.MaxResults, _ = strconv.Atoi(q.Get("maxResults"))
	case path == "/history":
		input.Operation = "history"
		input.PageToken = q.Get("pageToken")
		input.HistoryID = q.Get("startHistoryId")
		input.MaxResults, _ = strconv.Atoi(q.Get("maxResults"))
	case strings.HasPrefix(path, "/attachments/"):
		parts := strings.Split(strings.TrimPrefix(path, "/attachments/"), "/")
		if len(parts) != 2 || !validProviderID(parts[0]) || !validProviderID(parts[1]) {
			return 0, nil, ErrReadUnavailable
		}
		input.Operation, input.MessageID, input.AttachmentID = "attachment", parts[0], parts[1]
	case strings.HasPrefix(path, "/messages/") && validProviderID(strings.TrimPrefix(path, "/messages/")):
		input.Operation = "message"
		input.MessageID = strings.TrimPrefix(path, "/messages/")
	default:
		return 0, nil, ErrReadUnavailable
	}
	owner, connection, err := boundMailbox(ctx, g.db, binding)
	if err != nil {
		return 0, nil, ErrReadUnavailable
	}
	input.Owner, input.Connection = owner, connection
	resp, err := g.transport.post(ctx, hubReadPath, input)
	if err != nil || resp == nil || resp.Body == nil {
		return 0, nil, ErrReadUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return resp.StatusCode, nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return 0, nil, ErrReadUnavailable
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return 0, nil, ErrReadUnavailable
	}
	return resp.StatusCode, data, nil
}
