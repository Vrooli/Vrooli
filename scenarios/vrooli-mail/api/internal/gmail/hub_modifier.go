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
)

const hubModifySubject = "vrooli-mail-gmail-modifier"
const hubModifyScope = "integration-hub:mail.modify"
const hubModifyPath = "/api/v1/internal/mail/modify"

// ErrModifyUnavailable also covers an uncertain provider outcome. Callers
// must reconcile from the mailbox before offering another operation.
var ErrModifyUnavailable = errors.New("mail modification unavailable or outcome unknown")

type ModifyReceipt struct {
	MessageID string   `json:"message_id"`
	LabelIDs  []string `json:"label_ids"`
}
type HubModifier struct {
	db        BindingDB
	transport hubTransport
}

func NewHubModifier(db BindingDB, credential servicetoken.CredentialSource, cfg HubGatewayConfig) (*HubModifier, error) {
	if db == nil || credential == nil {
		return nil, ErrModifyUnavailable
	}
	return &HubModifier{db: db, transport: newHubTransport(cfg, credential, "Mail Gmail modifier", hubModifySubject, hubModifyScope, 55*time.Second)}, nil
}

// Modify resolves owner and connection from the local binding, and sends only
// a fixed action to Integration Hub. The caller must authorize the human or
// delegated actor and recheck the account binding before invoking it.
func (g *HubModifier) Modify(ctx context.Context, binding, messageID, action string) (ModifyReceipt, error) {
	if database.IsTestMode(ctx) || g == nil || g.db == nil || !g.transport.ready() || strings.TrimSpace(binding) == "" || len(binding) > 128 || !validProviderID(messageID) || !validModifyAction(action) {
		return ModifyReceipt{}, ErrModifyUnavailable
	}
	owner, connection, err := boundMailbox(ctx, g.db, binding)
	if err != nil {
		return ModifyReceipt{}, ErrModifyUnavailable
	}
	resp, err := g.transport.post(ctx, hubModifyPath, struct {
		Owner      string `json:"owner_subject"`
		Connection string `json:"connection_id"`
		Binding    string `json:"binding_id"`
		MessageID  string `json:"message_id"`
		Action     string `json:"action"`
	}{owner, connection, binding, messageID, action})
	if err != nil || resp == nil || resp.Body == nil {
		return ModifyReceipt{}, ErrModifyUnavailable
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil || len(data) > maxResponseBytes || resp.StatusCode != http.StatusOK {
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
