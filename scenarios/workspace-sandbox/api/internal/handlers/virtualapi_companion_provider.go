package handlers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
)

type N8NVirtualAPIReceipt struct {
	SandboxID          string   `json:"sandboxId"`
	CompanionRuntimeID string   `json:"companionRuntimeId"`
	Aliases            []string `json:"aliases"`
	Port               int      `json:"port"`
	ProfileFingerprint string   `json:"profileFingerprintSha256"`
	RouteCount         int      `json:"routeCount"`
	NoEgressVerified   bool     `json:"noEgressVerified"`
	Status             string   `json:"status"`
}
type N8NVirtualAPIRouteHit struct {
	Host        string `json:"host"`
	Method      string `json:"method"`
	Path        string `json:"path"`
	QuerySHA256 string `json:"queryHash"`
	Count       uint64 `json:"count"`
}
type N8NVirtualAPIHitsReceipt struct {
	SandboxID          string                  `json:"sandboxId"`
	CompanionRuntimeID string                  `json:"companionRuntimeId"`
	Status             string                  `json:"status"`
	TotalHits          uint64                  `json:"totalHits"`
	Routes             []N8NVirtualAPIRouteHit `json:"routes"`
}
type virtualAPIContract struct {
	TaskID string            `json:"taskId"`
	Hosts  []string          `json:"hosts"`
	Routes []virtualAPIRoute `json:"routes"`
}
type virtualAPIRoute struct {
	Host        string `json:"host"`
	Method      string `json:"method"`
	Path        string `json:"path"`
	Query       string `json:"query,omitempty"`
	Status      int    `json:"status"`
	ContentType string `json:"contentType"`
	Body        []byte `json:"body"`
}

type N8NVirtualAPIOwner interface {
	StartVirtualAPIContract(context.Context, string, []byte) (N8NVirtualAPIReceipt, error)
	StopVirtualAPI(context.Context, string, string) (N8NVirtualAPIReceipt, error)
	ReadVirtualAPIHits(context.Context, string, string) (N8NVirtualAPIHitsReceipt, error)
}

type N8NVirtualAPIServiceProvider struct{ Owner N8NVirtualAPIOwner }

func (p N8NVirtualAPIServiceProvider) Start(ctx context.Context, sandboxID uuid.UUID, spec CompanionServiceSpec) (CompanionRuntime, error) {
	if p.Owner == nil {
		return CompanionRuntime{}, errors.New("n8n virtual API owner is unavailable")
	}
	if spec.Kind != "virtual-api" || spec.VirtualAPI == nil || !companionName.MatchString(spec.Name) || !companionVersion.MatchString(spec.Version) {
		return CompanionRuntime{}, errors.New("virtual API declaration kind, name, version or profile is invalid")
	}
	if err := validateVirtualAPIProfile(*spec.VirtualAPI); err != nil {
		return CompanionRuntime{}, fmt.Errorf("validate virtual API profile: %w", err)
	}
	contract := virtualAPIContract{TaskID: sandboxID.String(), Hosts: spec.VirtualAPI.Hosts, Routes: make([]virtualAPIRoute, 0, len(spec.VirtualAPI.Routes))}
	for _, route := range spec.VirtualAPI.Routes {
		contract.Routes = append(contract.Routes, virtualAPIRoute{Host: route.Host, Method: route.Method, Path: route.Path, Query: route.Query, Status: route.Status, ContentType: route.ContentType, Body: []byte(route.Body)})
	}
	encoded, err := json.Marshal(contract)
	if err != nil {
		return CompanionRuntime{}, fmt.Errorf("encode virtual API contract: %w", err)
	}
	receipt, err := p.Owner.StartVirtualAPIContract(ctx, sandboxID.String(), encoded)
	if err != nil {
		return CompanionRuntime{}, err
	}
	expected := append([]string(nil), spec.VirtualAPI.Hosts...)
	for i := range expected {
		expected[i] = strings.ToLower(strings.TrimSpace(expected[i]))
	}
	sort.Strings(expected)
	if receipt.SandboxID != sandboxID.String() || receipt.Status != "attached" || !receipt.NoEgressVerified || receipt.Port != 443 || !ownerCompanionRuntimeID.MatchString(receipt.CompanionRuntimeID) || !equalSorted(expected, receipt.Aliases) || receipt.RouteCount != len(spec.VirtualAPI.Routes) {
		if ownerCompanionRuntimeID.MatchString(receipt.CompanionRuntimeID) {
			_, _ = p.Owner.StopVirtualAPI(ctx, sandboxID.String(), receipt.CompanionRuntimeID)
		}
		return CompanionRuntime{}, errors.New("n8n owner returned an invalid virtual API attachment receipt")
	}
	addresses := make(map[string]string, len(expected))
	for _, host := range expected {
		addresses[host] = fmt.Sprintf("https://%s:%d", host, receipt.Port)
	}
	return CompanionRuntime{ID: receipt.CompanionRuntimeID, Addresses: addresses, ProfileSHA256: receipt.ProfileFingerprint}, nil
}

