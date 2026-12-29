// Package agent delegates deployment investigations to Agent Manager. The
// owner retains the task, run, audit record, and any proposed file changes.
package agent

import (
	"context"
	"net/http"
	"time"

	site "deployment-manager/handlers/shops"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/discovery"
	manager "github.com/vrooli/vrooli/packages/agentmanager-client-go"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
)

type address string

func (a address) ResolveBaseURL(context.Context) (string, error) { return string(a), nil }

// Only these generated procedures may receive the operator's proof. Each
// client is pinned to the discovered loopback address and its exact RPC.
type boundClients map[string]*authn.LocalClient

func (clients boundClients) Do(r *http.Request) (*http.Response, error) {
	client := clients[r.URL.Path]
	if client == nil {
		return nil, authn.ErrCapability
	}
	return client.Do(r)
}

type owner struct {
	vault   func(*http.Request) (string, error)
	observe func(context.Context, string) site.AgentObservation
	setup   *Setup
	auth    authn.Config
	review  func(*http.Request) (string, error)
	resolve func(context.Context, string) (string, error)
}

func (o owner) connect(r *http.Request) (manager.Service, error) {
	addr, err := o.resolve(r.Context(), "agent-manager")
	if err != nil {
		return nil, err
	}
	procedures := []string{rpc.AgentManagerServiceGetRunByTagProcedure, rpc.AgentManagerServiceGetRunProcedure}
	if r.Method == http.MethodPost {
		procedures = []string{rpc.AgentManagerServiceCreateTaskProcedure, rpc.AgentManagerServiceGetTaskProcedure, rpc.AgentManagerServiceCreateRunProcedure}
	} else if r.Method == http.MethodDelete {
		procedures = append(procedures, rpc.AgentManagerServiceStopRunProcedure)
	}
	clients := boundClients{}
	for _, procedure := range procedures {
		capability := "agent-manager:write"
		if procedure == rpc.AgentManagerServiceGetRunByTagProcedure || procedure == rpc.AgentManagerServiceGetTaskProcedure || procedure == rpc.AgentManagerServiceGetRunProcedure {
			capability = "agent-manager:read"
		}
		client, err := o.auth.LocalClientFor(r, "agent-manager", procedure, capability, func(context.Context, string) (string, error) { return addr, nil })
		if err != nil {
			return nil, err
		}
		clients[procedure] = client
		addr = client.BaseURL()
	}
	return manager.NewWithResolver(15*time.Second, address(addr), manager.WithHTTPClient(clients)).Connect(r.Context())
}

func ownerLink(scenario string) func(*http.Request) (string, error) {
	return func(r *http.Request) (string, error) {
		return discovery.DefaultResolver().OwnerUIResolver(r)(r.Context(), scenario)
	}
}

func newOwner(auth authn.Config) owner {
	return owner{auth: auth, observe: site.ObserveForAgent, resolve: discovery.ResolveScenarioURLDefault, review: ownerLink("agent-manager"), vault: ownerLink("secrets-manager")}
}
