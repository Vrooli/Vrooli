package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"workspace-sandbox/internal/types"
)

// Companion services are deliberately declarative. The API accepts only
// known service families and pinned versions; it never accepts images,
// commands, host paths, credentials, or arbitrary network destinations.
type CompanionServiceSpec struct {
	Name         string             `json:"name"`
	Kind         string             `json:"kind"`
	Version      string             `json:"version"`
	Options      map[string]string  `json:"options,omitempty"`
	HTTPFixtures []HTTPMockFixture  `json:"httpFixtures,omitempty"`
	HTTPProfile  *HTTPMockProfile   `json:"httpProfile,omitempty"`
	VirtualAPI   *VirtualAPIProfile `json:"virtualAPI,omitempty"`
}

// VirtualAPIProfile declares exact HTTPS routes under synthetic third-party
// hostnames. Task identity is supplied by the Sandbox lifecycle, never here.
type VirtualAPIProfile struct {
	Hosts  []string          `json:"hosts"`
	Routes []VirtualAPIRoute `json:"routes"`
}

type VirtualAPIRoute struct {
	Host        string `json:"host"`
	Method      string `json:"method"`
	Path        string `json:"path"`
	Query       string `json:"query,omitempty"`
	Status      int    `json:"status"`
	ContentType string `json:"contentType"`
	Body        string `json:"body"`
}

type CompanionServiceState struct {
	Spec               CompanionServiceSpec       `json:"spec"`
	Status             string                     `json:"status"`
	RuntimeID          string                     `json:"runtimeId,omitempty"`
	Address            string                     `json:"address,omitempty"`
	Addresses          map[string]string          `json:"addresses,omitempty"`
	OperationAddresses []HTTPMockOperationAddress `json:"operationAddresses,omitempty"`
	ProfileSHA256      string                     `json:"profileSha256,omitempty"`
	Error              string                     `json:"error,omitempty"`
}

type CompanionRuntime struct {
	ID                 string
	Address            string
	Addresses          map[string]string
	OperationAddresses []HTTPMockOperationAddress
	ProfileSHA256      string
}

// CompanionEvidenceProvider returns content-free runtime evidence while an
// owned companion is still running. It is optional so other companion kinds
// remain fail-closed and do not invent evidence.
type CompanionEvidenceProvider interface {
	RouteHits(context.Context, uuid.UUID, CompanionServiceState) (HTTPMockRouteHitsReceipt, error)
}

type HTTPMockRouteHitsReceipt struct {
	SandboxID          string             `json:"sandboxId"`
	CompanionRuntimeID string             `json:"companionRuntimeId"`
	Status             string             `json:"status"`
	TotalHits          uint64             `json:"totalHits"`
	Routes             []HTTPMockRouteHit `json:"routes"`
}

type HTTPMockRouteHit struct {
	Host        string `json:"host"`
	Method      string `json:"method"`
	Path        string `json:"path"`
	Query       string `json:"query,omitempty"`
	QuerySHA256 string `json:"queryHash,omitempty"`
	Count       uint64 `json:"count"`
}

// CompanionServiceAPI is the provider seam for scenario-owned service
// runtimes. Implementations must isolate each sandbox and make Start
// idempotent for (sandboxID, service name, spec version).
type CompanionServiceAPI interface {
	Start(context.Context, uuid.UUID, CompanionServiceSpec) (CompanionRuntime, error)
	Stop(context.Context, uuid.UUID, CompanionServiceState) error
}

type companionSandboxStore interface {
	Get(context.Context, uuid.UUID) (*types.Sandbox, error)
	UpdateWithVersionCheck(context.Context, *types.Sandbox, int64) error
	LogAuditEvent(context.Context, *types.AuditEvent) error
}

var (
	companionName      = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	companionVersion   = regexp.MustCompile(`^[0-9]+\.[0-9]+(?:\.[0-9]+)?(?:[-+][A-Za-z0-9.-]+)?$`)
	virtualAPIHostname = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
)

