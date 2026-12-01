package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapptest"
	"github.com/vrooli/cli-core/cliutil"
	conversationsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations"
	conversationsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations/conversations_v1connect"
	notificationsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications"
	notificationsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications/notifications_v1connect"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/shared"
)

func TestRevisePresentationOmitsInheritedIdentity(t *testing.T) {
	t.Setenv(cliutil.EnvIdentityToken, "configured-test-identity")
	t.Setenv("TMPDIR", t.TempDir())
	type payload struct {
		Revision   int    `json:"revision"`
		BigPicture string `json:"big_picture"`
	}
	submitted := make(chan payload, 1)
	router := http.NewServeMux()
	router.HandleFunc("PATCH /api/v1/conversations/asks/known-id/presentation", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(cliutil.HeaderAgentIdentityToken) != "" || r.Header.Get("Authorization") != "" {
			http.Error(w, "unexpected credential", http.StatusBadRequest)
			return
		}
		var body payload
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		submitted <- body
		w.WriteHeader(http.StatusNoContent)
	})
	cliapptest.NewAPIServer(t, router)
	app, err := NewApp()
	require.NoError(t, err)
	require.NoError(t, app.Run([]string{
		"conversations", "revise-presentation", "known-id", "--revision", "5", "--big-picture", "New context.",
	}))
	require.Equal(t, payload{Revision: 5, BigPicture: "New context."}, <-submitted)
}

func TestWithdrawByExactIDDoesNotRequireConfiguredCredentials(t *testing.T) {
	router := http.NewServeMux()
	path, handler := conversationsconnect.NewConversationsServiceHandler(withdrawIngressStub{})
	router.Handle(path, handler)
	cliapptest.NewAPIServer(t, router)
	t.Setenv("NOTIFICATION_HUB_API_TOKEN", "stale-configured-credential")
	app, err := NewApp()
	require.NoError(t, err)
	require.NoError(t, app.Run([]string{
		"conversations", "withdraw", "known-id", "--reason", "No longer applicable.",
	}))
}

type withdrawIngressStub struct {
	conversationsconnect.UnimplementedConversationsServiceHandler
}

func (withdrawIngressStub) Withdraw(_ context.Context, req *connect.Request[conversationsv1.WithdrawRequest]) (*connect.Response[conversationsv1.WithdrawResponse], error) {
	if req.Msg.GetAskId() != "known-id" || req.Header().Get("Authorization") != "" || req.Header().Get(cliutil.HeaderAgentIdentityToken) != "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("wrong decision or unexpected credential"))
	}
	return connect.NewResponse(&conversationsv1.WithdrawResponse{AskId: req.Msg.GetAskId(), State: "withdrawn"}), nil
}

