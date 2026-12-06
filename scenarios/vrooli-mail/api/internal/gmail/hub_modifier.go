package gmail

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/api-core/servicetoken"
)

const hubModifySubject = "vrooli-mail-gmail-modifier"
const hubModifyScope = "integration-hub:mail.modify"
const hubModifyPath = "/internal/mail/modify"

// ErrModifyUnavailable also covers an uncertain provider outcome. Callers
// must reconcile from the mailbox before offering another operation.
var ErrModifyUnavailable = errors.New("mail modification unavailable or outcome unknown")

type ModifyReceipt struct {
	MessageID string   `json:"message_id"`
	LabelIDs  []string `json:"label_ids"`
}
type HubModifier struct {
	db      BindingDB
	resolve func(context.Context) (string, error)
	client  *http.Client
	tokens  *servicetoken.Tokens
}

func NewHubModifier(db BindingDB, credential servicetoken.CredentialSource, cfg HubGatewayConfig) (*HubModifier, error) {
	if db == nil || credential == nil {
		return nil, ErrModifyUnavailable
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
	tokens := servicetoken.New(servicetoken.Config{Name: "Mail Gmail modifier", Credential: credential, Expect: servicetoken.ExpectIdentity(hubModifySubject, hubReadAudience, hubModifyScope)}, cfg.TokenOptions...)
	return &HubModifier{db: db, resolve: resolve, client: &copyClient, tokens: tokens}, nil
}

// Modify resolves owner and connection from the local binding, and sends only
// a fixed action to Integration Hub. The caller must authorize the human or
// delegated actor and recheck the account binding before invoking it.
func (g *HubModifier) Modify(ctx context.Context, binding, messageID, action string) (ModifyReceipt, error) {
	if database.IsTestMode(ctx) || g == nil || g.db == nil || g.tokens == nil || strings.TrimSpace(binding) == "" || len(binding) > 128 || !validProviderID(messageID) || !validModifyAction(action) {
		return ModifyReceipt{}, ErrModifyUnavailable
	}
	owner, connection, err := boundMailbox(ctx, g.db, binding)
	if err != nil {
		return ModifyReceipt{}, ErrModifyUnavailable
	}
	ctx = provenance.WithoutCallerIdentity(ctx)
	token, err := g.tokens.Token(ctx)
	if err != nil {
		return ModifyReceipt{}, ErrModifyUnavailable
	}
	base, err := g.resolve(ctx)
	if err != nil {
		return ModifyReceipt{}, ErrModifyUnavailable
	}
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return ModifyReceipt{}, ErrModifyUnavailable
	}
	body, err := json.Marshal(struct {
		Owner      string `json:"owner_subject"`
		Connection string `json:"connection_id"`
		Binding    string `json:"binding_id"`
		MessageID  string `json:"message_id"`
		Action     string `json:"action"`
	}{owner, connection, binding, messageID, action})
	if err != nil {
		return ModifyReceipt{}, ErrModifyUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(u.String(), "/")+hubModifyPath, bytes.NewReader(body))
	if err != nil {
		return ModifyReceipt{}, ErrModifyUnavailable
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := g.client.Do(req)
	if err != nil || resp == nil || resp.Body == nil {
		return ModifyReceipt{}, ErrModifyUnavailable
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if err != nil || len(data) > 1<<20 || resp.StatusCode != http.StatusOK {
		return ModifyReceipt{}, ErrModifyUnavailable
	}
	var receipt ModifyReceipt
	if json.Unmarshal(data, &receipt) != nil || receipt.MessageID != messageID || receipt.LabelIDs == nil || len(receipt.LabelIDs) > 1000 {
		return ModifyReceipt{}, ErrModifyUnavailable
	}
	for _, label := range receipt.LabelIDs {
		if !validProviderID(label) {
			return ModifyReceipt{}, ErrModifyUnavailable
		}
	}
	return receipt, nil
}
func validModifyAction(action string) bool {
	switch action {
	case "archive", "unarchive", "mark_read", "mark_unread", "star", "unstar":
		return true
	}
	return false
}
