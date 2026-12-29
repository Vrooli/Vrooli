// Package transport stores repair drafts without requesting a run.
package transport

import (
	"context"
	"deployment-manager/shared"
	"errors"
	"net/http"
	"time"

	"connectrpc.com/connect"
	agent "github.com/vrooli/vrooli/packages/agentmanager-client-go"
	api "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	domain "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
)

func Save(ctx context.Context, task *domain.Task) (string, error) {
	// Reserve time to read back an accepted task after a lost reply.
	client := agent.New(4*time.Second, agent.WithHTTPClient(&http.Client{
		Timeout:       4 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}))
	return submit(ctx, client, task)
}

func submit(ctx context.Context, client *agent.Client, task *domain.Task) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	owner, err := client.Connect(ctx)
	if err != nil {
		return "", errors.New("cannot locate Agent Manager")
	}
	return SaveWithOwner(ctx, owner, task)
}

// SaveWithOwner uses the caller's authenticated connection for both creation
// and recovery of an uncertain response. The caller decides whether to run it.
func SaveWithOwner(ctx context.Context, owner agent.Service, task *domain.Task) (string, error) {
	saved, err := owner.CreateTask(ctx, task)
	if err != nil {
		if decision := refusal(err); decision != nil {
			return "", decision
		}
		// Duplicate IDs and a lost reply both require checking the original record.
		existing, lookupErr := owner.GetTask(ctx, task.Id)
		if lookupErr != nil {
			return "", errors.New("could not confirm repair task in Agent Manager")
		}
		saved = existing.GetTask()
	}
	if saved.GetId() != task.Id || saved.GetScopePath() != task.ScopePath ||
		saved.GetDescription() != task.Description || saved.GetTitle() != task.Title ||
		saved.GetProjectRoot() != task.ProjectRoot || len(saved.GetPhasePromptIds()) != 0 ||
		len(saved.GetContextAttachments()) != 0 {
		return "", errors.New("Agent Manager did not confirm the requested repair task")
	}
	return task.Id, nil
}

func refusal(err error) error {
	var rpc *connect.Error
	if !errors.As(err, &rpc) {
		return nil
	}
	switch rpc.Code() {
	case connect.CodeFailedPrecondition:
		for _, detail := range rpc.Details() {
			msg, decodeErr := detail.Value()
			if _, ok := msg.(*api.AuthorizationApprovalPending); decodeErr == nil && ok {
				return shared.ErrRepairApproval
			}
		}
		return shared.ErrRepairRefused
	case connect.CodePermissionDenied, connect.CodeUnauthenticated, connect.CodeInvalidArgument, connect.CodeResourceExhausted:
		return shared.ErrRepairRefused
	default:
		return nil
	}
}
