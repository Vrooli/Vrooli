package main

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"strings"
	"unicode"
)

// An answer can authorize existing items, save a login and authorize that
// exact new item, or acknowledge a human step. Never turn an acknowledgement
// into a permission, even if the caller submits places alongside it.
func loginJob(kind string) bool           { return kind == "new_account" || kind == "missing_login" }
func acknowledgementJob(kind string) bool { return kind == "hands" || kind == "odd" || kind == "money" }

func (p *PasswordManager) validateJob(ctx context.Context, workspace, actor string, in *createAccessRequestInput, places []accessRequestPlace) error {
	if err := in.normalizeKind(); err != nil {
		return err
	}
	if err := in.checkStepFields(); err != nil {
		return err
	}
	if err := in.normalizeMoney(); err != nil {
		return err
	}
	if err := p.validateRefusal(ctx, workspace, actor, in); err != nil {
		return err
	}
	if !loginJob(in.Kind) && !acknowledgementJob(in.Kind) {
		return in.validatePlaces(places)
	}
	if err := p.validateHumanStep(workspace, actor, in, places); err != nil {
		return err
	}
	return in.validateAccount()
}

// Only an owner submits this shape on the decision route. Passwords are
// encrypted before storage and never become part of the job or its receipt.
type jobLoginInput struct {
	LoginNewAccount bool   `json:"login_new_account"`
	VaultID         string `json:"vault_id"`
	LoginPassword   string `json:"login_password"`
}

func (p *PasswordManager) prepareJobLogin(req accessRequest, input jobLoginInput) (vaultRecord, error) {
	if strings.TrimSpace(input.VaultID) == "" {
		return vaultRecord{}, errors.New("choose where to save the login")
	}
	password := input.LoginPassword
	if req.Kind == "new_account" || input.LoginNewAccount {
		if password != "" {
			return vaultRecord{}, errors.New("a new account uses a generated password")
		}
		var err error
		password, err = generatePassword(32, true, true, true, true)
		if err != nil {
			return vaultRecord{}, err
		}
	} else if password == "" {
		return vaultRecord{}, errors.New("enter the existing password")
	}
	return p.prepareItem(req.WorkspaceID, input.VaultID, createItemInput{
		Type: "login", Name: strings.TrimPrefix(req.Origin, "https://"), Username: req.Username, URI: req.Origin,
		Who: itemWhoSomeAgents, ActsForYou: req.SensitiveAction != "", Fields: map[string]string{"password": password},
	})
}

// The lock and duplicate checks share the decision's transaction. A duplicate
// must never silently replace a saved password or grant access to a different item.
func (p *PasswordManager) stageJobLogin(ctx context.Context, tx *sql.Tx, record vaultRecord) error {
	item := record.Meta
	same := func(uri string) bool {
		origin, err := browserTargetOrigin(uri)
		return err == nil && origin == item.URI
	}
	if p.memory {
		return p.checkMemoryLogin(record, same)
	}
	// Serialize saves for the same vault, including concurrent lock requests.
	result, err := tx.ExecContext(ctx, `UPDATE pm_vaults SET status=status WHERE id=$1 AND workspace_id=$2 AND status='unlocked'`, item.VaultID, record.Workspace)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return errVaultLocked
	}
	rows, err := tx.QueryContext(ctx, `SELECT COALESCE(uri,'') FROM pm_items WHERE workspace_id=$1 AND vault_id=$2 AND username=$3 AND trashed=FALSE`, record.Workspace, item.VaultID, item.Username)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var uri string
		if err := rows.Scan(&uri); err != nil {
			return err
		}
		if same(uri) {
			return errItemConflict
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return insertItem(ctx, tx, record)
}

func (in *createAccessRequestInput) normalizeKind() error {
	in.Kind = strings.TrimSpace(in.Kind)
	if in.Kind == "" {
		in.Kind = "job"
		if in.ReplacesID != "" {
			in.Kind = "scope_change"
		}
	}
	switch in.Kind {
	case "job", "scope_change", "tonight", "new_account", "missing_login", "hands", "odd", "money":
	default:
		return errors.New("invalid job kind")
	}
	if (in.Kind == "scope_change") != (in.ReplacesID != "") {
		return errors.New("scope_change requires replaces_id")
	}
	if in.Kind == "tonight" && in.DurationSec <= 0 {
		return errors.New("tonight requires an explicit job deadline")
	}
	return nil
}

func (in createAccessRequestInput) checkStepFields() error {
	switch in.SensitiveAction {
	case "", "send", "delete", "change_password", "money":
	default:
		return errors.New("invalid sensitive action")
	}
	if in.Kind != "money" && in.Proposal != nil || in.Kind != "hands" && in.SessionID != "" {
		return errors.New("unexpected proposal or session")
	}
	return nil
}

