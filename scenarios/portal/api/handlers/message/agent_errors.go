package message

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"portal/internal/agentchat"
	"portal/internal/chat"
	"portal/internal/integrations/agentmanager"
)

// Keep the owner's status, but never return its details, headers or error text.
func agentRunError(err error) *connect.Error {
	var rpc *connect.Error
	var approval *agentmanager.AuthorizationApprovalPendingError
	var missing chat.ErrNotFound
	var code connect.Code
	switch {
	case errors.As(err, &approval):
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("Agent action requires operator approval."))
	case errors.As(err, &rpc):
		code = rpc.Code()
	case errors.Is(err, agentmanager.ErrCreateCaller):
		code = connect.CodeUnauthenticated
	case errors.Is(err, context.Canceled):
		code = connect.CodeCanceled
	case errors.Is(err, context.DeadlineExceeded):
		code = connect.CodeDeadlineExceeded
	case errors.Is(err, agentmanager.ErrStopUnconfirmed), errors.Is(err, agentmanager.ErrUnavailable):
		code = connect.CodeUnavailable
	case errors.As(err, &missing):
		code = connect.CodeNotFound
	case errors.Is(err, chat.ErrInvalidInput), errors.Is(err, agentchat.ErrNoAgentPrompt):
		code = connect.CodeInvalidArgument
	default:
		code = connect.CodeInternal
	}
	message := map[connect.Code]string{
		connect.CodeUnauthenticated:  "Sign in with an account authorized to use Agent Manager.",
		connect.CodePermissionDenied: "This account cannot perform that agent action.",
		connect.CodeUnavailable:      "Agent Manager could not confirm the result.",
		connect.CodeNotFound:         "Agent Manager could not find the requested run.",
		connect.CodeDeadlineExceeded: "The agent request timed out.",
		connect.CodeCanceled:         "The agent request was canceled.",
		connect.CodeInvalidArgument:  "The agent request is invalid.",
	}[code]
	if message == "" {
		message = "The agent request failed."
	}
	return connect.NewError(code, errors.New(message))
}

func agentStreamError(err error) (string, string) {
	if errors.Is(err, agentchat.ErrAgentImagesUnsupported) {
		return "agent_images_unsupported", "the selected agent does not support image context"
	}
	var approval *agentmanager.AuthorizationApprovalPendingError
	public := agentRunError(err)
	if errors.As(err, &approval) {
		return "agent_approval_pending", public.Message()
	}
	event := map[connect.Code]string{
		connect.CodeUnauthenticated:  "agent_authorization_required",
		connect.CodePermissionDenied: "agent_permission_denied",
		connect.CodeUnavailable:      "agent_manager_unavailable",
		connect.CodeNotFound:         "agent_run_not_found",
		connect.CodeDeadlineExceeded: "agent_deadline_exceeded",
		connect.CodeCanceled:         "agent_canceled",
		connect.CodeInvalidArgument:  "agent_request_invalid",
	}[public.Code()]
	if event == "" {
		event = "agent_manager_run_failed"
	}
	return event, public.Message()
}