func (p N8NVirtualAPIServiceProvider) Stop(ctx context.Context, sandboxID uuid.UUID, state CompanionServiceState) error {
	if p.Owner == nil || state.Spec.Kind != "virtual-api" || !ownerCompanionRuntimeID.MatchString(strings.TrimSpace(state.RuntimeID)) {
		return errors.New("valid running virtual API companion is required for cleanup")
	}
	receipt, err := p.Owner.StopVirtualAPI(ctx, sandboxID.String(), state.RuntimeID)
	if err != nil {
		return err
	}
	if receipt.SandboxID != sandboxID.String() || receipt.CompanionRuntimeID != state.RuntimeID || receipt.Status != "stopped" {
		return errors.New("n8n owner returned an invalid virtual API stop receipt")
	}
	return nil
}

func (p N8NVirtualAPIServiceProvider) RouteHits(ctx context.Context, sandboxID uuid.UUID, state CompanionServiceState) (HTTPMockRouteHitsReceipt, error) {
	if p.Owner == nil || state.Spec.Kind != "virtual-api" || !ownerCompanionRuntimeID.MatchString(strings.TrimSpace(state.RuntimeID)) {
		return HTTPMockRouteHitsReceipt{}, errors.New("valid running virtual API companion is required for route evidence")
	}
	receipt, err := p.Owner.ReadVirtualAPIHits(ctx, sandboxID.String(), state.RuntimeID)
	if err != nil {
		return HTTPMockRouteHitsReceipt{}, err
	}
	if receipt.SandboxID != sandboxID.String() || receipt.CompanionRuntimeID != state.RuntimeID || receipt.Status != "running" {
		return HTTPMockRouteHitsReceipt{}, errors.New("n8n owner returned invalid virtual API route evidence")
	}
	routes := make([]HTTPMockRouteHit, 0, len(receipt.Routes))
	var total uint64
	allowedHosts := map[string]bool{}
	allowedRoutes := map[string]bool{}
	for _, host := range state.Spec.VirtualAPI.Hosts {
		allowedHosts[strings.ToLower(strings.TrimSpace(host))] = true
	}
	for _, declared := range state.Spec.VirtualAPI.Routes {
		query, queryErr := normalizeFixtureQuery(declared.Query)
		if queryErr != nil {
			return HTTPMockRouteHitsReceipt{}, errors.New("declared virtual API query became invalid")
		}
		hash := sha256.Sum256([]byte(query))
		key := strings.ToLower(strings.TrimSpace(declared.Host)) + " " + strings.ToUpper(strings.TrimSpace(declared.Method)) + " " + strings.TrimSpace(declared.Path) + " " + hex.EncodeToString(hash[:])
		allowedRoutes[key] = true
	}
	for _, route := range receipt.Routes {
		key := route.Host + " " + route.Method + " " + route.Path + " " + route.QuerySHA256
		if !allowedHosts[route.Host] || !allowedRoutes[key] || !validFixtureMethod(route.Method) || !validFixturePath(route.Path) || len(route.QuerySHA256) != 64 || func() bool { _, err := hex.DecodeString(route.QuerySHA256); return err != nil }() || ^uint64(0)-total < route.Count {
			return HTTPMockRouteHitsReceipt{}, errors.New("n8n owner returned invalid virtual API route identity or counter")
		}
		routes = append(routes, HTTPMockRouteHit{Host: route.Host, Method: route.Method, Path: route.Path, QuerySHA256: route.QuerySHA256, Count: route.Count})
		total += route.Count
	}
	if len(routes) == 0 || total != receipt.TotalHits {
		return HTTPMockRouteHitsReceipt{}, errors.New("virtual API route evidence total does not match route counters")
	}
	return HTTPMockRouteHitsReceipt{SandboxID: receipt.SandboxID, CompanionRuntimeID: receipt.CompanionRuntimeID, Status: "available", TotalHits: total, Routes: routes}, nil
}

