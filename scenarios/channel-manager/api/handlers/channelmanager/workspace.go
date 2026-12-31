package channelmanager

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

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

	var input struct {
		Revision *int64          `json:"revision"`
		State    json.RawMessage `json:"state"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxWorkspaceBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			fail(413, "Workspace exceeds 8 MiB. Reduce embedded media.")
			return
		}
		fail(400, "Expected a JSON workspace with revision and state.")
		return
	}
	if input.Revision == nil || *input.Revision < 0 || decoder.Decode(new(any)) != io.EOF {
		fail(400, "A single workspace with a nonnegative revision is required.")
		return
	}
	if *input.Revision != current.Revision {
		fail(409, core.ErrWorkspaceConflict.Error())
		return
	}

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
	assets, err := after.validate(before, h.clock.Now())
	if err != nil {
		fail(422, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	for asset := range assets {
		if h.assets == nil {
			fail(503, "Asset Studio is unavailable.")
			return
		}
		ref, err := h.assets.ResolveReleasedAsset(ctx, asset)
		if err != nil || ref.ID != asset {
			fail(422, "Verify the released media in Asset Studio before scheduling.")
			return
		}
		disclosure := ref.Disclosure
		if disclosure == "" && ref.AI {
			disclosure = "AI-generated"
		}
		for _, caption := range assets[asset] {
			if !strings.Contains(caption, disclosure) {
				fail(422, "Include the media disclosure in the caption before scheduling.")
				return
			}
		}
	}
	next, err := h.store.SaveWorkspace(r.Context(), core.Workspace{Revision: current.Revision, State: input.State})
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
