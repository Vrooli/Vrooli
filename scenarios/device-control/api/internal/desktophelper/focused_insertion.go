package desktophelper

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/native/atspi"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"

	"github.com/google/uuid"
)

const focusedInsertionLifetime = 15 * time.Second

type focusedDesktop interface {
	FocusedProcess(context.Context) (uint64, uint32, error)
}

type focusedTextAccess interface {
	ProcessRoot(context.Context, string, uint32) (atspi.Ref, error)
	FocusedRole(context.Context, string, uint32) (atspi.Ref, uint32, error)
	Name(context.Context, atspi.Ref) (string, error)
	CaretForInsertion(context.Context, atspi.Ref) (int32, error)
	ReadText(context.Context, atspi.Ref) (string, error)
	InsertTextChecked(context.Context, atspi.Ref, string, int32, string, func(context.Context) error) error
	DeleteTextChecked(context.Context, atspi.Ref, string, int32, int32, func(context.Context) error) error
}

// insertionTarget is safe to show in an owner-controlled confirmation surface.
// Labels come from the target application and never represent its identity.
type insertionTarget = sessions.DesktopInsertionTarget

// Volatile owner proof. Neither transcript nor destination text is retained.
type insertionReceipt struct {
	id           uuid.UUID
	ref          atspi.Ref
	requesterPID uint32
	window       uint64
	start, end   int32
	after        [32]byte
	expires      time.Time
}

type selectedInsertion struct {
	insertionTarget
	grantID      string
	requesterPID uint32
	window       uint64
	ref          atspi.Ref
	caret        int32
}

// focusedInsertion is an in-process Device Control primitive for a trusted
// approval owner. It has no RPC surface. The display and bus are provisioned by
// the helper rather than taken from the requesting application.
type focusedInsertion struct {
	mu       sync.Mutex
	display  focusedDesktop
	access   focusedTextAccess
	busID    string
	selected selectedInsertion
	last     insertionReceipt
}

// Select captures the user's current destination without reading its contents.
// requesterPID must be the authenticated application peer, from the owner.
func (i *focusedInsertion) Select(ctx context.Context, requesterPID uint32, grantID string) (insertionTarget, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.selected = selectedInsertion{}
	if requesterPID == 0 || grantID == "" {
		return insertionTarget{}, atspi.ErrRefused
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	window, pid, err := i.display.FocusedProcess(ctx)
	if err != nil || window == 0 || pid == 0 || pid == requesterPID {
		return insertionTarget{}, atspi.ErrRefused
	}
	ref, role, err := i.access.FocusedRole(ctx, i.busID, pid)
	if err != nil || !atspi.AllowsDictation(role) || ref.PID != pid {
		return insertionTarget{}, atspi.ErrRefused
	}
	caret, err := i.access.CaretForInsertion(ctx, ref)
	if err != nil {
		return insertionTarget{}, atspi.ErrRefused
	}
	root, err := i.access.ProcessRoot(ctx, i.busID, pid)
	if err != nil || root.Owner != ref.Owner {
		return insertionTarget{}, atspi.ErrRefused
	}
	app, err := i.access.Name(ctx, root)
	if err != nil || insertionLabel(app) == "" {
		return insertionTarget{}, atspi.ErrRefused
	}
	field, err := i.access.Name(ctx, ref)
	if err != nil {
		return insertionTarget{}, atspi.ErrRefused
	}
	selected := selectedInsertion{
		insertionTarget: insertionTarget{
			ID: uuid.New(), Application: insertionLabel(app), Field: insertionLabel(field), ExpiresAt: time.Now().Add(focusedInsertionLifetime),
		},
		grantID: grantID, requesterPID: requesterPID, window: window, ref: ref, caret: caret,
	}
	if i.checkTarget(ctx, selected) != nil {
		return insertionTarget{}, atspi.ErrRefused
	}
	i.selected = selected
	return selected.insertionTarget, nil
}

// edit consumes one selection and requires the trusted consent owner to
// validate approval for the exact transcript or insertion receipt. The owner
// check runs again at the native mutation boundary. There is no retry after
// beginning a mutation, even if its outcome is unknown.
func (i *focusedInsertion) edit(ctx context.Context, grantID string, edit sessions.DesktopFocusedEdit, approved func(context.Context, uuid.UUID, [32]byte) error) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	target := i.selected
	id, text := edit.SelectionID, edit.Text
	operation, digest := edit.Approval()
	if id == uuid.Nil || target.ID != id || target.grantID != grantID || approved == nil || operation == "" || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return atspi.ErrRefused
	}
	ctx, cancel := context.WithDeadline(ctx, target.ExpiresAt)
	defer cancel()
	check := func(ctx context.Context) error {
		if ctx.Err() != nil || i.checkTarget(ctx, target) != nil || approved(ctx, id, digest) != nil {
			return atspi.ErrRefused
		}
		return nil
	}
	if ctx.Err() != nil || approved(ctx, id, digest) != nil {
		return atspi.ErrRefused
	}
	i.selected = selectedInsertion{}
	if i.checkTarget(ctx, target) != nil {
		return atspi.ErrRefused
	}
	receipt := i.last
	if operation == sessions.DesktopUndoApproved && (receipt.id != edit.UndoID || receipt.ref != target.ref ||
		receipt.window != target.window || receipt.requesterPID != target.requesterPID || !time.Now().Before(receipt.expires)) {
		return atspi.ErrRefused
	}
	observed, err := i.access.ReadText(ctx, target.ref)
	if err != nil {
		return atspi.ErrRefused
	}
	if operation == sessions.DesktopUndoApproved {
		if receipt.after != sha256.Sum256([]byte(observed)) {
			return atspi.ErrRefused
		}
		i.last = insertionReceipt{}
		return i.access.DeleteTextChecked(ctx, target.ref, observed, receipt.start, receipt.end, check)
	}
	before := []rune(observed)
	if target.caret < 0 || int(target.caret) > len(before) {
		return atspi.ErrRefused
	}
	i.last = insertionReceipt{}
	if err := i.access.InsertTextChecked(ctx, target.ref, observed, target.caret, text, check); err != nil {
		return err
	}
	after := string(before[:target.caret]) + text + string(before[target.caret:])
	i.last = insertionReceipt{
		id: id, window: target.window, requesterPID: target.requesterPID, ref: target.ref,
		start: target.caret, end: target.caret + int32(utf8.RuneCountInString(text)),
		after: sha256.Sum256([]byte(after)), expires: time.Now().Add(5 * time.Minute),
	}
	return nil
}

