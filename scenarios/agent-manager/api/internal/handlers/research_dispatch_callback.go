package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"agent-manager/internal/orchestration"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/servicetoken"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

const researchDeskApprovalPath = "/api/v1/research/managed-dispatch/approval"

const (
	researchDeskCallbackPrincipal  = "agent-manager-research-desk"
	researchDeskCallbackCredential = "scenario-authenticator/service-principal/" + researchDeskCallbackPrincipal + "/research-desk"
)

// ResearchDispatchCallback carries Agent Manager's own identity to the Desk.
type ResearchDispatchCallback struct {
	ResolveURL    func(context.Context) (string, error)
	Authorization func(context.Context) (string, error)
}

func NewResearchDispatchCallback() *ResearchDispatchCallback {
	tokens := servicetoken.New(servicetoken.Config{
		Name: researchDeskCallbackPrincipal,
		Credential: func(context.Context) (string, error) {
			store, err := credentialauthority.Default()
			if err != nil {
				return "", err
			}
			id, err := credentialauthority.ParseIdentity(researchDeskCallbackCredential)
			if err != nil {
				return "", err
			}
			return store.Require(id, "credential")
		},
		Expect:       servicetoken.ExpectIdentity(researchDeskCallbackPrincipal, "scenario-authenticator:research-desk", "research-desk:read"),
		MinRemaining: servicetoken.DefaultRefreshMargin,
	})
	return &ResearchDispatchCallback{
		ResolveURL: func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "research-desk")
		},
		Authorization: tokens.Authorization,
	}
}

func (c *ResearchDispatchCallback) endpoint(ctx context.Context) (string, string, error) {
	if c == nil || c.ResolveURL == nil || c.Authorization == nil {
		return "", "", fmt.Errorf("Research Desk callback is unavailable")
	}
	base, err := c.ResolveURL(ctx)
	if err != nil {
		return "", "", err
	}
	proof, err := c.Authorization(ctx)
	if err != nil {
		return "", "", err
	}
	if !strings.HasPrefix(proof, "Bearer ") || strings.TrimSpace(strings.TrimPrefix(proof, "Bearer ")) == "" {
		return "", "", fmt.Errorf("Research Desk callback requires the Agent Manager service credential")
	}
	return strings.TrimRight(base, "/") + researchDeskApprovalPath, proof, nil
}

func (c *ResearchDispatchCallback) Ready(ctx context.Context) error {
	_, _, err := c.endpoint(ctx)
	return err
}

type boundResearchDispatchCallback struct {
	client *ResearchDispatchCallback
	id     uuid.UUID
}

func (c *ResearchDispatchCallback) Approver(callbackID uuid.UUID) orchestration.ResearchDispatchApprover {
	return boundResearchDispatchCallback{client: c, id: callbackID}
}

var researchDispatchCallbackHTTP = &http.Client{
	Timeout:       10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (c boundResearchDispatchCallback) CheckResearchDispatch(ctx context.Context, req orchestration.ResearchDispatchRequest) (orchestration.ResearchDispatchApproval, error) {
	var approval orchestration.ResearchDispatchApproval
	if c.id == uuid.Nil {
		return approval, fmt.Errorf("Research Desk callback requires an active request ID")
	}
	endpoint, auth, err := c.client.endpoint(ctx)
	if err != nil {
		return approval, err
	}
	body, err := json.Marshal(struct {
		orchestration.ResearchDispatchRequest
		CallbackID uuid.UUID `json:"callback_id"`
	}{req, c.id})
	if err != nil {
		return approval, err
	}
	call, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return approval, err
	}
	call.Header.Set("Authorization", auth)
	call.Header.Set("Content-Type", "application/json")
	resp, err := researchDispatchCallbackHTTP.Do(call)
	if err != nil {
		return approval, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return approval, fmt.Errorf("Research Desk callback returned HTTP %d", resp.StatusCode)
	}
	decoder := json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 5<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&approval); err != nil {
		return orchestration.ResearchDispatchApproval{}, err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return orchestration.ResearchDispatchApproval{}, fmt.Errorf("expected one Research Desk approval")
	}
	return approval, nil
}
