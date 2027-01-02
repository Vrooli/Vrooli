package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type keyAdapter struct {
	Workspace string `json:"workspace"`
	Vault     string `json:"vault"`
	Item      string `json:"item_id"`
	Account   string `json:"account"`
	Origin    string `json:"origin"`
	Issue     string `json:"issue_path"`
	Inspect   string `json:"inspect_path"`
}

func keyAdapterFor(workspace string, item VaultItem) (keyAdapter, bool) {
	a, ok := selectAdapter(os.Getenv("SECRETS_MANAGER_KEY_ADAPTER"), func(a keyAdapter) bool {
		return a.Workspace == workspace && a.Vault == item.VaultID && a.Item == item.ID
	})
	origin, err := normalizeCredentialOrigin(item.URI)
	if err != nil || !strings.HasPrefix(origin, "https://") || !providerEligible(item) ||
		!ok || a.Origin != origin || a.Account != item.Username || !a.validPaths() {
		return keyAdapter{}, false
	}
	return a, true
}

type providerInput struct {
	Action     string `json:"action"`
	Revision   int    `json:"revision"`
	Passphrase string `json:"passphrase"`
}

type providerReceipt struct {
	Available bool   `json:"available"`
	Origin    string `json:"origin,omitempty"`
	Account   string `json:"account,omitempty"`
	Action    string `json:"action,omitempty"`
	Status    string `json:"status"`
	Revision  int    `json:"revision"`
	ID        string `json:"receipt_id,omitempty"`
	Item      string `json:"item_id,omitempty"`
}

func (h *passwordManagerHandlers) keyProvider(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if err := h.authorizeVault(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireApprover(r); err != nil {
		writeVaultError(w, err)
		return
	}
	var input providerInput
	if r.Method == http.MethodPost {
		if err := decodeJSON(r, &input); err != nil {
			writeVaultError(w, err)
			return
		}
		if input.Action != "replace" && input.Action != "read_only" || input.Revision < 1 {
			writeVaultError(w, errors.New("invalid key action or revision"))
			return
		}
		if !authorizationPolicy.Current().Open() {
			if err := h.manager.verifyActionProof(r, input.Passphrase); err != nil {
				writeVaultError(w, err)
				return
			}
		}
	}
	workspace, actor := requestIdentity(r)
	vars := mux.Vars(r)
	receipt, err := h.manager.providerOperation(r.Context(), workspace, actor, vars["vault"], vars["id"], input)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	if input.Action != "" && receipt.Status == "pending" {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "provider_unconfirmed", "receipt_id": receipt.ID, "message": "Could not verify the new key. The saved key is unchanged. Retry this revision."})
		return
	}
	writeJSON(w, http.StatusOK, receipt)
}

type keyInspection struct {
	Account string   `json:"account"`
	Active  bool     `json:"active"`
	Scopes  []string `json:"scopes"`
}

// Only send credentials to fixed endpoints. Never forward an upstream body,
// header or transport error to the caller or the audit log.
func (a keyAdapter) exchange(ctx context.Context, transport http.RoundTripper, old, action, receipt string) string {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if transport == nil {
		transport = &http.Transport{DisableKeepAlives: true}
	}
	client := http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	call := providerCall{ctx, &client, a.Origin, receipt}
	var current keyInspection
	if !call.send(old, a.Inspect, nil, &current) || !current.Active || current.Account != a.Account || len(current.Scopes) == 0 {
		return ""
	}
	scopes := current.Scopes
	slices.Sort(scopes)
	if scopes[0] == "" {
		return ""
	}
	if action == "read_only" {
		scopes = []string{"read"}
	}
	return a.issueVerified(call, old, scopes)
}

type providerCall struct {
	ctx             context.Context
	client          *http.Client
	origin, receipt string
}

