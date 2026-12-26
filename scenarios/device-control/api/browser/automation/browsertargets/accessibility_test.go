package browsertargets

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
)

type accessibilityTargetBrowser struct {
	browser
	scope        *driver.WorkspaceScope
	scopeCalls   int
	accessCalls  int
	runSelectors []string
}

func (b *accessibilityTargetBrowser) SetWorkspaceScope(_ context.Context, _ uint64, scope *driver.WorkspaceScope) error {
	b.scopeCalls++
	b.scope = scope
	return nil
}

func (b *accessibilityTargetBrowser) CaptureObservation(context.Context, string) (*driver.NavigationStateResponse, *driver.CaptureScreenshotResponse, error) {
	return nil, nil, nil
}

func (b *accessibilityTargetBrowser) ObserveAccessibilityTree(context.Context, string) (*driver.AccessibilityTreeResponse, error) {
	b.accessCalls++
	return &driver.AccessibilityTreeResponse{
		SessionID: b.ID(), PageID: b.InitialDriverPageID(),
		Tree: &driver.AccessibilityTree{
			Contract: "bas-accessibility-tree-observation/v1", URL: "https://example.test/page",
			Root: driver.AccessibilityTreeNode{Role: "RootWebArea", Children: []driver.AccessibilityTreeNode{{Role: "button", Ref: "e12", Name: "Continue"}}},
		},
	}, nil
}

func (b *accessibilityTargetBrowser) Run(_ context.Context, instruction contracts.CompiledInstruction) (contracts.StepOutcome, error) {
	b.runSelectors = append(b.runSelectors, instruction.Action.GetClick().GetSelector())
	return contracts.StepOutcome{Success: true}, nil
}

func TestHTTPOriginAcceptsOnlyBoundedHTTPSOrigins(t *testing.T) {
	origin, ok := httpOrigin("https://example.test:8443/path?q=1")
	require.True(t, ok)
	require.Equal(t, "https://example.test:8443", origin)
	for _, raw := range []string{"", "about:blank", "file:///tmp/a", "javascript:alert(1)", "https://user:pass@example.test/"} {
		_, ok := httpOrigin(raw)
		require.False(t, ok, raw)
	}
}

func TestAccessibilityTreeInstallsReusableOwnerScopeAndActivatesReference(t *testing.T) {
	svc, _ := newTestService(t, t.TempDir())
	ctx := context.Background()
	target, err := svc.OpenDefault(ctx, ownerA)
	require.NoError(t, err)
	state := svc.lookup(ownerA, target.ID)
	fake := &accessibilityTargetBrowser{browser: state.browser}
	state.browser = fake

	_, err = svc.AccessibilityTree(ctx, ownerA, target.ID)
	require.ErrorIs(t, err, ErrUnavailable, "an about:blank page has no observable http(s) origin")

	claim, err := svc.Claim(ctx, ownerA, target.ID, "")
	require.NoError(t, err)
	_, err = svc.Navigate(ctx, ownerA, target.ID, claim.LeaseID, "https://example.test/page")
	require.NoError(t, err)
	require.NoError(t, svc.Release(ctx, ownerA, target.ID, claim.LeaseID))

	result, err := svc.AccessibilityTree(ctx, ownerA, target.ID)
	require.NoError(t, err)
	require.Empty(t, result.PageID, "public target observations do not expose the private page id")
	require.Equal(t, 1, fake.scopeCalls)
	require.Equal(t, []string{"https://example.test"}, fake.scope.Origins)
	require.True(t, fake.scope.View)
	require.NotEmpty(t, fake.scope.ControlID)
	_, err = svc.AccessibilityTree(ctx, ownerA, target.ID)
	require.NoError(t, err)
	require.Equal(t, 1, fake.scopeCalls, "same-origin observations reuse the workspace scope so refs remain valid")
	require.Equal(t, 2, fake.accessCalls)

	claim, err = svc.Claim(ctx, ownerA, target.ID, "")
	require.NoError(t, err)
	require.NoError(t, svc.ActivateSemanticRef(ctx, ownerA, target.ID, claim.LeaseID, "e12"))
	require.Equal(t, []string{"@bas-ref:e12"}, fake.runSelectors)
	require.Equal(t, 1, fake.scopeCalls, "reference activation must not replace the observed scope")
	require.ErrorIs(t, svc.ActivateSemanticRef(ctx, ownerA, target.ID, claim.LeaseID, "not a ref"), ErrInvalid)
	require.ErrorIs(t, svc.ActivateSemanticRef(ctx, ownerA, target.ID, "wrong-token", "e12"), ErrLease)
	_, err = svc.Navigate(ctx, ownerA, target.ID, claim.LeaseID, "https://other.test/next")
	require.NoError(t, err)
	require.Equal(t, 2, fake.scopeCalls, "navigation clears the owner accessibility scope")
	require.Nil(t, fake.scope)
	require.NoError(t, svc.Release(ctx, ownerA, target.ID, claim.LeaseID))
}
