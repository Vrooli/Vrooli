package components

import (
	"context"
	"net/http"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	versionsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/versions"
	versionsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/versions/versions_v1connect"

	"github.com/vrooli/cli-core/cliapp"
	cliapptest "github.com/vrooli/cli-core/cliapptest"
)

type lifecycleStub struct {
	versionsconnect.UnimplementedVersionLifecycleServiceHandler
	req  *versionsv1.CleanupDraftRequest
	item *versionsv1.CleanupItem
}

func (s *lifecycleStub) CleanupDraft(_ context.Context, req *connect.Request[versionsv1.CleanupDraftRequest]) (*connect.Response[versionsv1.CleanupDraftResponse], error) {
	s.req = req.Msg
	return connect.NewResponse(&versionsv1.CleanupDraftResponse{Item: s.item, Applied: req.Msg.Confirm && s.item.Eligible}), nil
}

func discardRun(t *testing.T, item *versionsv1.CleanupItem, flags map[string]string) (*lifecycleStub, *handlers, cliapp.OperationContext, *versionsv1.CleanupDraftResponse) {
	t.Helper()
	stub := &lifecycleStub{item: item}
	mux := http.NewServeMux()
	path, handler := versionsconnect.NewVersionLifecycleServiceHandler(stub)
	mux.Handle(path, handler)
	core := cliapptest.NewTestApp(t, mux)
	h := newHandlers(core)
	schema := cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "component", Required: true}}, Flags: []cliapp.Flag{{Name: "apply", Bool: true}, {Name: "force", Bool: true}}}
	ctx, _ := cliapptest.NewCapturedRunContext(core, schema, cliapptest.TestRunContextOptions{Positionals: map[string]string{"component": "lib:Input"}, Flags: flags})
	msg, err := h.discardCall(ctx)
	require.NoError(t, err)
	return stub, h, ctx, msg
}

func draftItem(eligible bool, reason string) *versionsv1.CleanupItem {
	return &versionsv1.CleanupItem{Version: &versionsv1.RetireCandidate{LibraryId: "lib:Input", Version: "2.0.5-draft.1"}, Eligible: eligible, Reason: reason}
}

func TestDraftDiscardForwardsApplyAndForceAndPreviewsByDefault(t *testing.T) {
	stub, h, ctx, msg := discardRun(t, draftItem(true, "safe to discard draft"), map[string]string{"apply": "true", "force": "true"})
	require.Equal(t, "lib:Input", stub.req.ComponentId)
	require.True(t, stub.req.Confirm)
	require.True(t, stub.req.Force)
	require.NoError(t, discardOutcome(ctx, msg))
	require.Contains(t, h.discardReport(ctx, msg).Result[0], "Discarded draft lib:Input@2.0.5-draft.1")

	stub, h, ctx, msg = discardRun(t, draftItem(true, "safe to discard draft"), nil)
	require.False(t, stub.req.Confirm, "without --apply the command only previews")
	require.False(t, stub.req.Force)
	require.Contains(t, h.discardReport(ctx, msg).Result[0], "run again with --apply")
}

func TestDraftDiscardRefusalFailsTheCommandAndNamesTheReason(t *testing.T) {
	_, h, ctx, msg := discardRun(t, draftItem(false, "draft has content changes (Input.tsx); pass force to discard it anyway"), map[string]string{"apply": "true"})
	err := discardOutcome(ctx, msg)
	require.ErrorContains(t, err, "draft lib:Input@2.0.5-draft.1 was not discarded: draft has content changes (Input.tsx)")
	require.Contains(t, h.discardReport(ctx, msg).Result[0], "was not discarded")
}