type N8NVirtualAPICLI struct{ N8NHTTPMockCLI }

func (c N8NVirtualAPICLI) StartVirtualAPIContract(ctx context.Context, sandboxID string, contract []byte) (N8NVirtualAPIReceipt, error) {
	if c.Binary == "" {
		return N8NVirtualAPIReceipt{}, errors.New("vrooli control-plane executable is not configured")
	}
	if len(contract) == 0 || len(contract) > MaxCompanionConfigBytes {
		return N8NVirtualAPIReceipt{}, errors.New("virtual API contract exceeds owner input bound")
	}
	output, err := c.run(ctx, contract, "resource", "n8n", "runtime", "virtual-api-start", "--sandbox-id", sandboxID, "--contract-stdin", "--json")
	if err != nil {
		return N8NVirtualAPIReceipt{}, err
	}
	var receipt N8NVirtualAPIReceipt
	if err := json.Unmarshal(output, &receipt); err != nil {
		return N8NVirtualAPIReceipt{}, fmt.Errorf("decode virtual API owner receipt: %w", err)
	}
	return receipt, nil
}

func (c N8NVirtualAPICLI) StopVirtualAPI(ctx context.Context, sandboxID, runtimeID string) (N8NVirtualAPIReceipt, error) {
	output, err := c.run(ctx, nil, "resource", "n8n", "runtime", "virtual-api-stop", "--sandbox-id", sandboxID, "--companion-runtime-id", runtimeID, "--json")
	if err != nil {
		return N8NVirtualAPIReceipt{}, err
	}
	var receipt N8NVirtualAPIReceipt
	if err := json.Unmarshal(output, &receipt); err != nil {
		return N8NVirtualAPIReceipt{}, fmt.Errorf("decode virtual API stop receipt: %w", err)
	}
	return receipt, nil
}

func (c N8NVirtualAPICLI) ReadVirtualAPIHits(ctx context.Context, sandboxID, runtimeID string) (N8NVirtualAPIHitsReceipt, error) {
	output, err := c.run(ctx, nil, "resource", "n8n", "runtime", "virtual-api-hits", "--sandbox-id", sandboxID, "--companion-runtime-id", runtimeID, "--json")
	if err != nil {
		return N8NVirtualAPIHitsReceipt{}, err
	}
	var receipt N8NVirtualAPIHitsReceipt
	if err := json.Unmarshal(output, &receipt); err != nil {
		return N8NVirtualAPIHitsReceipt{}, fmt.Errorf("decode virtual API route-hit evidence: %w", err)
	}
	return receipt, nil
}

var _ CompanionServiceAPI = N8NVirtualAPIServiceProvider{}
var _ N8NVirtualAPIOwner = N8NVirtualAPICLI{}
