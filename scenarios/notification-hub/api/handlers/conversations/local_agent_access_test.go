package conversations_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/blobstore"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations"
	conversationsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations/conversations_v1connect"

	conversationsH "notification-hub/handlers/conversations"
	"notification-hub/internal/hub"
	"notification-hub/internal/identity"
	"notification-hub/internal/modules"
	"notification-hub/internal/testutil/hubtest"
)

type fixedPermissionPolicy map[string]bool

func (p fixedPermissionPolicy) IsAllowed(_ context.Context, actor, resource, action string) (bool, error) {
	return p[actor+"."+resource+"."+action], nil
}

func TestLoopbackCLIUsesAgentReadAndAnswerPermissions(t *testing.T) {
	ctx := context.Background()
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(ctx, primary, modules.AllSchemas()...))
	service := hubtest.New(t, database.NewFromPrimary(primary), nil, nil)
	service.SetDefaultRecipient("alice")
	result, err := service.AskDecision(ctx, hub.AskSpec{
		Recipient: "alice", Question: "May this local agent replace my answer?",
		Options:  []hub.AskOption{{Key: "keep", Label: "Keep"}, {Key: "replace", Label: "Replace"}},
		Deadline: time.Now().Add(time.Hour), DeadlineSpecified: true, SensitivityLabel: "private", IdempotencyKey: "loopback-agent-answer",
	}, "")
	require.NoError(t, err)
	initial, err := service.AnswerAsk(ctx, hub.AnswerInput{AskID: result.Ask.ID, Answer: "keep", Actor: "alice"})
	require.NoError(t, err)

	policy := fixedPermissionPolicy{
		"agent.decisions.read":   true,
		"agent.decisions.answer": true,
	}
	router := mux.NewRouter()
	conversationsH.ModuleWithPolicy(service, nil, identity.ServiceVerifiers{}, nil, identity.Forwarder{}, policy).Mount(router)
	server := httptest.NewServer(router)
	defer server.Close()
	client := conversationsconnect.NewConversationsServiceClient(server.Client(), server.URL)

	read, err := client.GetAsk(ctx, connect.NewRequest(&v1.GetAskRequest{AskId: result.Ask.ID}))
	require.NoError(t, err)
	require.Equal(t, "keep", read.Msg.GetAsk().GetAnswer())

	request := connect.NewRequest(&v1.AnswerRequest{AskId: result.Ask.ID, Answer: "replace"})
	request.Header().Set("Hub-Answer-Replacement", initial.AnsweredAt)
	_, err = client.Answer(ctx, request)
	require.NoError(t, err)

	updated, err := client.GetAsk(ctx, connect.NewRequest(&v1.GetAskRequest{AskId: result.Ask.ID}))
	require.NoError(t, err)
	require.Equal(t, "replace", updated.Msg.GetAsk().GetAnswer())
	require.Equal(t, "local-agent", updated.Msg.GetAsk().GetAnsweredBy())
	require.Equal(t, hub.AnswerIdentityKindUnknown, updated.Msg.GetAsk().GetAnsweredByIdentityKind())
	require.Empty(t, updated.Msg.GetAsk().GetAnsweredByIdentitySource())
}

func TestLoopbackCLIStillNeedsEnabledAgentPermission(t *testing.T) {
	ctx := context.Background()
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(ctx, primary, modules.AllSchemas()...))
	service := hubtest.New(t, database.NewFromPrimary(primary), nil, nil)
	service.SetDefaultRecipient("alice")
	result, err := service.AskDecision(ctx, hub.AskSpec{
		Recipient: "alice", Question: "Should a disabled local agent grant be refused?",
		Options:  []hub.AskOption{{Key: "yes", Label: "Yes"}, {Key: "no", Label: "No"}},
		Deadline: time.Now().Add(time.Hour), DeadlineSpecified: true, SensitivityLabel: "private", IdempotencyKey: "loopback-agent-read-disabled",
	}, "")
	require.NoError(t, err)
	router := mux.NewRouter()
	conversationsH.ModuleWithPolicy(service, nil, identity.ServiceVerifiers{}, nil, identity.Forwarder{}, fixedPermissionPolicy{}).Mount(router)
	server := httptest.NewServer(router)
	defer server.Close()
	client := conversationsconnect.NewConversationsServiceClient(server.Client(), server.URL)
	_, err = client.GetAsk(ctx, connect.NewRequest(&v1.GetAskRequest{AskId: result.Ask.ID}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
}

func TestLoopbackCLIAttachmentReadUsesEnabledAgentPermission(t *testing.T) {
	for _, tc := range []struct {
		name       string
		allowRead  bool
		wantStatus int
	}{
		{name: "enabled agent permission", allowRead: true, wantStatus: http.StatusOK},
		{name: "disabled agent permission", allowRead: false, wantStatus: http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			primary := databasetest.NewSQLite(t)
			require.NoError(t, database.EnsureSchemas(ctx, primary, modules.AllSchemas()...))
			service := hubtest.New(t, database.NewFromPrimary(primary), nil, nil)
			service.SetDefaultRecipient("alice")
			service.SetAttachmentStore(hub.StaticBlobStore(blobstore.NewFilesystemBlobStore(t.TempDir())))
			content := []byte("loopback agent attachment")
			hash := hashOf(content)
			_, err := service.PutAttachmentBlob(ctx, hash, "text/plain", content)
			require.NoError(t, err)
			result, err := service.AskDecision(ctx, hub.AskSpec{
				Recipient: "alice", Question: "May the local agent read this attachment?",
				Options:     []hub.AskOption{{Key: "yes", Label: "Yes"}, {Key: "no", Label: "No"}},
				Attachments: []hub.AskAttachment{{Name: "evidence.txt", Kind: hub.AttachmentFile, SHA256: hash}},
				Deadline:    time.Now().Add(time.Hour), DeadlineSpecified: true, SensitivityLabel: "private", IdempotencyKey: "loopback-attachment-" + tc.name,
			}, "")
			require.NoError(t, err)

			policy := fixedPermissionPolicy{}
			if tc.allowRead {
				policy["agent.decisions.read"] = true
			}
			router := mux.NewRouter()
			conversationsH.ModuleWithPolicy(service, nil, identity.ServiceVerifiers{}, nil, identity.Forwarder{}, policy).Mount(router)
			server := httptest.NewServer(router)
			defer server.Close()

			resp, err := server.Client().Get(server.URL + "/api/v1/asks/" + result.Ask.ID + "/attachments/evidence.txt")
			require.NoError(t, err)
			defer resp.Body.Close()
			require.Equal(t, tc.wantStatus, resp.StatusCode)
			if tc.allowRead {
				body, err := io.ReadAll(resp.Body)
				require.NoError(t, err)
				require.Equal(t, string(content), string(body))
			}
		})
	}
}