func TestReportFollowthroughUsesDecisionIDAndConfiguredToken(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	router := http.NewServeMux()
	router.HandleFunc("POST /api/v1/conversations/asks/known-id/followthrough", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if r.Header.Get("Authorization") != "Bearer configured-test-token" ||
			body["state"] != "done" || body["summary"] != "Published the revised plan." {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	cliapptest.NewAPIServer(t, router)
	t.Setenv("NOTIFICATION_HUB_API_TOKEN", "configured-test-token")
	app, err := NewApp()
	require.NoError(t, err)
	require.NoError(t, app.Run([]string{
		"conversations", "report-followthrough", "known-id", "--state", "done", "--summary", "Published the revised plan.",
	}))
}

func TestHostCommandsSendAndAskWithoutIdentityOrPermission(t *testing.T) {
	// No identity: the ask must not look up a session label for a run this shell
	// is not. The broker socket is found under the temp dir, so move that too.
	t.Setenv(cliutil.EnvIdentityToken, "")
	t.Setenv("TMPDIR", t.TempDir())
	var sendCalled, askCalled bool
	var askSeen conversationsv1.AskRequest
	router := http.NewServeMux()
	path, sendHandler := notificationsconnect.NewNotificationsServiceHandler(notificationIngressStub{sendCalled: &sendCalled})
	router.Handle(path, sendHandler)
	path, askHandler := conversationsconnect.NewConversationsServiceHandler(conversationIngressStub{askCalled: &askCalled, seen: &askSeen})
	router.Handle(path, askHandler)
	cliapptest.NewAPIServer(t, router)

	app, err := NewApp()
	require.NoError(t, err)
	require.NoError(t, app.Run([]string{
		"notifications", "send", "--body", "host-shell test", "--sensitivity-label", "private", "--idempotency-key", "host-send-test",
	}))
	require.True(t, sendCalled)

	app, err = NewApp()
	require.NoError(t, err)
	require.NoError(t, app.Run([]string{
		"conversations", "ask", "--question", "Host-shell test choice?", "--option", "yes=Yes", "--option", "no=No",
		"--expires", "24h", "--sensitivity-label", "private", "--idempotency-key", "host-ask-test",
		"--big-picture", "Why this matters to a reader with no context.", "--technical-details", "Run 42; packet at /tmp/x.",
	}))
	require.True(t, askCalled)
	// The context fields are how an agent explains a decision; the CLI must carry them.
	require.Equal(t, "Why this matters to a reader with no context.", askSeen.GetBigPicture())
	require.Equal(t, "Run 42; packet at /tmp/x.", askSeen.GetTechnicalDetails())
}

func TestAskAnonymousOmitsInheritedIdentity(t *testing.T) {
	t.Setenv(cliutil.EnvIdentityToken, "configured-test-identity")
	t.Setenv("TMPDIR", t.TempDir())
	var called bool
	var seen conversationsv1.AskRequest
	router := http.NewServeMux()
	path, handler := conversationsconnect.NewConversationsServiceHandler(conversationIngressStub{askCalled: &called, seen: &seen})
	router.Handle(path, handler)
	cliapptest.NewAPIServer(t, router)

	app, err := NewApp()
	require.NoError(t, err)
	require.NoError(t, app.Run([]string{
		"conversations", "ask", "--anonymous", "--subject-key", "open-decision", "--big-picture", "Updated context.",
	}))
	require.True(t, called)
	require.Equal(t, "Updated context.", seen.GetBigPicture())
}

type notificationIngressStub struct{ sendCalled *bool }

func (s notificationIngressStub) Send(_ context.Context, req *connect.Request[notificationsv1.SendRequest]) (*connect.Response[notificationsv1.SendResponse], error) {
	if req.Header().Get("Authorization") != "" || req.Header().Get(cliutil.HeaderAgentIdentityToken) != "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, nil)
	}
	*s.sendCalled = true
	return connect.NewResponse(&notificationsv1.SendResponse{Notification: &shared.Notification{Id: "host-send-test", RequestedBy: "configured-owner"}}), nil
}

func (notificationIngressStub) Relay(context.Context, *connect.Request[notificationsv1.RelayRequest]) (*connect.Response[notificationsv1.RelayResponse], error) {
	return nil, connect.NewError(connect.CodeUnimplemented, nil)
}

func (notificationIngressStub) Get(context.Context, *connect.Request[notificationsv1.GetRequest]) (*connect.Response[notificationsv1.GetResponse], error) {
	return nil, connect.NewError(connect.CodeUnimplemented, nil)
}

func (notificationIngressStub) List(context.Context, *connect.Request[notificationsv1.ListRequest]) (*connect.Response[notificationsv1.ListResponse], error) {
	return nil, connect.NewError(connect.CodeUnimplemented, nil)
}

type conversationIngressStub struct {
	conversationsconnect.UnimplementedConversationsServiceHandler
	askCalled *bool
	seen      *conversationsv1.AskRequest
}

func (s conversationIngressStub) Ask(_ context.Context, req *connect.Request[conversationsv1.AskRequest]) (*connect.Response[conversationsv1.AskResponse], error) {
	if req.Header().Get("Authorization") != "" || req.Header().Get(cliutil.HeaderAgentIdentityToken) != "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, nil)
	}
	*s.askCalled = true
	bigPicture, technicalDetails := req.Msg.GetBigPicture(), req.Msg.GetTechnicalDetails()
	s.seen.BigPicture, s.seen.TechnicalDetails = &bigPicture, &technicalDetails
	return connect.NewResponse(&conversationsv1.AskResponse{AskId: "host-ask-test", Notification: &shared.Notification{Id: "host-ask-notification", RequestedBy: "configured-owner"}}), nil
}