func (in *createAccessRequestInput) normalizeMoney() error {
	if in.Kind == "money" {
		if !in.Proposal.valid() {
			return errors.New("money requires a positive decimal amount, currency, purpose, counterparty and transaction reference")
		}
		proposal := *in.Proposal
		in.Proposal = &proposal
		if in.DurationSec > 3600 {
			return errors.New("receipt lifetime cannot exceed one hour")
		}
		if in.SensitiveAction != "" && in.SensitiveAction != "money" {
			return errors.New("invalid money request")
		}
		in.SensitiveAction = "money"
	} else if in.SensitiveAction == "money" {
		return errors.New("payments require a human step")
	}
	return nil
}

func (p *PasswordManager) validateRefusal(ctx context.Context, workspace, actor string, in *createAccessRequestInput) error {
	if in.Kind == "odd" {
		prior, err := p.getAccessRequest(ctx, workspace, in.RefusedID)
		if err != nil || prior.RequestedBy != actor || prior.Status != "denied" {
			return errAccessDenied
		}
	} else if in.RefusedID != "" {
		return errors.New("only a refusal review can name refused_id")
	}
	return nil
}

func (in *createAccessRequestInput) validatePlaces(places []accessRequestPlace) error {
	if in.Origin != "" || in.Username != "" {
		return errors.New("an existing place already names the account and service")
	}
	if len(places) == 0 {
		return errors.New("at least one place is required")
	}
	if err := in.normalizeSensitiveAction(places); err != nil {
		return err
	}
	if in.Rolling && (in.SensitiveAction != "" || in.Kind == "tonight") {
		return errAccessDenied
	}
	return nil
}

func (in *createAccessRequestInput) normalizeSensitiveAction(places []accessRequestPlace) error {
	for _, place := range places {
		operation := strings.TrimSpace(place.Operation)
		if operation == "close_account" && in.SensitiveAction == "" {
			in.SensitiveAction = "delete"
		}
		if operation == "rotate_password" {
			if in.SensitiveAction != "" && in.SensitiveAction != "change_password" {
				return errors.New("password rotation cannot be described as another action")
			}
			in.SensitiveAction = "change_password"
		}
	}
	return nil
}

func (in *createAccessRequestInput) normalizeServiceOrigin() error {
	if in.Origin != "" {
		origin, err := normalizeCredentialOrigin(in.Origin)
		if err != nil || !strings.HasPrefix(origin, "https://") {
			return errors.New("an HTTPS origin without a path is required")
		}
		u, err := url.Parse(origin)
		if err != nil || u.Hostname() == "" || len(u.Host) > 200 {
			return errors.New("invalid service address")
		}
		in.Origin = origin
	}
	return nil
}

func (in *createAccessRequestInput) validateAccount() error {
	in.Username = strings.TrimSpace(in.Username)
	if loginJob(in.Kind) {
		if in.Origin == "" || in.Username == "" || len(in.Username) > 320 || strings.IndexFunc(in.Username, unicode.IsControl) >= 0 {
			return errors.New("the login needs a service origin and username")
		}
	} else if in.Username != "" {
		return errors.New("this human step cannot carry a username")
	}
	if strings.TrimSpace(in.Reason) == "" {
		return errors.New("describe the job in reason")
	}
	return nil
}

func (p *PasswordManager) validateHumanStep(workspace, actor string, in *createAccessRequestInput, places []accessRequestPlace) error {
	if len(places) != 0 || in.GrantID != "" || in.Operation != "" || in.Rolling {
		return errors.New("this job cannot carry places, operations, or prior access")
	}
	if err := in.normalizeServiceOrigin(); err != nil {
		return err
	}
	return p.validateHandoffBinding(workspace, actor, in)
}

func (p *PasswordManager) validateHandoffBinding(workspace, actor string, in *createAccessRequestInput) error {
	if in.SessionID != "" {
		session, err := p.browserSessionFor(workspace, actor, in.SessionID)
		if err != nil || session.Paused || session.Origin != in.Origin {
			return errAccessDenied
		}
	}
	return nil
}

func (p *PasswordManager) checkMemoryLogin(record vaultRecord, same func(string) bool) error {
	item := record.Meta
	vault := p.vaults[item.VaultID]
	if vault.Workspace != record.Workspace || vault.Status != "unlocked" {
		return errVaultLocked
	}
	for _, existing := range p.items {
		m := existing.Meta
		if existing.Workspace == record.Workspace && m.VaultID == item.VaultID && !m.Trashed && m.Username == item.Username && same(m.URI) {
			return errItemConflict
		}
	}
	return nil
}