func validateVirtualAPIProfile(profile VirtualAPIProfile) error {
	if len(profile.Hosts) == 0 || len(profile.Hosts) > 32 || len(profile.Routes) == 0 || len(profile.Routes) > 512 {
		return errors.New("requires 1..32 hosts and 1..512 exact routes")
	}
	hosts := map[string]bool{}
	for _, raw := range profile.Hosts {
		host := strings.ToLower(strings.TrimSpace(raw))
		reserved := strings.EqualFold(host, "localhost") || net.ParseIP(host) != nil
		for _, suffix := range []string{".localhost", ".local", ".internal", ".test", ".example"} {
			reserved = reserved || strings.HasSuffix(host, suffix)
		}
		if reserved {
			return errors.New("virtual API host must not use localhost, an IP address, or a reserved local suffix")
		}
		if host != raw || !virtualAPIHostname.MatchString(host) {
			return errors.New("host list must contain unique lowercase DNS names")
		}
		if hosts[host] {
			return errors.New("host list must contain unique lowercase DNS names")
		}
		hosts[host] = true
	}
	seen := map[string]bool{}
	total := 0
	for _, route := range profile.Routes {
		host, method, path := strings.ToLower(strings.TrimSpace(route.Host)), strings.ToUpper(strings.TrimSpace(route.Method)), strings.TrimSpace(route.Path)
		if !hosts[host] || !validFixtureMethod(method) || !validFixturePath(path) {
			return errors.New("route host, method or exact path is invalid")
		}
		query, err := normalizeFixtureQuery(route.Query)
		if err != nil {
			return fmt.Errorf("route query: %w", err)
		}
		if route.Status < 200 || route.Status > 599 || (route.Status >= 300 && route.Status < 400) {
			return errors.New("route status is invalid or redirects")
		}
		if route.ContentType != "application/json" && route.ContentType != "text/plain" && route.ContentType != "application/xml" {
			return errors.New("route content type is unsupported")
		}
		if len(route.Body) > 1<<20 {
			return errors.New("route response exceeds 1 MiB")
		}
		total += len(route.Body)
		if total > 8<<20 {
			return errors.New("route responses exceed 8 MiB total")
		}
		if route.ContentType == "application/json" {
			if !json.Valid([]byte(route.Body)) {
				return errors.New("route JSON body is invalid")
			}
			var body any
			_ = json.Unmarshal([]byte(route.Body), &body)
			if err := rejectFixtureSecrets(body); err != nil {
				return err
			}
		}
		if fixtureCredentialValue.MatchString(route.Body) {
			return errors.New("route body contains a credential-shaped value")
		}
		for _, email := range fixtureEmail.FindAllString(route.Body, -1) {
			if !strings.HasSuffix(strings.ToLower(email), ".invalid") {
				return errors.New("route body contains a non-synthetic email address")
			}
		}
		key := host + " " + method + " " + path + "?" + query
		if seen[key] {
			return errors.New("duplicate exact route")
		}
		seen[key] = true
	}
	return nil
}

