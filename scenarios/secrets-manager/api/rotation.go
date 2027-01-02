package main

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/protectedbrowser"
)

type rotationInput struct {
	Action     string `json:"action"`
	Revision   int    `json:"revision"`
	Password   string `json:"password"`
	Code       string `json:"code"`
	Passphrase string `json:"passphrase"`
}
type rotationReceipt struct {
	Available bool   `json:"available"`
	Revision  int    `json:"revision"`
	Status    string `json:"status"`
	ID        string `json:"receipt_id,omitempty"`
}

type passwordRotation struct {
	accountSession
	receipt  rotationReceipt
	stagedAt int
	sealed   string
}

func (p *PasswordManager) rotate(ctx context.Context, workspace, actor, vault, id string, input rotationInput, grant *grantRecord) (rotationReceipt, error) {
	p.rotationMu.Lock()
	defer p.rotationMu.Unlock()
	session, err := p.accountSession(ctx, workspace, vault, id, actor, "rotate_password", grant)
	if err != nil {
		return rotationReceipt{}, err
	}
	r := passwordRotation{accountSession: session}
	err = r.execute(ctx, input)
	return r.receipt, err
}

func (r *passwordRotation) execute(ctx context.Context, input rotationInput) error {
	item := r.record.Meta
	r.receipt = rotationReceipt{Available: r.adapter.supports(r.operation) && !r.manager.memory, Status: "idle", Revision: item.Revision}
	if !r.receipt.Available {
		r.receipt.Status = "unavailable"
		if input.Action != "" {
			return errCredentialExecutorUnsupported
		}
		return nil
	}
	if err := r.load(ctx, &input); err != nil {
		return err
	}
	if input.Action == "" {
		return nil
	}
	if input.Revision != item.Revision {
		return errItemConflict
	}
	fields, err := r.credentials()
	if err != nil {
		return err
	}
	return r.advance(ctx, input, fields)
}

func (r *passwordRotation) load(ctx context.Context, input *rotationInput) error {
	item := r.record.Meta
	if r.grant != nil {
		shared, err := r.manager.jobItem(ctx, r.record.Workspace, item.ID)
		if err != nil || shared.Who == itemWhoOnlyMe || r.grant.Target != r.adapter.Origin {
			return errAccessDenied
		}
		input.Revision = item.Revision
	}
	err := r.manager.db.QueryRowContext(ctx, `SELECT receipt_id,revision,status,encrypted_candidate FROM pm_password_rotations WHERE item_id=$1`, item.ID).Scan(&r.receipt.ID, &r.stagedAt, &r.receipt.Status, &r.sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return err
}

func (r *passwordRotation) log(ctx context.Context, status string) {
	r.receipt.Status = status
	r.audit(ctx, "password.rotation", r.receipt)
}

func (r *passwordRotation) advance(ctx context.Context, input rotationInput, fields map[string]string) error {
	if input.Action == "stage" {
		if err := r.stage(ctx, input.Password, fields["password"]); err != nil {
			return err
		}
		if r.grant == nil {
			return nil
		}
		input.Action = "verify"
	}
	if r.receipt.ID == "" {
		return errItemConflict
	}
	candidate, err := r.manager.decrypt(r.record.Meta.VaultID, "rotation/"+r.receipt.ID, r.sealed)
	if err != nil {
		return err
	}
	if input.Action == "cancel" && r.receipt.Status != "unconfirmed" {
		return r.cancel(ctx)
	}
	if r.adapter.RequiresCode && input.Code == "" {
		return r.awaitCode(ctx)
	}
	return r.verify(ctx, input, fields, candidate["password"])
}

func replacementPassword(next, old string) (string, error) {
	if next == "" {
		var err error
		next, err = generatePassword(32, true, true, true, true)
		if err != nil {
			return "", err
		}
	}
	if next == old || len(next) < 8 || len(next) > 512 {
		return "", errors.New("invalid replacement password")
	}
	return next, nil
}

func (r *passwordRotation) stage(ctx context.Context, next, old string) error {
	if r.receipt.ID != "" {
		return errItemConflict
	}
	if r.grant != nil {
		if err := r.manager.consumeGrantUse(ctx, r.record.Workspace, r.grant.ID); err != nil {
			return errAccessDenied
		}
	}
	candidate, err := replacementPassword(next, old)
	if err != nil {
		return err
	}
	item := r.record.Meta
	r.receipt.ID = uuid.NewString()
	r.sealed, err = r.manager.encrypt(item.VaultID, "rotation/"+r.receipt.ID, map[string]string{"password": candidate})
	if err != nil {
		return err
	}
	r.stagedAt = item.Revision
	result, err := r.manager.db.ExecContext(ctx, `INSERT INTO pm_password_rotations(item_id,receipt_id,revision,status,encrypted_candidate) SELECT id,$1,version,'staged',$2 FROM pm_items WHERE id=$3 AND version=$4 AND trashed=FALSE ON CONFLICT(item_id) DO NOTHING`, r.receipt.ID, r.sealed, item.ID, item.Revision)
	if err := requireRotationWrite(result, err); err != nil {
		return err
	}
	r.log(ctx, "staged")
	return nil
}

func requireRotationWrite(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return errItemConflict
	}
	return nil
}

