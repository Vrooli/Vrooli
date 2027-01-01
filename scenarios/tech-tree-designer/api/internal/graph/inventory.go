package graph

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
	graphv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/graph"
)

// ListSystems reads only observations. Planned systems and world assignments are
// separate claims and must never make an absent implementation appear live.
func (s *Service) ListSystems(ctx context.Context) (*graphv1.ListSystemsResponse, error) {
	inv := newInventory()
	if err := inv.readRepository(ctx); err != nil {
		inv.warn("Repository inventory unavailable")
	}
	// Preserve the declarations even when an analyzer rebuild is in progress.
	scanCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	graph, err := s.sourceGraph(scanCtx, SourceRequest{})
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil || graph == nil {
		inv.warn("Imports unavailable from Scenario Dependency Analyzer. Refresh to retry.")
	} else {
		inv.readImports(graph)
	}
	return inv.finish(time.Now().UTC()), nil
}

type inventory struct {
	byID     map[string]*graphv1.SystemItem
	response *graphv1.ListSystemsResponse
}

func newInventory() *inventory {
	return &inventory{byID: make(map[string]*graphv1.SystemItem), response: &graphv1.ListSystemsResponse{}}
}

func (inv *inventory) warn(message string) {
	inv.response.Warnings = append(inv.response.Warnings, message)
}

const resourcePrefix = "resource:"

func (inv *inventory) lookup(id string) *graphv1.SystemItem {
	if item := inv.byID[id]; item != nil {
		return item
	}
	name, resource := strings.CutPrefix(id, resourcePrefix)
	kind := "scenario"
	if resource {
		kind = "resource"
	}
	item := &graphv1.SystemItem{Id: id, Name: displayName(name), Kind: kind, Missing: true}
	inv.byID[id] = item
	return item
}

