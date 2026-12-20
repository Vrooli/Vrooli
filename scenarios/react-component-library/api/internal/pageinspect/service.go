// Package pageinspect joins a canonical BAS UX capture to consumer-resolved source.
package pageinspect

import (
	"github.com/vrooli/api-core/browsercapture"

	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	pagev1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/page"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/structpb"
)

//go:embed resolve.mjs
var resolverScript string

var scenarioName = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

type Service struct {
	RepoRoot   string
	ResolveURL func(context.Context, string, string) (string, error)
	HTTPClient *http.Client
}

type outline struct {
	Schema      string           `json:"schema"`
	Nodes       []outlineNode    `json:"nodes"`
	Unsupported []outlineSurface `json:"unsupported"`
}
type outlineNode struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Tag      string `json:"tag"`
	Role     string `json:"role"`
	Name     string `json:"name"`
	Text     string `json:"text"`
	Level    int    `json:"level"`
	Selector string `json:"selector"`
	Rect     any    `json:"rect"`
	Disabled bool   `json:"disabled"`
}
type outlineSurface struct {
	Surface string `json:"surface"`
	Reason  string `json:"reason"`
}
type componentIdentity struct {
	Selector   string `json:"selector"`
	Asset      string `json:"asset"`
	Version    string `json:"version"`
	Stamp      string `json:"stamp"`
	SourceSlot string `json:"source_slot,omitempty"`
}
type identityArtifact struct {
	Schema       string              `json:"schema"`
	ElementCount uint32              `json:"element_count"`
	StampedCount uint32              `json:"stamped_count"`
	Components   []componentIdentity `json:"components"`
}

