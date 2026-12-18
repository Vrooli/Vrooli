package desktophelper

import (
	"context"
	"crypto/sha256"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/native/atspi"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type insertionFixture struct {
	window   uint64
	caret    int32
	role     uint32
	ref      atspi.Ref
	text     string
	reads    int
	applied  int
	before   func()
	copyLost bool
}

func (f *insertionFixture) FocusedProcess(context.Context) (uint64, uint32, error) {
	return f.window, f.ref.PID, nil
}

func (f *insertionFixture) FocusedRole(context.Context, string, uint32) (atspi.Ref, uint32, error) {
	return f.ref, f.role, nil
}

func (f *insertionFixture) ProcessRoot(context.Context, string, uint32) (atspi.Ref, error) {
	return atspi.Ref{Owner: f.ref.Owner, Path: "/org/a11y/atspi/accessible/root"}, nil
}

func (f *insertionFixture) Name(_ context.Context, ref atspi.Ref) (string, error) {
	if ref.Path == f.ref.Path {
		return "Notes\u202E\n", nil
	}
	return "Editor", nil
}

func (f *insertionFixture) CaretForInsertion(context.Context, atspi.Ref) (int32, error) {
	return f.caret, nil
}

func (f *insertionFixture) ReadText(context.Context, atspi.Ref) (string, error) {
	f.reads++
	return f.text, nil
}

func (f *insertionFixture) InsertTextChecked(ctx context.Context, ref atspi.Ref, before string, caret int32, text string, check func(context.Context) error) error {
	if f.before != nil {
		f.before()
	}
	if check(ctx) != nil || ref != f.ref || before != f.text || caret != f.caret {
		return atspi.ErrRefused
	}
	field := []rune(f.text)
	f.text = string(field[:caret]) + text + string(field[caret:])
	f.applied++
	if f.copyLost {
		return atspi.ErrOutcomeUnknown
	}
	return nil
}

func testFocusedInsertion() (*focusedInsertion, *insertionFixture) {
	f := &insertionFixture{window: 64, caret: 2, role: 61, ref: atspi.Ref{Owner: ":1.4", Path: "/org/a11y/atspi/accessible/7", PID: 352}, text: "é|tail"}
	return &focusedInsertion{display: f, access: f}, f
}

func approveInsertion(target insertionTarget, text string) func(context.Context, uuid.UUID, [32]byte) error {
	return func(_ context.Context, id uuid.UUID, digest [32]byte) error {
		if target.ID != id || digest != sha256.Sum256([]byte(text)) {
			return atspi.ErrRefused
		}
		return nil
	}
}

func TestFocusedInsertionRequiresExactApprovalAndConsumesSelection(t *testing.T) {
	ctx := context.Background()
	insertion, native := testFocusedInsertion()
	target, err := insertion.Select(ctx, 42, "fixture-grant")
	require.NoError(t, err)
	require.Equal(t, "Editor", target.Application)
	require.Equal(t, "Notes", target.Field)
	require.Zero(t, native.reads)
	require.ErrorIs(t, insertion.Insert(ctx, "fixture-grant", target.ID, "unapproved", nil), atspi.ErrRefused)
	approval := approveInsertion(target, "日🙂")
	require.ErrorIs(t, insertion.Insert(ctx, "different-grant", target.ID, "日🙂", approval), atspi.ErrRefused)
	require.ErrorIs(t, insertion.Insert(ctx, "fixture-grant", uuid.New(), "日🙂", approval), atspi.ErrRefused)
	require.ErrorIs(t, insertion.Insert(ctx, "fixture-grant", target.ID, "modified", approval), atspi.ErrRefused)
	require.Zero(t, native.reads, "refusals should not read destination text")
	require.NoError(t, insertion.Insert(ctx, "fixture-grant", target.ID, "日🙂", approval))
	require.Equal(t, "é|日🙂tail", native.text)
	require.ErrorIs(t, insertion.Insert(ctx, "fixture-grant", target.ID, "日🙂", approval), atspi.ErrRefused)
	require.Equal(t, 1, native.applied)
}

func TestFocusedInsertionFailsClosedOnDestinationChange(t *testing.T) {
	ctx := context.Background()
	for _, test := range []struct {
		name   string
		change func(*insertionFixture)
	}{
		{"different window in the same process", func(f *insertionFixture) { f.window++ }},
		{"different field in the same window", func(f *insertionFixture) { f.ref.Path = "/org/a11y/atspi/accessible/8" }},
		{"moved caret", func(f *insertionFixture) { f.caret++ }},
		{"protected role", func(f *insertionFixture) { f.role = 40 }},
	} {
		t.Run(test.name, func(t *testing.T) {
			insertion, native := testFocusedInsertion()
			target, err := insertion.Select(ctx, 42, "fixture-grant")
			require.NoError(t, err)
			native.before = func() { test.change(native) }
			approval := approveInsertion(target, "changed")
			require.ErrorIs(t, insertion.Insert(ctx, "fixture-grant", target.ID, "changed", approval), atspi.ErrRefused)
			require.ErrorIs(t, insertion.Insert(ctx, "fixture-grant", target.ID, "changed", approval), atspi.ErrRefused)
			require.Equal(t, "é|tail", native.text)
			require.Zero(t, native.applied)
		})
	}
}

func TestFocusedInsertionRejectsProtectedSelfExpiredAndRevoked(t *testing.T) {
	ctx := context.Background()
	insertion, native := testFocusedInsertion()
	_, err := insertion.Select(ctx, native.ref.PID, "fixture-grant")
	require.ErrorIs(t, err, atspi.ErrRefused)
	native.role = 40
	_, err = insertion.Select(ctx, 42, "fixture-grant")
	require.ErrorIs(t, err, atspi.ErrRefused)
	require.Zero(t, native.reads)

	native.role = 61
	target, err := insertion.Select(ctx, 42, "fixture-grant")
	require.NoError(t, err)
	insertion.selected.ExpiresAt = time.Now().Add(-time.Second)
	require.ErrorIs(t, insertion.Insert(ctx, "fixture-grant", target.ID, "expired", approveInsertion(target, "expired")), atspi.ErrRefused)
	require.Zero(t, native.reads)

	target, err = insertion.Select(ctx, 42, "fixture-grant")
	require.NoError(t, err)
	revoked := false
	native.before = func() { revoked = true }
	approval := func(context.Context, uuid.UUID, [32]byte) error {
		if revoked {
			return atspi.ErrRefused
		}
		return nil
	}
	require.ErrorIs(t, insertion.Insert(ctx, "fixture-grant", target.ID, "revoked", approval), atspi.ErrRefused)
	require.Zero(t, native.applied)
}

func TestFocusedInsertionNeverRetriesUnknownOutcome(t *testing.T) {
	ctx := context.Background()
	insertion, native := testFocusedInsertion()
	target, err := insertion.Select(ctx, 42, "fixture-grant")
	require.NoError(t, err)
	native.copyLost = true
	approval := approveInsertion(target, "retry")
	require.ErrorIs(t, insertion.Insert(ctx, "fixture-grant", target.ID, "retry", approval), atspi.ErrOutcomeUnknown)
	require.ErrorIs(t, insertion.Insert(ctx, "fixture-grant", target.ID, "retry", approval), atspi.ErrRefused)
	require.Equal(t, 1, native.applied)
}
