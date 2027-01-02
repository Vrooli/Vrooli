package browsertargets

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
)

type ExtensionActionRequest struct {
	ExtensionID string         `json:"extension_id"`
	Action      string         `json:"action"`
	Args        map[string]any `json:"args,omitempty"`
}

type ExtensionActionResponse struct {
	Result json.RawMessage `json:"result"`
}

func (s *Service) ExtensionAction(ctx context.Context, owner string, id uuid.UUID, token string, action ExtensionActionRequest) (ExtensionActionResponse, error) {
	var response ExtensionActionResponse
	if action.ExtensionID == "" || action.Action == "" || len(action.ExtensionID) > 128 || len(action.Action) > 128 {
		return response, ErrInvalid
	}
	err := s.withControl(ctx, owner, id, token, func(state *runtimeTarget) error {
		result, err := state.browser.WorkspaceExtensionAction(ctx, action.ExtensionID, action.Action, action.Args)
		if err != nil {
			return ErrUnavailable
		}
		response.Result = result
		return nil
	})
	return response, err
}
