package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/cli-core/cliutil"
)

var errAgentIdentityInvalid = errors.New("agent identity token is invalid")

type agentIdentity struct {
	PrincipalID string
	RunID       string
	WorkspaceID string
	// Tool and Project are the signed facts that name the planet the run
	// belongs to: the harness (tool) and its conversation (project). Both may
	// be empty for a token minted before the claim existed, in which case the
	// run keeps its own principal and no planet is inferred.
	Tool    string
	Project string
}

type agentIdentityVerifier struct {
	baseURL string
	client  *http.Client
}

type agentIdentityVerifyResponse struct {
	Valid  bool `json:"valid"`
	Claims *struct {
		RunID          string            `json:"run_id"`
		WorkspaceID    string            `json:"workspace_id"`
		ConversationID string            `json:"conversation_id"`
		ProfileKey     string            `json:"profile_key"`
		Meta           map[string]string `json:"meta"`
	} `json:"claims"`
}

func newAgentIdentityVerifierFromEnv() *agentIdentityVerifier {
	return &agentIdentityVerifier{
		baseURL: strings.TrimRight(strings.TrimSpace(os.Getenv("SECRETS_MANAGER_AGENT_MANAGER_URL")), "/"),
		client:  &http.Client{Timeout: 5 * time.Second},
	}
}

func (v *agentIdentityVerifier) Verify(ctx context.Context, token string) (agentIdentity, error) {
	return v.verify(ctx, token, "")
}

func (v *agentIdentityVerifier) VerifyForWorkspace(ctx context.Context, token, workspace string) (agentIdentity, error) {
	return v.verify(ctx, token, strings.TrimSpace(workspace))
}

func (v *agentIdentityVerifier) verify(ctx context.Context, token, expectedWorkspace string) (agentIdentity, error) {
	if v == nil || strings.TrimSpace(token) == "" {
		return agentIdentity{}, errAgentIdentityInvalid
	}
	baseURL, err := v.endpoint()
	if err != nil {
		return agentIdentity{}, err
	}
	body, err := json.Marshal(map[string]string{"token": token})
	if err != nil {
		return agentIdentity{}, errAgentIdentityInvalid
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/v1/identity/verify", bytes.NewReader(body))
	if err != nil {
		return agentIdentity{}, errAgentIdentityInvalid
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := v.client.Do(req)
	if err != nil {
		return agentIdentity{}, fmt.Errorf("%w: agent-manager verification unavailable", errAgentIdentityInvalid)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return agentIdentity{}, errAgentIdentityInvalid
	}
	var result agentIdentityVerifyResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return agentIdentity{}, errAgentIdentityInvalid
	}
	return result.identity(expectedWorkspace)
}

func (result agentIdentityVerifyResponse) identity(expectedWorkspace string) (agentIdentity, error) {
	if !result.Valid || result.Claims == nil {
		return agentIdentity{}, errAgentIdentityInvalid
	}
	runID, err := uuid.Parse(strings.TrimSpace(result.Claims.RunID))
	if err != nil || runID == uuid.Nil {
		return agentIdentity{}, errAgentIdentityInvalid
	}
	workspace, err := result.workspace(expectedWorkspace)
	if err != nil {
		return agentIdentity{}, err
	}
	// The tool (harness) and the project (the conversation the run belongs to)
	// are the signed facts that name the planet, so two runs of the same tool
	// on the same project meet on the same planet. Either may be absent on an
	// older token; the run then keeps its own principal.
	tool := strings.TrimSpace(result.Claims.ProfileKey)
	if tool == "" {
		tool = strings.TrimSpace(result.Claims.Meta["harness_kind"])
	}
	project := strings.TrimSpace(result.Claims.ConversationID)
	if project == "" {
		project = strings.TrimSpace(result.Claims.Meta["conversation_id"])
	}
	return agentIdentity{PrincipalID: "agent-run:" + runID.String(), RunID: runID.String(), WorkspaceID: workspace, Tool: tool, Project: project}, nil
}

func (result agentIdentityVerifyResponse) workspace(expectedWorkspace string) (string, error) {
	workspace := strings.TrimSpace(result.Claims.WorkspaceID)
	if workspace == "" {
		workspace = strings.TrimSpace(result.Claims.Meta["workspace_id"])
	}
	if workspace == "" && (expectedWorkspace == "" || expectedWorkspace == "local") {
		// Locally attached agents carry no workspace claim. The HTTP boundary
		// defaults an omitted workspace header to the local workspace, so match
		// that exact default without widening attributed workspaces.
		workspace = "local"
	}
	if expectedWorkspace != "" && workspace == "" {
		return "", errAgentIdentityInvalid
	}
	if expectedWorkspace != "" && workspace != expectedWorkspace {
		return "", errAgentIdentityInvalid
	}
	return workspace, nil
}

func (v *agentIdentityVerifier) endpoint() (string, error) {
	baseURL := v.baseURL
	if baseURL == "" {
		port := strings.TrimSpace(cliutil.DetectPortFromVrooli("agent-manager", "API_PORT")())
		if port == "" {
			return "", fmt.Errorf("%w: agent-manager API port is unavailable", errAgentIdentityInvalid)
		}
		baseURL = "http://127.0.0.1:" + port
	}
	return baseURL, nil
}