func (c providerCall) send(token, path string, body, out any) bool {
	method := http.MethodGet
	var reader io.Reader
	if body != nil {
		method = http.MethodPost
		payload, _ := json.Marshal(body)
		reader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(c.ctx, method, c.origin+path, reader)
	if err != nil || token == "" || strings.ContainsAny(token, " \t\r\n") {
		return false
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Cache-Control", "no-store")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", c.receipt)
	}
	res, err := c.client.Do(req)
	if err != nil {
		return false
	}
	return decodeProviderResponse(res, out)
}

func decodeProviderResponse(res *http.Response, out any) bool {
	defer res.Body.Close()
	if res.StatusCode != 200 && res.StatusCode != 201 {
		return false
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 16385))
	if err != nil || len(b) > 16384 {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	return d.Decode(out) == nil && d.Decode(new(any)) == io.EOF
}

func (a keyAdapter) issueVerified(call providerCall, old string, scopes []string) string {
	var next keyInspection
	var issue struct {
		Token string `json:"token"`
	}
	if !call.send(old, a.Issue, map[string]any{"account": a.Account, "scopes": scopes}, &issue) || issue.Token == old || !call.send(issue.Token, a.Inspect, nil, &next) || !next.Active || next.Account != a.Account {
		return ""
	}
	slices.Sort(next.Scopes)
	if !slices.Equal(scopes, next.Scopes) {
		return ""
	}
	return issue.Token
}

func (p *PasswordManager) providerOperation(ctx context.Context, workspace, actor, vault, id string, in providerInput) (providerReceipt, error) {
	p.rotationMu.Lock()
	defer p.rotationMu.Unlock()
	var out providerReceipt
	if err := p.checkVaultRead(ctx, workspace, vault); err != nil {
		return out, err
	}
	record, err := p.loadItemRecord(ctx, workspace, vault, id)
	if err != nil {
		return out, err
	}
	item := record.Meta
	a, ok := keyAdapterFor(workspace, item)
	out.Revision = item.Revision
	if !ok || p.memory {
		out.Status = "unavailable"
		if in.Action != "" {
			return out, errAccessDenied
		}
		return out, nil
	}
	out.Available = true
	out.Account = a.Account
	out.Origin = a.Origin
	out.Status = "idle"
	if in.Action == "" {
		err = p.db.QueryRowContext(ctx, `SELECT receipt_id,action,status,result_id FROM pm_provider_receipts WHERE source_id=$1 ORDER BY revision DESC,created_at DESC,action DESC LIMIT 1`, id).Scan(&out.ID, &out.Action, &out.Status, &out.Item)
		if errors.Is(err, sql.ErrNoRows) {
			err = nil
		}
		return out, err
	}
	return p.executeProvider(ctx, actor, record, a, in, out)
}

func (p *PasswordManager) executeProvider(ctx context.Context, actor string, record vaultRecord, a keyAdapter, in providerInput, out providerReceipt) (providerReceipt, error) {
	item := record.Meta
	id, vault, workspace := item.ID, item.VaultID, record.Workspace
	err := p.reserveProvider(ctx, item, in, &out)
	if err != nil || out.Status != "pending" {
		return out, err
	}
	fields, err := p.decrypt(vault, id, record.Ciphertext)
	if err != nil || fields["token"] == "" {
		return out, errAccessDenied
	}
	audit := func() {
		p.recordAudit(ctx, auditEvent{WorkspaceID: workspace, ActorID: actor, ItemID: id, Action: "provider." + in.Action, CorrelationID: out.ID, Outcome: out.Status, Destination: a.Origin})
	}
	candidate := a.exchange(ctx, p.providerTransport, fields["token"], in.Action, out.ID)
	if candidate == "" {
		audit()
		return out, nil
	}
	fields["token"] = candidate
	if err := p.commitProviderKey(ctx, actor, record, fields, &out); err != nil {
		return out, err
	}
	audit()
	return out, nil
}