func (inv *inventory) readRepository(ctx context.Context) error {
	contract, root, err := repocontract.LoadDefaultFromEnvOrCWD()
	if err != nil {
		return err
	}
	targets, err := contract.EnumerateTargets(root)
	if err != nil {
		return err
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer dir.Close()
	for _, target := range targets {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var path string
		id := target.ID
		switch target.Kind {
		case repocontract.TargetKindScenario:
			path, err = contract.ScenarioFile(root, id, string(repocontract.ScenarioPathService))
		case repocontract.TargetKindResource:
			path, err = contract.ResourceFile(root, id, "manifest")
			id = resourcePrefix + id
		default:
			continue
		}
		if err != nil {
			inv.warn("Could not resolve the manifest for " + id)
			continue
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			inv.warn("Invalid manifest path for " + id)
			continue
		}
		data, err := dir.ReadFile(rel)
		if err != nil {
			inv.warn("Could not read " + filepath.ToSlash(rel))
			continue
		}
		inv.readManifest(id, filepath.ToSlash(rel), data)
	}
	return nil
}

type declaration struct {
	Enabled     *bool
	Required    bool
	Description string
}

// Project only public descriptive fields. Manifests may contain unrelated
// environment values and lifecycle commands.
func (inv *inventory) readManifest(id, path string, data []byte) {
	item := inv.lookup(id)
	var name, title, description string
	var declarations, resources map[string]declaration
	if item.Kind == "resource" {
		var m struct {
			Name, Description string
			DisplayName       string `json:"display_name"`
		}
		if json.Unmarshal(data, &m) == nil {
			name, title, description = m.Name, m.DisplayName, m.Description
		}
	} else {
		var m struct {
			Service struct {
				Name, Description, DisplayName string
				Tags                           []string
			}
			Ports        map[string]json.RawMessage
			Dependencies struct {
				Scenarios, Resources map[string]declaration
			}
		}
		if json.Unmarshal(data, &m) == nil {
			name, title, description = m.Service.Name, m.Service.DisplayName, m.Service.Description
			item.Tags = m.Service.Tags
			_, item.HasUi = m.Ports["ui"]
			declarations, resources = m.Dependencies.Scenarios, m.Dependencies.Resources
		}
	}
	if name == "" || name != strings.TrimPrefix(id, resourcePrefix) {
		item.Warnings = append(item.Warnings, "Invalid manifest or mismatched identity at "+path)
		inv.warn(item.Warnings[0])
		return
	}
	item.Missing = false
	item.Name = firstNonEmpty(title, item.Name)
	item.Description = description
	item.Manifest = path
	item.Source = "Repository"
	for group, entries := range map[string]map[string]declaration{"scenarios": declarations, "resources": resources} {
		for slug, d := range entries {
			if slug == "" || (d.Enabled != nil && !*d.Enabled) {
				continue
			}
			to := slug
			if group == "resources" {
				to = resourcePrefix + slug
			} else if !repocontract.IsScenarioSlug(slug) {
				item.Warnings = append(item.Warnings, "Invalid scenario reference in "+path)
				continue
			}
			inv.lookup(to)
			item.Edges = append(item.Edges, &graphv1.SystemEdge{
				To: to, Kind: "declared", Required: d.Required, Description: d.Description,
				Evidence: []string{path + "#/dependencies/" + group + "/" + slug},
			})
		}
	}
}

func (inv *inventory) readImports(graph *graphv1.TechTreeGraph) {
	inv.response.ComputedAt = graph.GetComputedAt()
	// Historical scans may contain hidden worktree copies or other source
	// directories. Only scenario identifiers can participate in assignments.
	invalid := map[string]bool{}
	valid := func(id string) bool {
		if repocontract.IsScenarioSlug(id) {
			return true
		}
		invalid[id] = true
		return false
	}
	for _, n := range graph.GetNodes() {
		if n.GetScenario() != "" && valid(n.GetScenario()) {
			inv.lookup(n.GetScenario()).Scanned = true
		}
	}
	for _, edge := range graph.GetEdges() {
		if edge.GetFromScenario() == "" || edge.GetToScenario() == "" {
			inv.warn("Import without both endpoints")
			continue
		}
		if !valid(edge.FromScenario) || !valid(edge.ToScenario) {
			continue
		}
		item := inv.lookup(edge.FromScenario)
		item.Scanned = true
		inv.lookup(edge.ToScenario).Scanned = true
		entry := &graphv1.SystemEdge{To: edge.ToScenario, Kind: "import"}
		for _, ev := range edge.GetEvidence() {
			origin := firstNonEmpty(ev.GetPath(), ev.GetFromFile())
			dest := firstNonEmpty(ev.GetImportPath(), ev.GetToFile())
			var parts []string
			for _, v := range []string{ev.GetAnalyzer(), origin, dest} {
				if v != "" {
					parts = append(parts, v)
				}
			}
			if len(parts) > 0 {
				entry.Evidence = append(entry.Evidence, strings.Join(parts, " · "))
			}
		}
		slices.Sort(entry.Evidence)
		entry.Evidence = slices.Compact(entry.Evidence)
		item.Edges = append(item.Edges, entry)
	}
	for _, issue := range graph.GetErrors() {
		text := firstNonEmpty(issue.GetSource(), SourceSDA) + " · " + issue.GetMessage()
		if slug := issue.GetScenario(); slug != "" {
			if !valid(slug) {
				continue
			}
			item := inv.lookup(slug)
			item.Warnings = append(item.Warnings, text)
			text = slug + " · " + text
		}
		inv.warn(text)
	}
	if len(invalid) != 0 {
		inv.warn(fmt.Sprintf("Excluded %d invalid scenario identifiers from import scan", len(invalid)))
	}
}

// Fingerprint the public projection in canonical order, excluding timestamps.
// This version changes when the evidence behind a decision changes.
func fingerprint(value any) string {
	data, _ := json.Marshal(value)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func (inv *inventory) finish(now time.Time) *graphv1.ListSystemsResponse {
	r := inv.response
	r.ObservedAt = now.Format(time.RFC3339)
	if r.ComputedAt != "" {
		computed, err := time.Parse(time.RFC3339, r.ComputedAt)
		if err != nil || computed.After(now) || now.Sub(computed) > 5*time.Minute {
			inv.warn("Check import freshness. Analyzer time is outside the five-minute window.")
		}
	}
	declarations, scanned, missing := 0, 0, 0
	for _, item := range inv.byID {
		if item.Missing {
			missing++
			item.Source = "Referenced"
			item.Warnings = append(item.Warnings, "No matching repository manifest")
		} else {
			declarations++
		}
		if item.Scanned {
			scanned++
			item.Source = "Scenario Dependency Analyzer"
			if !item.Missing {
				item.Source = "Repository + " + item.Source
			}
		}
		slices.Sort(item.Warnings)
		slices.SortFunc(item.Edges, func(a, b *graphv1.SystemEdge) int {
			if a.To == b.To {
				return strings.Compare(a.Kind, b.Kind)
			}
			return strings.Compare(a.To, b.To)
		})
		for _, edge := range item.Edges {
			if edge.Kind == "declared" {
				item.Declared = append(item.Declared, edge.To)
			} else {
				item.Imports = append(item.Imports, edge.To)
			}
			item.Dependencies = append(item.Dependencies, edge.To)
		}
		item.Dependencies = slices.Compact(item.Dependencies)
		item.Revision = fingerprint(item)
		r.Systems = append(r.Systems, item)
	}
	slices.SortFunc(r.Systems, func(a, b *graphv1.SystemItem) int { return strings.Compare(a.Id, b.Id) })
	if missing > 0 {
		inv.warn(fmt.Sprintf("%d references lack a matching repository manifest", missing))
	}
	r.Source = fmt.Sprintf("%d manifests · %d in import scan", declarations, scanned)
	slices.Sort(r.Warnings)
	r.Revision = fingerprint(r.Systems)
	return r
}
