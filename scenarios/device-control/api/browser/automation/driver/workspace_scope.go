package driver

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

const workspaceControlHeader = "X-BAS-Workspace-Control"

type workspaceControlKey struct{}

// WithWorkspaceControl binds a private provider request to one BAS owner turn.
func WithWorkspaceControl(ctx context.Context, controlID string) context.Context {
	return context.WithValue(ctx, workspaceControlKey{}, controlID)
}

func setWorkspaceControl(req *http.Request) {
	if controlID, _ := req.Context().Value(workspaceControlKey{}).(string); controlID != "" {
		req.Header.Set(workspaceControlHeader, controlID)
	}
}

type WorkspaceScope struct {
	ControlID            string    `json:"control_id"`
	Origins              []string  `json:"origins"`
	View                 bool      `json:"view"`
	ExpiresAt            time.Time `json:"expires_at"`
	RequireCurrentOrigin bool      `json:"require_current_origin,omitempty"`
}

func (c *Client) SetWorkspaceScope(ctx context.Context, sessionID, executionID, leaseID string, sequence uint64, scope *WorkspaceScope) error {
	headers := make(http.Header)
	setSessionOwnerHeaders(headers, executionID, leaseID)
	return c.postWithHeaders(ctx, fmt.Sprintf("/session/%s/workspace-scope", url.PathEscape(sessionID)), struct {
		Sequence uint64          `json:"sequence"`
		Scope    *WorkspaceScope `json:"scope"`
	}{sequence, scope}, nil, headers)
}
