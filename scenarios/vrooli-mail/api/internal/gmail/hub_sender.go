package gmail

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/api-core/servicetoken"
	"vrooli-mail/internal/communication"
)

const hubSendSubject = "vrooli-mail-gmail-sender"
const hubSendScope = "integration-hub:mail.send"
const hubSendPath = "/internal/mail/send"

type HubSender struct {
	db      BindingDB
	resolve func(context.Context) (string, error)
	client  *http.Client
	tokens  *servicetoken.Tokens
}

func NewHubSender(db BindingDB, credential servicetoken.CredentialSource, cfg HubGatewayConfig) (*HubSender, error) {
	if db == nil || credential == nil {
		return nil, ErrSendResponse
	}
	resolve := cfg.ResolveURL
	if resolve == nil {
		resolve = func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "integration-hub")
		}
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 55 * time.Second}
	}
	copyClient := *client
	copyClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	tokens := servicetoken.New(servicetoken.Config{Name: "Mail Gmail sender", Credential: credential, Expect: servicetoken.ExpectIdentity(hubSendSubject, hubReadAudience, hubSendScope)}, cfg.TokenOptions...)
	return &HubSender{db: db, resolve: resolve, client: &copyClient, tokens: tokens}, nil
}

// Submit sends one request to Integration Hub after Mail has claimed the
// durable command and rechecked send authority and approval. A failure is
// always uncertain; the caller must not automatically repeat it.
func (g *HubSender) Submit(ctx context.Context, binding, thread string, raw []byte) (communication.ProviderReceipt, error) {
	if database.IsTestMode(ctx) || g == nil || g.db == nil || g.tokens == nil || strings.TrimSpace(binding) == "" || len(binding) > 128 || (thread != "" && !validProviderID(thread)) || len(raw) == 0 || len(raw) > 64<<20 {
		return communication.ProviderReceipt{}, ErrSendResponse
	}
	owner, connection, err := boundMailbox(ctx, g.db, binding)
	if err != nil {
		return communication.ProviderReceipt{}, ErrSendResponse
	}
	ctx = provenance.WithoutCallerIdentity(ctx)
	token, err := g.tokens.Token(ctx)
	if err != nil {
		return communication.ProviderReceipt{}, ErrSendResponse
	}
	base, err := g.resolve(ctx)
	if err != nil {
		return communication.ProviderReceipt{}, ErrSendResponse
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return communication.ProviderReceipt{}, ErrSendResponse
	}
	body, err := json.Marshal(struct {
		Owner      string `json:"owner_subject"`
		Connection string `json:"connection_id"`
		Binding    string `json:"binding_id"`
		Thread     string `json:"thread_id,omitempty"`
		Raw        []byte `json:"raw"`
	}{owner, connection, binding, thread, raw})
	if err != nil {
		return communication.ProviderReceipt{}, ErrSendResponse
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(u.String(), "/")+hubSendPath, bytes.NewReader(body))
	if err != nil {
		return communication.ProviderReceipt{}, ErrSendResponse
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := g.client.Do(req)
	if err != nil || resp == nil || resp.Body == nil {
		return communication.ProviderReceipt{}, ErrSendResponse
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if err != nil || len(data) > 1<<20 || resp.StatusCode != http.StatusOK {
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
