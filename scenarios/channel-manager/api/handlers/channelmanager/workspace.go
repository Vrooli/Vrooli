package channelmanager

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"channel-manager/handlers/settings"
	core "channel-manager/internal/channelmanager"
	"channel-manager/internal/module"

	"github.com/vrooli/api-core/endpoints"
)

var workspaceEndpoints = []module.EndpointDescriptor{
	{ID: "channel_manager_planner_preview", Path: "/api/v1/workspace/planner", Method: http.MethodGet, Summary: "Preview publishing reminders for Personal Planner", Category: "channel-manager", RESTException: endpoints.BrowserRESTException("Preview the saved campaign schedule before sharing it.")},
	{ID: "channel_manager_planner_sync", Path: "/api/v1/workspace/planner", Method: http.MethodPost, Summary: "Copy publishing reminders to Personal Planner", Category: "channel-manager", RESTException: endpoints.BrowserRESTException("Use the reviewed campaign revision to update private reminders.")},
	{ID: "channel_manager_workspace_read", Path: "/api/v1/workspace", Method: http.MethodGet, Summary: "Read the current campaign, preferences and revision", Category: "channel-manager", RESTException: endpoints.BrowserRESTException("Loads the browser workspace document for onboarding and subsequent visits.")},
	{ID: "channel_manager_workspace_save", Path: "/api/v1/workspace", Method: http.MethodPut, Summary: "Validate and save a campaign against its current revision", Category: "channel-manager", RESTException: endpoints.BrowserRESTException("Persists the browser workspace document with conditional replacement.")},
}

const maxWorkspaceBytes = 8 << 20

func (h *api) workspace(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	fail := func(status int, message string) { writeJSON(w, status, map[string]string{"error": message}) }
	current, err := h.store.LoadWorkspace(r.Context())
	if err != nil {
		fail(500, "Workspace unavailable. Try again.")
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, 200, current)
		return
	}

	input, err := decodeWorkspace(w, r)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			fail(413, "Workspace exceeds 8 MiB. Reduce embedded media.")
		} else {
			fail(400, err.Error())
		}
		return
	}
	if input.Revision != current.Revision {
		fail(409, core.ErrWorkspaceConflict.Error())
		return
	}
	h.updateWorkspace(w, r, current, input)
}

func decodeWorkspace(w http.ResponseWriter, r *http.Request) (core.Workspace, error) {
	var input struct {
		Revision *int64          `json:"revision"`
		State    json.RawMessage `json:"state"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxWorkspaceBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return core.Workspace{}, tooLarge
		}
		return core.Workspace{}, errors.New("Expected a JSON workspace with revision and state.")
	}
	if input.Revision == nil || *input.Revision < 0 || decoder.Decode(new(any)) != io.EOF {
		return core.Workspace{}, errors.New("A single workspace with a nonnegative revision is required.")
	}
	return core.Workspace{Revision: *input.Revision, State: input.State}, nil
}

func (h *api) updateWorkspace(w http.ResponseWriter, r *http.Request, current, input core.Workspace) {
	fail := func(status int, message string) { writeJSON(w, status, map[string]string{"error": message}) }
	var before, after workspaceDocument
	if current.State != nil && json.Unmarshal(current.State, &before) != nil {
		fail(500, "Stored workspace could not be read.")
		return
	}
	if json.Unmarshal(input.State, &after) != nil {
		fail(400, "Invalid campaign or preference fields.")
		return
	}
	if err := settings.ValidatePreferences(input.State); err != nil {
		fail(422, err.Error())
		return
	}
	if err := after.validate(before, h.clock.Now()); err != nil {
		fail(422, err.Error())
		return
	}
	next, err := h.saveCampaign(r.Context(), before, after, input)
	if errors.Is(err, errReplyAccess) {
		fail(403, err.Error())
		return
	}
	if errors.Is(err, core.ErrWorkspaceConflict) {
		fail(409, err.Error())
		return
	}
	if err != nil {
		fail(500, "Could not save workspace. Try again.")
		return
	}
	notifyWorkspace(r.Context(), before, after, next.Revision)
	writeJSON(w, 200, next)
}

var errReplyAccess = errors.New("Check the original conversation")

func (h *api) saveCampaign(ctx context.Context, before, after workspaceDocument, next core.Workspace) (core.Workspace, error) {
	guard, err := h.replyGuard(ctx, before, after)
	if err != nil {
		return core.Workspace{}, fmt.Errorf("%w. %s", errReplyAccess, err)
	}
	if guard == nil {
		return h.store.SaveWorkspace(ctx, next)
	}
	if err := h.store.Commit(ctx, guard, &next); err != nil {
		if errors.Is(err, core.ErrLedgerConflict) {
			return core.Workspace{}, core.ErrWorkspaceConflict
		}
		return core.Workspace{}, err
	}
	next.Revision++
	return next, nil
}
