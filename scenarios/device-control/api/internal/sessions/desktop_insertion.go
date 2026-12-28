package sessions

import (
	"context"
	"crypto/sha256"
	"errors"
	"time"

	"github.com/google/uuid"
)

var ErrDesktopInsertionUnknown = errors.New("desktop insertion outcome unknown")

type DesktopInsertionTarget struct {
	ID          uuid.UUID
	Application string
	Field       string
	ExpiresAt   time.Time
}

const MaxInsertionBytes = 16 * 1024

// A signed edit binds either the literal transcript or a prior receipt.
// Undo can never be interpreted as another insertion by a legacy helper.
type DesktopFocusedEdit struct {
	SelectionID uuid.UUID
	Text        string
	UndoID      uuid.UUID
}

func (edit DesktopFocusedEdit) Approval() (string, [32]byte) {
	if edit.UndoID != uuid.Nil && edit.Text == "" {
		return DesktopUndoApproved, sha256.Sum256(edit.UndoID[:])
	}
	if edit.UndoID == uuid.Nil && edit.Text != "" && len(edit.Text) <= MaxInsertionBytes {
		return DesktopInsertApproved, sha256.Sum256([]byte(edit.Text))
	}
	return "", [32]byte{}
}

type DesktopFocusedInsertionBackend interface {
	SelectFocusedInsertion(context.Context, uint32, string) (DesktopInsertionTarget, error)
	ApplyFocusedEdit(context.Context, string, DesktopFocusedEdit, func(context.Context, uuid.UUID, [32]byte) error) error
}

func (c *DesktopController) SelectFocusedInsertion(ctx context.Context, lease DesktopLease) (DesktopInsertionTarget, error) {
	authority, signed := c.authority.(*SignedDesktopAuthority)
	native, supported := c.native.(DesktopFocusedInsertionBackend)
	if !signed || !supported || !c.valid(lease) {
		return DesktopInsertionTarget{}, ErrDesktopAdmission
	}
	grant, err := authority.authorizeFocusedInsertion(ctx, lease, DesktopSelectInsertion, uuid.Nil, [32]byte{})
	if err != nil {
		return DesktopInsertionTarget{}, err
	}
	ctx, cancel := c.nativeContext(ctx, lease)
	defer cancel()
	var target DesktopInsertionTarget
	err = c.repo.Update(ctx, func(s *DesktopState) error {
		if !c.admitted(s, lease) || s.GrantID != grant.ID {
			return ErrDesktopAdmission
		}
		if _, err := authority.authorizeFocusedInsertion(ctx, lease, DesktopSelectInsertion, uuid.Nil, [32]byte{}); err != nil {
			return err
		}
		selected, err := native.SelectFocusedInsertion(ctx, grant.Insertion.RequesterPID, grant.ID)
		if err != nil {
			return err
		}
		target = selected
		if target.ExpiresAt.After(lease.ExpiresAt) {
			target.ExpiresAt = lease.ExpiresAt
		}
		return nil
	})
	return target, err
}

func (c *DesktopController) ApplyFocusedEdit(ctx context.Context, lease DesktopLease, edit DesktopFocusedEdit) error {
	authority, signed := c.authority.(*SignedDesktopAuthority)
	native, supported := c.native.(DesktopFocusedInsertionBackend)
	if !signed || !supported || !c.valid(lease) {
		return ErrDesktopAdmission
	}
	operation, digest := edit.Approval()
	if operation == "" || edit.SelectionID == uuid.Nil {
		return ErrDesktopAdmission
	}
	grant, err := authority.authorizeFocusedInsertion(ctx, lease, operation, edit.SelectionID, digest)
	if err != nil {
		return err
	}
	ctx, cancel := c.nativeContext(ctx, lease)
	defer cancel()
	applied := false
	err = c.repo.Update(ctx, func(s *DesktopState) error {
		if !c.admitted(s, lease) || s.GrantID != grant.ID {
			return ErrDesktopAdmission
		}
		check := func(ctx context.Context, chosen uuid.UUID, contents [32]byte) error {
			if ctx.Err() != nil || !c.valid(lease) {
				return ErrDesktopAdmission
			}
			_, err := authority.authorizeFocusedInsertion(ctx, lease, operation, chosen, contents)
			return err
		}
		err := native.ApplyFocusedEdit(ctx, grant.ID, edit, check)
		applied = err == nil
		return err
	})
	if applied && err != nil {
		return ErrDesktopInsertionUnknown
	}
	return err
}