func (r *passwordRotation) awaitCode(ctx context.Context) error {
	if r.receipt.Status != "staged" {
		return nil
	}
	if _, err := r.manager.db.ExecContext(ctx, `UPDATE pm_password_rotations SET status='needs_code' WHERE receipt_id=$1 AND status='staged'`, r.receipt.ID); err != nil {
		return err
	}
	r.log(ctx, "needs_code")
	return nil
}

func (r *passwordRotation) verify(ctx context.Context, input rotationInput, fields map[string]string, candidate string) error {
	if err := r.connect(); err != nil {
		return err
	}
	if input.Action == "cancel" {
		return r.rollback(ctx, fields["password"], candidate, input.Code)
	}
	if r.receipt.Status != "unconfirmed" {
		// Commit uncertainty before dispatch so a crash resumes with a fresh sign-in.
		result, err := r.manager.db.ExecContext(ctx, `UPDATE pm_password_rotations SET status='unconfirmed' WHERE receipt_id=$1 AND status=$2`, r.receipt.ID, r.receipt.Status)
		if err := requireRotationWrite(result, err); err != nil {
			return err
		}
		r.submit(ctx, "rotate_password", fields["password"], candidate, input.Code)
	}
	if !r.submit(ctx, "login", candidate, "", input.Code) {
		r.log(ctx, "unconfirmed")
		return nil
	}
	fields["password"] = candidate
	item := r.record.Meta
	updated, err := r.manager.updateItem(ctx, r.record.Workspace, item.VaultID, r.actor, item.ID, item.Revision, createItemInput{rotationReceipt: r.receipt.ID, rotationRevision: r.stagedAt, Type: item.Type, Name: item.Name, Username: item.Username, URI: item.URI, Folder: item.Folder, Favorite: item.Favorite, Tags: item.Tags, Fields: fields})
	if err != nil {
		return err
	}
	r.receipt.Revision = updated.Revision
	r.log(ctx, "verified")
	return nil
}

func (r *passwordRotation) rollback(ctx context.Context, old, candidate, code string) error {
	// Retain both secrets until an independent login with the original works.
	if !r.submit(ctx, "login", old, "", code) {
		r.submit(ctx, "rotate_password", candidate, old, code)
		if !r.submit(ctx, "login", old, "", code) {
			r.log(ctx, "unconfirmed")
			return nil
		}
	}
	return r.cancel(ctx)
}

func (r *passwordRotation) cancel(ctx context.Context) error {
	result, err := r.manager.db.ExecContext(ctx, `DELETE FROM pm_password_rotations WHERE item_id=$1 AND receipt_id=$2 AND status=$3`, r.record.Meta.ID, r.receipt.ID, r.receipt.Status)
	if err := requireRotationWrite(result, err); err != nil {
		return err
	}
	r.log(ctx, "rolled_back")
	return nil
}

func runAccountForm(ctx context.Context, executor trustedBrowserExecutor, origin string, form accountForm, username, password, next, code string) bool {
	session := browserSession{ID: uuid.NewString(), Account: username, Origin: origin, Expires: time.Now().Add(time.Minute), SubmitSelector: form.Submit, SuccessSelector: form.Success, Exposure: browserExposureProtected}
	selectors := map[string]string{"username": form.Username, "password": form.Password}
	fields := map[string]string{"username": username, "password": password}
	if next != "" {
		selectors["new_password"] = form.NewPassword
		fields["new_password"] = next
	}
	if code != "" {
		if form.Code == "" {
			return false
		}
		selectors["totp"] = form.Code
		fields["totp"] = code
	}
	document, err := executor.Prepare(ctx, session, browserUseInput{TargetURL: origin + form.Path, Selectors: selectors})
	if err != nil {
		return false
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), protectedBrowserCleanupTimeout)
		defer cancel()
		_ = executor.Close(cleanup, session)
	}()
	session.DocumentID = document
	if document == "" {
		return false
	}
	filled, err := executor.Fill(ctx, session, fields)
	clear(fields)
	if err != nil || len(filled) != len(selectors) {
		return false
	}
	if executor.Submit(ctx, session) != protectedbrowser.SubmissionDispatched {
		return false
	}
	return confirmAccountForm(ctx, executor, session)
}

func confirmAccountForm(ctx context.Context, executor trustedBrowserExecutor, session browserSession) bool {
	// The protected driver accepts confirmation only after submission and
	// only on a new same-origin document. Poll observation, never submit twice.
	observe, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	for {
		switch executor.Confirm(observe, session) {
		case protectedbrowser.ConfirmationMatched:
			return true
		case protectedbrowser.ConfirmationAbsent:
			return false
		}
		select {
		case <-observe.Done():
			return false
		case <-time.After(50 * time.Millisecond):
		}
	}
}
