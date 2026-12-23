package gmail

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/servicetoken"
	"vrooli-mail/internal/communication"
)

const hubSendSubject = "vrooli-mail-gmail-sender"
const hubSendScope = "integration-hub:mail.send"
const hubSendPath = "/api/v1/internal/mail/send"

type HubSender struct {
	db        BindingDB
	transport hubTransport
}

func NewHubSender(db BindingDB, credential servicetoken.CredentialSource, cfg HubGatewayConfig) (*HubSender, error) {
	if db == nil || credential == nil {
		return nil, ErrSendResponse
	}
	return &HubSender{db: db, transport: newHubTransport(cfg, credential, "Mail Gmail sender", hubSendSubject, hubSendScope, 55*time.Second)}, nil
}

// Submit sends one request to Integration Hub after Mail has claimed the
// durable command and rechecked send authority and approval. A failure is
// always uncertain; the caller must not automatically repeat it.
func (g *HubSender) Submit(ctx context.Context, binding, thread string, raw []byte) (communication.ProviderReceipt, error) {
	if database.IsTestMode(ctx) || g == nil || g.db == nil || !g.transport.ready() || strings.TrimSpace(binding) == "" || len(binding) > 128 || (thread != "" && !validProviderID(thread)) || len(raw) == 0 || len(raw) > 64<<20 {
		return communication.ProviderReceipt{}, ErrSendResponse
	}
	owner, connection, err := boundMailbox(ctx, g.db, binding)
	if err != nil {
		return communication.ProviderReceipt{}, ErrSendResponse
	}
	resp, err := g.transport.post(ctx, hubSendPath, struct {
		Owner      string `json:"owner_subject"`
		Connection string `json:"connection_id"`
		Binding    string `json:"binding_id"`
		Thread     string `json:"thread_id,omitempty"`
		Raw        []byte `json:"raw"`
	}{owner, connection, binding, thread, raw})
	if err != nil || resp == nil || resp.Body == nil {
		if errors.Is(err, errHubNotDispatched) {
			return communication.ProviderReceipt{}, communication.ErrProviderNotDispatched
		}
		return communication.ProviderReceipt{}, ErrSendResponse
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil || len(data) > maxResponseBytes || resp.StatusCode != http.StatusOK {
		return communication.ProviderReceipt{}, ErrSendResponse
	}
	var receipt struct {
		MessageID string `json:"message_id"`
		ThreadID  string `json:"thread_id"`
	}
	if json.Unmarshal(data, &receipt) != nil || !validProviderID(receipt.MessageID) || !validProviderID(receipt.ThreadID) || (thread != "" && receipt.ThreadID != thread) {
		return communication.ProviderReceipt{}, ErrSendResponse
	}
	return communication.ProviderReceipt{MessageID: receipt.MessageID, ThreadID: receipt.ThreadID}, nil
}
