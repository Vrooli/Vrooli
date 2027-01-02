package permissions_test

import (
	"connectrpc.com/connect"
	"context"
	"errors"
	"github.com/vrooli/api-core/hubsender"
	"github.com/vrooli/api-core/identity"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/permissions"
	"notification-hub/handlers/permissions"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/eventbus"
	"notification-hub/internal/hub"
	"notification-hub/internal/modules"
	"notification-hub/internal/permissionpolicy"
	"notification-hub/internal/testutil/hubtest"
)

type sender struct{}

func (sender) Verify(context.Context, string) (identity.Principal, error) {
	return identity.Principal{Kind: identity.ActorService, Subject: "portfolio-steward-notification-hub", Verified: true, Source: identity.SourceScenarioAuthenticator, Audience: hubsender.Audience, Scopes: []string{hubsender.Scope}}, nil
}

type delivery struct{ fail bool }

func (d *delivery) PublishDomainEvent(context.Context, eventbus.DomainEvent) error {
	if d.fail {
		return errors.New("delivery offline")
	}
	return nil
}

func TestStewardWindowRequiresExactHumanAndReplaysOnce(t *testing.T) {
	ctx := context.Background()
	t.Setenv(permissionpolicy.ProtectionsOffUntilEnv, "")
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(ctx, primary, modules.AllSchemas()...))
	service := hubtest.New(t, database.NewFromPrimary(primary), nil, nil)
	service.SetDefaultRecipient("owner")
	path := filepath.Join(t.TempDir(), "policy.json")
	store := permissionpolicy.NewStore(permissionpolicy.Options{ResolvePath: func(context.Context) (string, error) { return path, nil }, OwnerIdentity: service.ResolveRecipient})
	h := permissions.HandlerForTest(store, service, sender{})
	policy, err := store.Load(ctx)
	require.NoError(t, err)
	request := uuid.NewString()
	req := connect.NewRequest(&v1.RequestPermissionChangeRequest{ExpectedRevision: policy.Revision, RequestId: request, Reason: "permission repair", SuspendedForSeconds: 14 * 86400})
	req.Header().Set("Authorization", "Bearer fixture")
	proposal, err := h.RequestChange(ctx, req)
	require.NoError(t, err)
	id := proposal.Msg.GetAskId()
	ask, err := service.GetAskFor(ctx, id, "owner", hub.AskAudience{CreatedBy: "service:" + permissionpolicy.StewardActor})
	require.NoError(t, err)
	require.Equal(t, hub.PermissionChangeFamily, ask.DecisionFamily)
	input := hub.AnswerInput{AskID: id, Actor: "owner", Answer: "approve", AnsweredBy: "local-agent"}
	_, err = service.AnswerAsk(ctx, input)
	require.Error(t, err)
	input.AnsweredBy = "owner"
	input.AnsweredByIdentityKind = hub.AnswerIdentityKindHuman
	input.AnsweredByIdentitySource = hub.AnswerIdentitySourceAccess
	answered, err := service.AnswerAsk(ctx, input)
	require.NoError(t, err)
	service.SetPermissionResolution(permissions.ResolveApproved(store))
	events := &delivery{fail: true}
	service.SetResolutionPublisher(events)
	require.ErrorContains(t, service.PublishPendingResolutions(ctx), "delivery offline")
	after, err := store.Load(ctx)
	require.NoError(t, err)
	at, err := time.Parse(time.RFC3339Nano, answered.AnsweredAt)
	require.NoError(t, err)
	require.Equal(t, at.Add(14*24*time.Hour).UTC().Format(time.RFC3339Nano), after.ProtectionsSuspendedUntil)
	require.Equal(t, policy.Revision+1, after.Revision)
	events.fail = false
	require.NoError(t, service.PublishPendingResolutions(ctx))
	replay, err := permissions.ApplyAnswerForTest(ctx, store, answered)
	require.NoError(t, err)
	require.Equal(t, after.Revision, replay.Revision)
	require.Equal(t, after.ProtectionsSuspendedUntil, replay.ProtectionsSuspendedUntil)
	for _, mutate := range []func(*hub.AskRecord){
		func(a *hub.AskRecord) { a.Answer = "yes" }, func(a *hub.AskRecord) { a.DecisionFamily = "other" },
		func(a *hub.AskRecord) { a.AnsweredByIdentityKind = hub.AnswerIdentityKindAgent }, func(a *hub.AskRecord) { a.RevisionCount++ },
		func(a *hub.AskRecord) { a.AnsweredAt = a.Deadline }, func(a *hub.AskRecord) { a.CreatedBy = "service:other" },
	} {
		bad := answered
		mutate(&bad)
		_, err := permissions.ApplyAnswerForTest(ctx, store, bad)
		require.Error(t, err)
	}
}