func (i *focusedInsertion) checkTarget(ctx context.Context, target selectedInsertion) error {
	window, pid, err := i.display.FocusedProcess(ctx)
	if err != nil || window != target.window || pid != target.ref.PID {
		return atspi.ErrRefused
	}
	ref, role, err := i.access.FocusedRole(ctx, i.busID, pid)
	if err != nil || !atspi.AllowsDictation(role) || ref != target.ref {
		return atspi.ErrRefused
	}
	caret, err := i.access.CaretForInsertion(ctx, ref)
	if err != nil || caret != target.caret {
		return atspi.ErrRefused
	}
	window, pid, err = i.display.FocusedProcess(ctx)
	if err != nil || window != target.window || pid != target.ref.PID {
		return atspi.ErrRefused
	}
	return nil
}

func (b *semanticBackend) SelectFocusedInsertion(ctx context.Context, requesterPID uint32, grantID string) (sessions.DesktopInsertionTarget, error) {
	if b.insertion == nil {
		return sessions.DesktopInsertionTarget{}, sessions.ErrDesktopAdmission
	}
	target, err := b.insertion.Select(ctx, requesterPID, grantID)
	if err != nil {
		return sessions.DesktopInsertionTarget{}, sessions.ErrDesktopAdmission
	}
	return target, nil
}

func (b *semanticBackend) ApplyFocusedEdit(ctx context.Context, grantID string, edit sessions.DesktopFocusedEdit, approved func(context.Context, uuid.UUID, [32]byte) error) error {
	if b.insertion == nil {
		return sessions.ErrDesktopAdmission
	}
	err := b.insertion.edit(ctx, grantID, edit, approved)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, atspi.ErrOutcomeUnknown):
		return sessions.ErrDesktopInsertionUnknown
	default:
		return sessions.ErrDesktopAdmission
	}
}

func insertionLabel(name string) string {
	label := []rune(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, name))
	if len(label) > 120 {
		label = label[:120]
	}
	return strings.TrimSpace(string(label))
}
