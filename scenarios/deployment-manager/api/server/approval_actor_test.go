package server

import (
	"testing"
	"time"

	"deployment-manager/internal/authz"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
)

func TestReleaseApprovalNeedsIndependentOperator(t *testing.T) {
	write := []string{authz.WriteCapability}
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Owner: "owner", Verified: true, Scopes: write, Grant: &identity.OperationGrant{ID: "grant", Approver: "owner", Operations: []string{"deployment.manage"}, Targets: []string{"deployment-manager:*"}, ExpiresAt: time.Now().Add(time.Hour)}}
	ctx := identity.WithPrincipal(t.Context(), agent)
	require.NoError(t, authz.RequireWrite(ctx))
	_, err := approvalActor(ctx)
	require.Error(t, err)
	operator := identity.Principal{Kind: identity.ActorHuman, Subject: "operator", Verified: true, Scopes: write}
	actor, err := approvalActor(identity.WithPrincipal(t.Context(), operator))
	require.NoError(t, err)
	require.Equal(t, operator.Subject, actor)
}
