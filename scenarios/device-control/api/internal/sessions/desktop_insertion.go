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

type DesktopFocusedInsertionBackend interface {
	SelectFocusedInsertion(context.Context, uint32, string) (DesktopInsertionTarget, error)
	InsertFocusedText(context.Context, string, uuid.UUID, string, func(context.Context, uuid.UUID, [32]byte) error) error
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

func (c *DesktopController) InsertFocusedText(ctx context.Context, lease DesktopLease, selected uuid.UUID, text string) error {
	authority, signed := c.authority.(*SignedDesktopAuthority)
	native, supported := c.native.(DesktopFocusedInsertionBackend)
	if !signed || !supported || !c.valid(lease) {
		return ErrDesktopAdmission
	}
	digest := sha256.Sum256([]byte(text))
	grant, err := authority.authorizeFocusedInsertion(ctx, lease, DesktopInsertApproved, selected, digest)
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
			_, err := authority.authorizeFocusedInsertion(ctx, lease, DesktopInsertApproved, chosen, contents)
			return err
		}
		err := native.InsertFocusedText(ctx, grant.ID, selected, text, check)
		applied = err == nil
		return err
	})
	if applied && err != nil {
		return ErrDesktopInsertionUnknown
	}
	return err
}
