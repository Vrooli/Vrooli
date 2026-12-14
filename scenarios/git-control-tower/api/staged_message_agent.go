package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"git-control-tower/internal/policygate"
	"git-control-tower/internal/stagedmessages"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/provenance"
	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
	ampb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	"github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain/domainconnect"
)

const (
	stagedMessageWorkflowKey     = "git-control-tower/staged-message"
	stagedMessageDeepWorkflowKey = "git-control-tower/staged-message-deep"
	// AM validates workflow input through its 64 KiB structured-value boundary.
	// The complete subject stays in the existing GCT job; only this projection
	// crosses the workflow boundary and becomes model context.
	stagedMessageMaxWorkflowInputBytes = 56 << 10
	stagedMessageMaxPromptBytes        = 48 << 10
)

type stagedMessageWorkflowAPI interface {
	StartWorkflowExecution(context.Context, *connect.Request[apipb.StartWorkflowExecutionRequest]) (*connect.Response[apipb.WorkflowExecutionResponse], error)
	GetWorkflowExecution(context.Context, *connect.Request[apipb.GetWorkflowExecutionRequest]) (*connect.Response[apipb.WorkflowExecutionResponse], error)
	GetWorkflowExecutionTrace(context.Context, *connect.Request[apipb.GetWorkflowExecutionTraceRequest]) (*connect.Response[apipb.GetWorkflowExecutionTraceResponse], error)
	GetWorkflowExecutionResult(context.Context, *connect.Request[apipb.GetWorkflowExecutionResultRequest]) (*connect.Response[apipb.WorkflowExecutionResponse], error)
	WaitWorkflowExecution(context.Context, *connect.Request[apipb.WaitWorkflowExecutionRequest]) (*connect.Response[apipb.WaitWorkflowExecutionResponse], error)
	CancelWorkflowExecution(context.Context, *connect.Request[apipb.WorkflowExecutionOperationRequest]) (*connect.Response[apipb.WorkflowExecutionOperationResponse], error)
}

type stagedMessageSearchAPI interface {
	SearchConversations(context.Context, *connect.Request[ampb.SearchConversationsRequest]) (*connect.Response[ampb.SearchConversationsResponse], error)
}

type stagedMessageAgent struct {
	resolve      func(context.Context) (string, error)
	httpClient   *http.Client
	workflow     func(string) stagedMessageWorkflowAPI
	search       func(string) stagedMessageSearchAPI
	repository   func(context.Context, string) (string, error)
	searchBudget time.Duration
	inventory    func(context.Context, string, string, string, string) (map[int]bool, error)
	evidence     func(context.Context, string, string, string, string) (map[int]bool, error)
	childRun     func(context.Context, string) (*ampb.Run, error)
}

func newStagedMessageProvider(s *Server) stagedmessages.Provider {
	client := s.agentManagerClient
	if client == nil {
		client = NewAgentManagerClient(70 * time.Second)
	}
	httpClient := client.httpClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 70 * time.Second}
	}
	forwardingClient := *httpClient
	transport := httpClient.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	forwardingClient.Transport = provenance.ForwardingTransport{Base: transport}
	httpClient = &forwardingClient
	return &stagedMessageAgent{
		httpClient: httpClient,
		inventory: func(ctx context.Context, job, repo, digest, execution string) (map[int]bool, error) {
			if s.stagedMessages == nil {
				return nil, errors.New("durable evidence owner unavailable")
			}
			return s.stagedMessages.InventoryEligibility(ctx, job, repo, digest, execution)
		},
		evidence: func(ctx context.Context, job, repo, digest, execution string) (map[int]bool, error) {
			if s.stagedMessages == nil {
				return nil, errors.New("durable evidence owner unavailable")
			}
			return s.stagedMessages.EvidenceEligibility(ctx, job, repo, digest, execution)
		},
		resolve: client.resolveBaseURL,
		workflow: func(base string) stagedMessageWorkflowAPI {
			return apiconnect.NewAgentManagerServiceClient(httpClient, base)
		},
		childRun: func(ctx context.Context, runID string) (*ampb.Run, error) {
			response, err := client.GetRun(ctx, runID)
			if err != nil {
				return nil, err
			}
			return response.GetRun(), nil
		},
		search: func(base string) stagedMessageSearchAPI {
			return domainconnect.NewConversationSearchServiceClient(httpClient, base)
		},
		repository: func(ctx context.Context, id string) (string, error) {
			repo, err := s.resolveRepoForConnect(ctx, id, "")
			if err != nil {
				return "", err
			}
			root, err := filepath.EvalSymlinks(repo.Path)
			if err != nil {
				return "", fmt.Errorf("resolve registered checkout: %w", err)
			}
			return filepath.Abs(root)
		},
	}
}

func (p *stagedMessageAgent) Readiness(ctx context.Context) stagedmessages.ProviderReadiness {
	unknown := stagedmessages.ProviderReadiness{Provider: "workspace-sandbox", State: "unknown", Known: false, Message: "Workspace Sandbox readiness could not be confirmed."}
	if p == nil || p.resolve == nil || p.httpClient == nil {
		return unknown
	}
	readCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	base, err := p.resolve(readCtx)
	if err != nil || strings.TrimSpace(base) == "" {
		return unknown
	}
	request, err := http.NewRequestWithContext(readCtx, http.MethodGet, strings.TrimRight(base, "/")+"/api/v1/provider-readiness", nil)
	if err != nil {
		return unknown
	}
	for name, values := range policygate.VerifiedOwnerHeaders(ctx) {
		for _, value := range values {
			request.Header.Add(name, value)
		}
	}
	response, err := p.httpClient.Do(request)
	if err != nil {
		return unknown
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return unknown
	}
	var readiness stagedmessages.ProviderReadiness
	if err := json.NewDecoder(io.LimitReader(response.Body, 8<<10)).Decode(&readiness); err != nil {
		return unknown
	}
	if readiness.Provider != "workspace-sandbox" || !readiness.Known || (readiness.State != "open" && readiness.State != "closed") || readiness.ObservedAt == nil || readiness.ObservedAt.IsZero() {
		return unknown
	}
	if age := time.Since(*readiness.ObservedAt); age < -time.Minute || age > 30*time.Second {
		return unknown
	}
	return readiness
}

func stagedMessageRequest[T any](ctx context.Context, msg *T) *connect.Request[T] {
	req := connect.NewRequest(msg)
	for name, values := range policygate.VerifiedOwnerHeaders(ctx) {
		req.Header()[name] = append([]string(nil), values...)
	}
	// Verified agent credentials use api-core's request-context forwarding
	// transport. Never substitute the server's own agent identity or grant.
	return req
}