func (s Service) Inspect(ctx context.Context, req *pagev1.InspectRequest) (*pagev1.InspectResponse, error) {
	route, err := url.Parse(req.Route)
	if !scenarioName.MatchString(req.Scenario) || err != nil || route.IsAbs() || route.Host != "" || !strings.HasPrefix(req.Route, "/") || strings.HasPrefix(req.Route, "//") || strings.ContainsAny(route.Path, "*:\\") {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("inspect needs a scenario slug and a concrete same-origin route"))
	}
	if len(req.WaitSelector) > 512 {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("wait selector must be at most 512 characters"))
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	resolve := s.ResolveURL
	if resolve == nil {
		resolve = discovery.ResolveScenarioURL
	}
	ui, err := resolve(ctx, req.Scenario, "UI_PORT")
	if err != nil {
		return nil, fmt.Errorf("resolve running UI: %w", err)
	}
	owner := browsercapture.Owner(55 * time.Second)
	bas, client := owner.BaseURL, owner.HTTP
	if s.ResolveURL != nil {
		bas, err = resolve(ctx, "device-control", "API_PORT")
		if err != nil {
			return nil, fmt.Errorf("resolve Device Control: %w", err)
		}
		client = &http.Client{Timeout: 55 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	if s.HTTPClient != nil {
		client = s.HTTPClient
	}
	archive := browsercapture.Client{BaseURL: bas, HTTP: client}
	raw, err := archive.Capture(ctx, "scenario", browsercapture.ScenarioRequest{Scenario: req.Scenario, Route: req.Route, WaitSelector: req.WaitSelector, Theme: "light", Width: 1280, Height: 800})
	if err != nil {
		return nil, err
	}
	manifest, err := browsercapture.Decode(raw)
	if err != nil {
		return nil, err
	}
	if manifest.GetSource().GetKind() != "scenario" || manifest.Source.Scenario != req.Scenario || manifest.Source.Route != browsercapture.RedactedRoute(req.Route) {
		return nil, fmt.Errorf("capture source does not match the requested page")
	}
	present := map[string]bool{}
	for _, artifact := range manifest.Artifacts {
		present[artifact.GetKind()] = true
	}
	readArtifact := func(kind string) ([]byte, error) { return archive.Artifact(ctx, manifest, kind, 5<<20) }
	outlineBytes, err := readArtifact("outline")
	if err != nil {
		return nil, err
	}
	var pageOutline outline
	if err := json.Unmarshal(outlineBytes, &pageOutline); err != nil || pageOutline.Schema != "bas-agent-outline/v1" {
		return nil, fmt.Errorf("BAS outline artifact is invalid")
	}
	var identities identityArtifact
	if present["component-identity"] {
		identityBytes, err := readArtifact("component-identity")
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(identityBytes, &identities); err != nil || identities.Schema != "bas-component-identity/v1" {
			return nil, fmt.Errorf("BAS component identity artifact is invalid")
		}
	} else if manifest.Lenses["L4"].GetStatus() == "present" {
		return nil, fmt.Errorf("BAS marked L4 present but omitted its component identity artifact")
	}
	requests := map[string]map[string]string{}
	for _, identity := range identities.Components {
		if identity.Asset != "" {
			requests[identity.Asset+"@"+identity.Version] = map[string]string{"asset": identity.Asset, "version": identity.Version}
		}
	}
	sources, err := s.resolveSources(ctx, requests)
	if err != nil {
		return nil, err
	}
	safeTarget := strings.TrimRight(ui, "/") + browsercapture.RedactedRoute(req.Route)
	result := &pagev1.InspectResponse{Scenario: req.Scenario, Route: browsercapture.RedactedRoute(req.Route), Url: safeTarget, ExecutionId: manifest.Id}
	if present["pixels"] {
		path, _, err := browsercapture.ArtifactPath(manifest, "pixels", 20<<20)
		if err != nil {
			return nil, err
		}
		result.ScreenshotUrl = strings.TrimRight(bas, "/") + browsercapture.Path + "bundles/" + path
	}
	identityBySelector := map[string]componentIdentity{}
	for _, identity := range identities.Components {
		identityBySelector[identity.Selector] = identity
	}
	root := &pagev1.PageNode{Source: &pagev1.AssetSource{Status: "unstamped"}}
	root.Observation, _ = structpb.NewStruct(map[string]any{"kind": "outline", "schema": pageOutline.Schema})
	for _, node := range pageOutline.Nodes {
		result.NodeCount++
		observation := map[string]any{"id": node.ID, "kind": node.Kind, "tag": node.Tag, "role": node.Role, "name": node.Name, "text": node.Text, "selector": node.Selector, "rect": node.Rect, "disabled": node.Disabled}
		if node.Level != 0 {
			observation["level"] = node.Level
		}
		child := &pagev1.PageNode{Source: &pagev1.AssetSource{Status: "unstamped"}}
		if identity, ok := identityBySelector[node.Selector]; ok {
			result.StampedCount++
			observation["data"] = map[string]any{"rclAsset": identity.Asset, "rclVersion": identity.Version, "rclStamp": identity.Stamp, "rclSourceSlot": identity.SourceSlot}
			child.Source = sources[identity.Asset+"@"+identity.Version]
			if child.Source == nil {
				return nil, fmt.Errorf("source resolver omitted stamp %s@%s", identity.Asset, identity.Version)
			}
			if child.Source.Status == "resolved" {
				result.ResolvedCount++
			}
		}
		child.Observation, err = structpb.NewStruct(observation)
		if err != nil {
			return nil, err
		}
		root.Children = append(root.Children, child)
	}
	result.Tree = root
	if result.StampedCount > result.ResolvedCount {
		result.Warnings = append(result.Warnings, "Some stamped nodes could not resolve; inspect their source reasons.")
	}
	for lens, value := range manifest.Lenses {
		if value.Status != "present" {
			result.Warnings = append(result.Warnings, fmt.Sprintf("BAS %s lens %s: %s", lens, value.Status, value.Reason))
		}
	}
	if len(pageOutline.Unsupported) > 0 {
		result.Warnings = append(result.Warnings, fmt.Sprintf("BAS outline reports %d unsupported page surface(s).", len(pageOutline.Unsupported)))
	}
	return result, nil
}

func (s Service) resolveSources(ctx context.Context, requests map[string]map[string]string) (map[string]*pagev1.AssetSource, error) {
	result := map[string]*pagev1.AssetSource{}
	if len(requests) == 0 {
		return result, nil
	}
	input := make([]map[string]string, 0, len(requests))
	for _, request := range requests {
		input = append(input, request)
	}
	raw, _ := json.Marshal(input)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "--input-type=module", "-e", resolverScript, "--", "page-inspect", s.RepoRoot)
	cmd.Stdin = bytes.NewReader(raw)
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("resolve library stamps: %w", err)
	}
	var rows map[string]json.RawMessage
	if err := json.Unmarshal(output, &rows); err != nil {
		return nil, err
	}
	for key, row := range rows {
		source := &pagev1.AssetSource{}
		if err := protojson.Unmarshal(row, source); err != nil {
			return nil, err
		}
		result[key] = source
	}
	return result, nil
}
