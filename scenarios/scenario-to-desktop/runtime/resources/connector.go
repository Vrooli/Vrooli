package resources

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

// A connector is an outbound public connection. Verifying a package, booting
// the terminal or reading status must never start one. Only the reviewed
// grant path requests activation, and only the signed plan selects a binary.
type connectorLaunch struct {
	mu        sync.Mutex
	item      *Item
	authority func() (*credentialauthority.Authority, error)
	lifetime  context.Context
	cancel    context.CancelFunc
}

func (c *connectorLaunch) shutdown() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancel != nil {
		c.cancel()
	}
	c.item = nil
}

func (s *ServiceSupervisor) stageConnector(ctx context.Context, item Item, plan *Plan) error {
	if item.Service == nil {
		return errors.New("connector declaration missing")
	}
	if err := verifyService(s.bundleRoot, item); err != nil {
		return err
	}
	c := &s.connector
	c.mu.Lock()
	defer c.mu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.statuses[item.Resource] = ServiceStatus{Resource: item.Resource, Message: "Remote access is off", Observation: ProviderObservation{DeploymentMode: "bundled", ServiceIdentity: item.Resource, Readiness: "deferred"}}
	if c.cancel != nil {
		c.cancel()
		c.item = nil
	}
	if plan.Promotable && plan.ArtifactTrustMode == string(resourcedeployment.ArtifactTrustProduction) {
		c.item = &item
		c.lifetime, c.cancel = context.WithCancel(ctx)
	}
	return nil
}

// ConnectorPort returns only a ready, private listener. Requests cannot set
// arguments, select an executable, or provide a credential identity.
func (s *ServiceSupervisor) ConnectorPort(start bool) (int, error) {
	c := &s.connector
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.item == nil || c.lifetime.Err() != nil {
		return 0, errors.New("production connector unavailable")
	}
	if port := s.connectorPort(); port != 0 || !start {
		return port, nil
	}
	if err := s.launchConnector(c.lifetime, *c.item); err != nil {
		return 0, err
	}
	port := s.connectorPort()
	if port == 0 {
		return 0, errors.New("connector not ready")
	}
	return port, nil
}

func (s *ServiceSupervisor) connectorPort() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st := s.statuses["cloudflared"]
	if st.Running && st.Provider == "managed-private" && st.Observation.Readiness == "ready" {
		return st.Ports["http"]
	}
	return 0
}

func (s *ServiceSupervisor) launchConnector(ctx context.Context, item Item) error {
	id, err := credentialauthority.DesktopIdentity("vrooli/tunnel-manager", s.appDataDir)
	if err != nil {
		return err
	}
	open := s.connector.authority
	if open == nil {
		open = credentialauthority.Default
	}
	authority, err := open()
	if err != nil {
		return errors.New("desktop credential authority unavailable")
	}
	if _, err := authority.Resolve(id, "cloudflare-connector-rotation-intent"); !errors.Is(err, credentialauthority.ErrUnconfigured) {
		return errors.New("verify connector rotation before connecting")
	}
	token, err := authority.Require(id, "cloudflare-connector-token")
	if err != nil {
		return errors.New("complete connector setup before connecting")
	}
	// Keep the readiness deadline inside the IPC client budget. The child
	// itself belongs to the runtime and outlives a successful start request.
	startup, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	return withConnectorToken(item, token, func(prepared Item) error { return s.startOne(ctx, startup, prepared) })
}

// The child reads the token during startup. Retain it only until readiness
// or launch failure, in a fresh private directory outside bundle storage.
func withConnectorToken(item Item, token string, launch func(Item) error) error {
	service := *item.Service
	const flag = "--token-file=${RESOURCE_STATE_DIR}/cloudflare-connector-token"
	if !slices.Equal(service.Arguments, []string{"--no-autoupdate", "--metrics=127.0.0.1:${RESOURCE_PORT_HTTP}", "tunnel", "run", flag}) || service.Bootstrap != nil || service.Config != nil || len(service.HealthChecks) == 0 {
		return errors.New("invalid desktop connector launch contract")
	}
	if strings.TrimSpace(token) == "" {
		return errors.New("empty connector credential")
	}
	dir, err := os.MkdirTemp("", "vrooli-connector-")
	if err != nil {
		return fmt.Errorf("create connector directory: %w", err)
	}
	defer os.RemoveAll(dir)
	if strings.Contains(dir, "$") {
		return errors.New("unsafe connector directory template")
	}
	path := filepath.Join(dir, "token")
	if err := os.WriteFile(path, []byte(token), 0600); err != nil {
		return errors.New("cannot prepare connector credential")
	}
	// A 503 listener is alive but cannot serve the approved address.
	service.HealthChecks = []HealthCheck{{Type: "http", Target: "http://127.0.0.1:${RESOURCE_PORT_HTTP}/ready", ExpectedStatus: []int{200}}}
	service.Arguments = slices.Clone(service.Arguments)
	service.Arguments[len(service.Arguments)-1] = "--token-file=" + path
	item.Service = &service
	return launch(item)
}