// PutCompanionServices records a complete, reproducible service declaration.
// A replacement is rejected while any existing service is running.
func (h *Handlers) PutCompanionServices(w http.ResponseWriter, r *http.Request) {
	store, id, ok := h.companionStore(w, r)
	if !ok {
		return
	}
	var input struct {
		Services []CompanionServiceSpec `json:"services"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxCompanionConfigBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		h.JSONError(w, "invalid companion service declaration: "+err.Error(), http.StatusBadRequest)
		return
	}
	states, err := validateCompanionSpecs(input.Services)
	if err != nil {
		h.JSONError(w, err.Error(), http.StatusBadRequest)
		return
	}
	sb, err := store.Get(r.Context(), id)
	if err != nil {
		h.HandleDomainError(w, err)
		return
	}
	if sb.Status != types.StatusActive && sb.Status != types.StatusStopped {
		h.JSONError(w, "companion services can only be declared for active or stopped sandboxes", http.StatusConflict)
		return
	}
	old := readCompanionStates(sb.Metadata)
	for _, state := range old {
		if state.Status == "running" {
			h.JSONError(w, "stop running companion services before replacing the declaration", http.StatusConflict)
			return
		}
	}
	if sb.Metadata == nil {
		sb.Metadata = map[string]interface{}{}
	}
	sb.Metadata["companionServices"] = states
	version := sb.Version
	if err := store.UpdateWithVersionCheck(r.Context(), sb, version); err != nil {
		h.JSONError(w, "sandbox changed while saving companion services; retry with the current sandbox", http.StatusConflict)
		return
	}
	_ = store.LogAuditEvent(r.Context(), &types.AuditEvent{SandboxID: &id, EventType: "companion_services.declared", ActorType: "system", Details: map[string]interface{}{"count": len(states)}})
	h.JSONSuccess(w, map[string]interface{}{"sandboxId": id, "services": states, "version": sb.Version})
}

func (h *Handlers) GetCompanionServices(w http.ResponseWriter, r *http.Request) {
	store, id, ok := h.companionStore(w, r)
	if !ok {
		return
	}
	sb, err := store.Get(r.Context(), id)
	if err != nil {
		h.HandleDomainError(w, err)
		return
	}
	h.JSONSuccess(w, map[string]interface{}{"sandboxId": id, "services": readCompanionStates(sb.Metadata)})
}

// GetCompanionRouteHits returns owner-measured aggregate HTTP mock traffic for
// a running task companion. No request content is available through this API.
func (h *Handlers) GetCompanionRouteHits(w http.ResponseWriter, r *http.Request) {
	store, id, ok := h.companionStore(w, r)
	if !ok {
		return
	}
	name := mux.Vars(r)["name"]
	if !companionName.MatchString(name) {
		h.JSONError(w, "invalid companion name", http.StatusBadRequest)
		return
	}
	sb, err := store.Get(r.Context(), id)
	if err != nil {
		h.HandleDomainError(w, err)
		return
	}
	if sb.Status != types.StatusActive {
		h.JSONError(w, "route evidence requires an active Sandbox", http.StatusConflict)
		return
	}
	var state *CompanionServiceState
	for _, candidate := range readCompanionStates(sb.Metadata) {
		if candidate.Spec.Name == name {
			copy := candidate
			state = &copy
			break
		}
	}
	if state == nil || state.Status != "running" || (state.Spec.Kind != "http-mock" && state.Spec.Kind != "virtual-api") {
		h.JSONError(w, "running HTTP mock companion is not available", http.StatusConflict)
		return
	}
	provider, ok := h.CompanionServices.(CompanionEvidenceProvider)
	if !ok {
		h.JSONError(w, "companion route evidence is unavailable", http.StatusNotImplemented)
		return
	}
	receipt, err := provider.RouteHits(r.Context(), id, *state)
	if err != nil {
		h.JSONError(w, "companion route evidence read failed: "+err.Error(), http.StatusBadGateway)
		return
	}
	if receipt.SandboxID != id.String() || receipt.CompanionRuntimeID != state.RuntimeID || receipt.Status != "available" {
		h.JSONError(w, "companion route evidence owner receipt is invalid", http.StatusBadGateway)
		return
	}
	h.JSONSuccess(w, receipt)
}

func (h *Handlers) StartCompanionService(w http.ResponseWriter, r *http.Request) {
	h.changeCompanionService(w, r, true)
}

func (h *Handlers) StopCompanionService(w http.ResponseWriter, r *http.Request) {
	h.changeCompanionService(w, r, false)
}

// stopSandboxCompanions fences sandbox stop/delete behind owned companion
// cleanup. Each completed stop is persisted before continuing so a partial
// teardown remains visible and retryable after a failure.
func (h *Handlers) stopSandboxCompanions(ctx context.Context, id uuid.UUID) error {
	if h.CompanionStore == nil {
		return nil
	}
	sb, err := h.CompanionStore.Get(ctx, id)
	if err != nil {
		return err
	}
	if sb == nil {
		return nil
	}
	states := readCompanionStates(sb.Metadata)
	for i := range states {
		state := &states[i]
		if state.Status != "running" {
			continue
		}
		if h.CompanionServices == nil {
			return errors.New("companion provider is not configured; cannot safely stop a running companion")
		}
		if err := h.CompanionServices.Stop(ctx, id, *state); err != nil {
			return fmt.Errorf("stop companion %q: %w", state.Spec.Name, err)
		}
		state.Status, state.RuntimeID, state.Address, state.Error = "declared", "", "", ""
		state.Addresses = nil
		state.OperationAddresses = nil
		state.ProfileSHA256 = ""
		if sb.Metadata == nil {
			sb.Metadata = map[string]interface{}{}
		}
		sb.Metadata["companionServices"] = states
		version := sb.Version
		if err := h.CompanionStore.UpdateWithVersionCheck(ctx, sb, version); err != nil {
			return fmt.Errorf("persist stopped companion %q: %w", state.Spec.Name, err)
		}
		_ = h.CompanionStore.LogAuditEvent(ctx, &types.AuditEvent{SandboxID: &id, EventType: "companion_services.stopped", ActorType: "system", Details: map[string]interface{}{"name": state.Spec.Name, "reason": "sandbox_lifecycle"}})
	}
	return nil
}

func (h *Handlers) changeCompanionService(w http.ResponseWriter, r *http.Request, start bool) {
	store, id, ok := h.companionStore(w, r)
	if !ok {
		return
	}
	if h.CompanionServices == nil {
		h.JSONError(w, "companion service provider is not configured", http.StatusServiceUnavailable)
		return
	}
	sb, err := store.Get(r.Context(), id)
	if err != nil {
		h.HandleDomainError(w, err)
		return
	}
	if sb.Status != types.StatusActive && sb.Status != types.StatusStopped {
		h.JSONError(w, "companion service lifecycle requires an active or stopped sandbox", http.StatusConflict)
		return
	}
	name := mux.Vars(r)["name"]
	states := readCompanionStates(sb.Metadata)
	index := -1
	for i := range states {
		if states[i].Spec.Name == name {
			index = i
			break
		}
	}
	if index < 0 {
		h.JSONError(w, "companion service is not declared", http.StatusNotFound)
		return
	}
	state := &states[index]
	if start {
		if state.Status == "running" {
			h.JSONSuccess(w, state)
			return
		}
		runtime, err := h.CompanionServices.Start(r.Context(), id, state.Spec)
		if err != nil {
			h.JSONError(w, "companion service start failed: "+err.Error(), http.StatusBadGateway)
			return
		}
		state.Status, state.RuntimeID, state.Address, state.Error = "running", runtime.ID, runtime.Address, ""
		state.Addresses = runtime.Addresses
		state.OperationAddresses = runtime.OperationAddresses
		state.ProfileSHA256 = runtime.ProfileSHA256
	} else {
		if state.Status != "running" {
			h.JSONSuccess(w, state)
			return
		}
		if err := h.CompanionServices.Stop(r.Context(), id, *state); err != nil {
			h.JSONError(w, "companion service stop failed: "+err.Error(), http.StatusBadGateway)
			return
		}
		state.Status, state.RuntimeID, state.Address, state.Error = "declared", "", "", ""
		state.Addresses = nil
		state.OperationAddresses = nil
		state.ProfileSHA256 = ""
	}
	if sb.Metadata == nil {
		sb.Metadata = map[string]interface{}{}
	}
	sb.Metadata["companionServices"] = states
	version := sb.Version
	if err := store.UpdateWithVersionCheck(r.Context(), sb, version); err != nil {
		if start {
			_ = h.CompanionServices.Stop(r.Context(), id, *state)
		}
		h.JSONError(w, "sandbox changed during companion service lifecycle; retry after reconciliation", http.StatusConflict)
		return
	}
	event := "companion_services.started"
	if !start {
		event = "companion_services.stopped"
	}
	_ = store.LogAuditEvent(r.Context(), &types.AuditEvent{SandboxID: &id, EventType: event, ActorType: "system", Details: map[string]interface{}{"name": name}})
	h.JSONSuccess(w, state)
}

func (h *Handlers) companionStore(w http.ResponseWriter, r *http.Request) (companionSandboxStore, uuid.UUID, bool) {
	store := h.CompanionStore
	if store == nil {
		h.JSONError(w, "sandbox storage does not support companion service declarations", http.StatusServiceUnavailable)
		return nil, uuid.Nil, false
	}
	id, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		h.JSONError(w, "invalid sandbox id", http.StatusBadRequest)
		return nil, uuid.Nil, false
	}
	return store, id, true
}

func validateCompanionSpecs(specs []CompanionServiceSpec) ([]CompanionServiceState, error) {
	if len(specs) > 16 {
		return nil, errors.New("at most 16 companion services may be declared")
	}
	seen := map[string]bool{}
	states := make([]CompanionServiceState, 0, len(specs))
	for _, spec := range specs {
		spec.Name, spec.Kind, spec.Version = strings.TrimSpace(spec.Name), strings.ToLower(strings.TrimSpace(spec.Kind)), strings.TrimSpace(spec.Version)
		if !companionName.MatchString(spec.Name) {
			return nil, fmt.Errorf("invalid service name %q", spec.Name)
		}
		if seen[spec.Name] {
			return nil, fmt.Errorf("duplicate service name %q", spec.Name)
		}
		seen[spec.Name] = true
		if !companionVersion.MatchString(spec.Version) {
			return nil, fmt.Errorf("service %q requires a pinned numeric version", spec.Name)
		}
		if spec.Kind != "postgres" && spec.Kind != "redis" && spec.Kind != "http-mock" && spec.Kind != "virtual-api" {
			return nil, fmt.Errorf("unsupported service kind %q; allowed kinds: postgres, redis, http-mock, virtual-api", spec.Kind)
		}
		if len(spec.Options) > 8 {
			return nil, fmt.Errorf("service %q has too many options", spec.Name)
		}
		if spec.Kind == "http-mock" {
			if spec.HTTPProfile != nil {
				if len(spec.HTTPFixtures) != 0 {
					return nil, fmt.Errorf("service %q must use either httpProfile or httpFixtures, not both", spec.Name)
				}
				profile, _, err := NormalizeHTTPMockProfile(*spec.HTTPProfile)
				if err != nil {
					return nil, fmt.Errorf("service %q profile: %w", spec.Name, err)
				}
				spec.HTTPProfile = &profile
			} else if err := ValidateHTTPMockFixtures(spec.HTTPFixtures); err != nil {
				return nil, fmt.Errorf("service %q fixtures: %w", spec.Name, err)
			}
		} else if spec.Kind == "virtual-api" {
			if spec.VirtualAPI == nil || len(spec.HTTPFixtures) != 0 || spec.HTTPProfile != nil {
				return nil, fmt.Errorf("service %q must declare only a virtualAPI profile", spec.Name)
			}
			if err := validateVirtualAPIProfile(*spec.VirtualAPI); err != nil {
				return nil, fmt.Errorf("service %q virtual API profile: %w", spec.Name, err)
			}
		} else if len(spec.HTTPFixtures) != 0 || spec.HTTPProfile != nil || spec.VirtualAPI != nil {
			return nil, fmt.Errorf("service %q cannot declare HTTP fixtures for kind %s", spec.Name, spec.Kind)
		}
		for key, value := range spec.Options {
			if !regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`).MatchString(key) || len(value) > 256 {
				return nil, fmt.Errorf("service %q has an invalid option", spec.Name)
			}
			allowedOptions := map[string]map[string]bool{
				"postgres":  {"database": true},
				"redis":     {"database": true},
				"http-mock": {"fixture": true}, "virtual-api": {},
			}
			if !allowedOptions[spec.Kind][key] {
				return nil, fmt.Errorf("service %q option %q is not supported for %s", spec.Name, key, spec.Kind)
			}
			if !regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`).MatchString(value) {
				return nil, fmt.Errorf("service %q option %q must be a simple identifier", spec.Name, key)
			}
			if strings.Contains(strings.ToLower(key), "password") || strings.Contains(strings.ToLower(key), "token") || strings.Contains(strings.ToLower(key), "secret") || strings.Contains(strings.ToLower(key), "credential") {
				return nil, fmt.Errorf("service %q options must not contain credentials", spec.Name)
			}
		}
		states = append(states, CompanionServiceState{Spec: spec, Status: "declared"})
	}
	return states, nil
}

func readCompanionStates(metadata map[string]interface{}) []CompanionServiceState {
	if metadata == nil || metadata["companionServices"] == nil {
		return []CompanionServiceState{}
	}
	b, err := json.Marshal(metadata["companionServices"])
	if err != nil {
		return []CompanionServiceState{}
	}
	var states []CompanionServiceState
	if json.Unmarshal(b, &states) != nil || states == nil {
		return []CompanionServiceState{}
	}
	return states
}