// Commit item and receipt together. If the vault was locked or someone edited
// the source during verification, leave the original untouched.
func (p *PasswordManager) commitProviderKey(ctx context.Context, actor string, record vaultRecord, fields map[string]string, out *providerReceipt) error {
	item := record.Meta
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `UPDATE pm_items SET version=version WHERE id=$1 AND version=$2 AND trashed=FALSE AND workspace_id=$3 AND vault_id=$4 AND EXISTS(SELECT 1 FROM pm_vaults WHERE id=$4 AND workspace_id=$3 AND status='unlocked')`, item.ID, item.Revision, record.Workspace, item.VaultID)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count != 1 {
		return errItemConflict
	}
	status, id := "replaced", item.ID
	if out.Action == "read_only" {
		name := []rune(item.Name)
		name = name[:min(len(name), 185)]
		child, err := p.prepareItem(record.Workspace, item.VaultID, createItemInput{Type: item.Type, Name: string(name) + " (read only)", Username: item.Username, URI: item.URI, Folder: item.Folder, Who: itemWhoOnlyMe, Fields: map[string]string{"token": fields["token"]}})
		if err != nil {
			return err
		}
		status, id = "issued", child.Meta.ID
		if err = insertItem(ctx, tx, child); err != nil {
			return err
		}
	} else {
		if err := validateItemInput(item.Type, item.Name, fields); err != nil {
			return err
		}
		sealed, err := p.encrypt(item.VaultID, item.ID, fields)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO pm_item_history(id,item_id,version,encrypted_payload,changed_by) VALUES($1,$2,$3,$4,$5)`, uuid.NewString(), item.ID, item.Revision, record.Ciphertext, actor); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE pm_items SET version=version+1,encrypted_payload=$1,updated_at=CURRENT_TIMESTAMP,password_changed_at=CURRENT_TIMESTAMP WHERE id=$2`, sealed, item.ID); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `DELETE FROM pm_item_history WHERE item_id=$1 AND id NOT IN (SELECT id FROM pm_item_history WHERE item_id=$1 ORDER BY version DESC LIMIT 20)`, id); err != nil {
			return err
		}
	}
	result, err = tx.ExecContext(ctx, `UPDATE pm_provider_receipts SET result_id=$1,status=$2 WHERE receipt_id=$3 AND status='pending'`, id, status, out.ID)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count != 1 {
		return errItemConflict
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	out.Status, out.Item = status, id
	if status == "replaced" {
		out.Revision++
	}
	return nil
}

func (a keyAdapter) validPaths() bool {
	return formPath.MatchString(a.Issue) && formPath.MatchString(a.Inspect) && a.Issue != a.Inspect
}

func providerEligible(item VaultItem) bool {
	return !item.Trashed && item.Type == "api_credential" && item.ID != "" && strings.TrimSpace(item.Username) != ""
}

func (p *PasswordManager) reserveProvider(ctx context.Context, item VaultItem, in providerInput, out *providerReceipt) error {
	id := item.ID
	var err error
	out.Action = in.Action
	// Reserve one stable upstream request ID before a possibly ambiguous timeout.
	if in.Revision == item.Revision {
		_, err = p.db.ExecContext(ctx, `INSERT INTO pm_provider_receipts(source_id,revision,action,receipt_id,status) VALUES($1,$2,$3,$4,'pending') ON CONFLICT(source_id,revision,action) DO NOTHING`, id, in.Revision, in.Action, uuid.NewString())
		if err != nil {
			return err
		}
	}
	err = p.db.QueryRowContext(ctx, `SELECT receipt_id,status,result_id FROM pm_provider_receipts WHERE source_id=$1 AND revision=$2 AND action=$3`, id, in.Revision, in.Action).Scan(&out.ID, &out.Status, &out.Item)
	if errors.Is(err, sql.ErrNoRows) {
		return errItemConflict
	}
	if err != nil || out.Status != "pending" {
		return err
	}
	if in.Revision != item.Revision {
		return errItemConflict
	}
	return nil
}
