package managedhandler

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	managedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/managed"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/companionchoice"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/managed"
)

type handlerChoiceRuntime struct{ managed bool }

func (r handlerChoiceRuntime) Inspect(context.Context, string) (companionchoice.RuntimeObservation, error) {
	return companionchoice.RuntimeObservation{
		Managed: r.managed, ReleaseVersion: "v1.2.3",
		Companion: companionchoice.Companion{Verified: true, Version: "0.1.0", SHA256: strings.Repeat("a", 64), ReleaseVersion: "v1.2.3"},
	}, nil
}

type handlerChoiceAgent struct{ optedIn bool }

func (a *handlerChoiceAgent) Inspect(context.Context, string, string) (companionchoice.AgentService, error) {
	return companionchoice.AgentService{Name: "vrooli-bridge-agent", Installed: true, Configured: true, Running: true, OptedIn: a.optedIn, UserScoped: true}, nil
}

func (a *handlerChoiceAgent) Reconcile(_ context.Context, _, _ string, enabled bool) (companionchoice.AgentService, error) {
	a.optedIn = enabled
	return a.Inspect(context.Background(), "", "")
}

func choiceFixture(t *testing.T, runtimeManaged bool) (*connectHandler, *handlerChoiceAgent) {
	t.Helper()
	home := t.TempDir()
	stateDir := filepath.Join(home, "agent")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	agent := &handlerChoiceAgent{}
	choice := companionchoice.New(companionchoice.Config{
		Platform: companionchoice.Platform{OS: "windows", Arch: "amd64"},
		Home:     func() (string, error) { return home, nil },
		StateDir: func() (string, error) { return stateDir, nil },
		Runtime:  handlerChoiceRuntime{managed: runtimeManaged},
		Agent:    agent,
		Authorize: func(context.Context) error {
			return nil
		},
	})
	service := &managed.Service{ThisComputer: func() *libraryv1.Computer {
		return &libraryv1.Computer{Id: "laptop", Target: "local"}
	}, Companion: choice}
	return NewConnectHandler(service).(*connectHandler), agent
}

func TestCompanionChoiceHandlerContractAndNegativeCases(t *testing.T) {
	handler, _ := choiceFixture(t, false)
	got, err := handler.GetCompanionChoice(t.Context(), connect.NewRequest(&managedv1.GetCompanionChoiceRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if got.Msg.GetComputer().GetId() != "laptop" || got.Msg.GetStatus().GetState() != managedv1.CompanionChoiceState_COMPANION_CHOICE_STATE_OFF ||
		!got.Msg.GetStatus().GetCanEnable() || got.Msg.GetStatus().GetGrantsAccess() || !got.Msg.GetStatus().GetRequiresLocalOwnerPrompt() {
		t.Fatalf("status = %+v", got.Msg)
	}
	review, err := handler.ReviewCompanionChoice(t.Context(), connect.NewRequest(&managedv1.ReviewCompanionChoiceRequest{Available: true}))
	if err != nil || review.Msg.GetPlan().GetAction() != companionchoice.ActionEnable || review.Msg.GetPlan().GetReviewSha256() == "" {
		t.Fatalf("review = %+v, %v", review, err)
	}
	confirm, err := handler.ConfirmCompanionChoice(t.Context(), connect.NewRequest(&managedv1.ConfirmCompanionChoiceRequest{
		Available: true, ReviewSha256: review.Msg.GetPlan().GetReviewSha256(),
	}))
	if err != nil || !confirm.Msg.GetChanged() || confirm.Msg.GetStatus().GetState() != managedv1.CompanionChoiceState_COMPANION_CHOICE_STATE_AVAILABLE ||
		!confirm.Msg.GetPlan().GetRestartsAgentService() || confirm.Msg.GetStatus().GetGrantsAccess() {
		t.Fatalf("confirm = %+v, %v", confirm, err)
	}
	if _, err := handler.ConfirmCompanionChoice(t.Context(), connect.NewRequest(&managedv1.ConfirmCompanionChoiceRequest{
		Available: true, ReviewSha256: strings.Repeat("0", 64),
	})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("stale confirm error = %v", err)
	}
	if _, err := handler.ConfirmCompanionChoice(t.Context(), connect.NewRequest(&managedv1.ConfirmCompanionChoiceRequest{
		Available: true, ReviewSha256: "short",
	})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("short digest error = %v", err)
	}
	for procedure, call := range map[string]func() error{
		"get": func() error {
			_, err := handler.GetCompanionChoice(t.Context(), connect.NewRequest(&managedv1.GetCompanionChoiceRequest{Target: "other"}))
			return err
		},
		"review": func() error {
			_, err := handler.ReviewCompanionChoice(t.Context(), connect.NewRequest(&managedv1.ReviewCompanionChoiceRequest{Target: "other"}))
			return err
		},
		"confirm": func() error {
			_, err := handler.ConfirmCompanionChoice(t.Context(), connect.NewRequest(&managedv1.ConfirmCompanionChoiceRequest{Target: "other", ReviewSha256: strings.Repeat("a", 64)}))
			return err
		},
	} {
		if err := call(); connect.CodeOf(err) != connect.CodeFailedPrecondition {
			t.Fatalf("remote %s error = %v", procedure, err)
		}
	}
}

func TestCompanionChoiceHandlerManagedBlockedAndUnavailableOwner(t *testing.T) {
	handler, agent := choiceFixture(t, true)
	review, err := handler.ReviewCompanionChoice(t.Context(), connect.NewRequest(&managedv1.ReviewCompanionChoiceRequest{Available: true}))
	if err != nil || review.Msg.GetPlan().GetAction() != companionchoice.ActionBlocked || len(review.Msg.GetPlan().GetBlockers()) == 0 {
		t.Fatalf("managed review = %+v, %v", review, err)
	}
	if _, err := handler.ConfirmCompanionChoice(t.Context(), connect.NewRequest(&managedv1.ConfirmCompanionChoiceRequest{
		Available: true, ReviewSha256: review.Msg.GetPlan().GetReviewSha256(),
	})); connect.CodeOf(err) != connect.CodeFailedPrecondition || agent.optedIn {
		t.Fatalf("managed confirm error = %v, optedIn=%v", err, agent.optedIn)
	}
	service := &managed.Service{Companion: nil}
	missing := NewConnectHandler(service).(*connectHandler)
	if _, err := missing.GetCompanionChoice(t.Context(), connect.NewRequest(&managedv1.GetCompanionChoiceRequest{})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("nil choice error = %v", err)
	}
	refusing := companionchoice.New(companionchoice.Config{
		Platform: companionchoice.Platform{OS: "windows", Arch: "amd64"},
		Home:     func() (string, error) { return t.TempDir(), nil },
		StateDir: func() (string, error) { return t.TempDir(), nil },
		Runtime:  handlerChoiceRuntime{},
		Agent:    agent,
		Authorize: func(context.Context) error {
			return errors.New("no person")
		},
	})
	service = &managed.Service{Companion: refusing}
	_, err = NewConnectHandler(service).(*connectHandler).ConfirmCompanionChoice(t.Context(), connect.NewRequest(&managedv1.ConfirmCompanionChoiceRequest{
		Available: true, ReviewSha256: strings.Repeat("a", 64),
	}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("authority error = %v", err)
	}
}
