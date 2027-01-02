package review

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"time"

	atlas "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas"
	graph "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/graph"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/review"
)

// Inventory is the observed provider directory. Authored links and client
// claims about a provider never enter this projection.
type Inventory interface {
	ListSystems(context.Context) (*graph.ListSystemsResponse, error)
}

type object map[string]any

func (o object) text(key string) string {
	value, _ := o[key].(string)
	return value
}

func (o object) owners(key string) ([]string, error) {
	raw, ok := o[key].([]any)
	if !ok || len(raw) > 200 {
		return nil, invalid("supply a bounded %s list", key)
	}
	names := make([]string, 0, len(raw))
	for _, v := range raw {
		id, _ := v.(string)
		if id == "" || slices.Contains(names, id) {
			return nil, invalid("provider identities must be distinct and nonempty")
		}
		names = append(names, id)
	}
	return names, nil
}

type assignment struct {
	id, target, targetName, relation, rationale string
	providers, successors                       []string
	versions                                    map[string]any
	retiring                                    bool
}

func readAssignment(before, after object) (assignment, error) {
	a := assignment{id: after.text("id"), target: after.text("target"), relation: after.text("relation"), rationale: after.text("rationale")}
	if before.text("status") != "draft" || before.text("type") != "assignment" || after.text("status") != "accepted" || strings.TrimSpace(a.rationale) == "" || a.target == "" {
		return a, denied("accept a saved Connect provider decision with a reason")
	}
	a.targetName = after.text("targetName")
	_, hasAuthor := after["author"].(string)
	revision, _ := after["worldRevision"].(float64)
	if _, err := time.Parse(time.RFC3339, after.text("createdAt")); err != nil || !hasAuthor || revision < 1 || revision != float64(uint32(revision)) || a.targetName == "" {
		return a, invalid("a provider choice must identify the saved decision, target and world revision")
	}
	before["status"] = "accepted"
	if !reflect.DeepEqual(before, after) {
		return a, denied("the decision differs from its saved draft. Revise the provider choice in Connect")
	}
	var err error
	if a.providers, err = after.owners("providers"); err != nil {
		return a, err
	}
	if a.successors, err = after.owners("successors"); err != nil {
		return a, err
	}
	a.versions, _ = after["versions"].(map[string]any)
	if a.versions == nil || len(a.versions) != len(a.providers)+len(a.successors) {
		return a, precondition("pin each provider and successor to its observed revision")
	}
	gap, ok := after["unresolved"].(bool)
	if _, present := after["unresolved"]; present && !ok {
		return a, invalid("invalid replacement gap")
	}
	n := len(a.providers)
	if a.relation != "replace" && (gap || len(a.successors) > 0) {
		return a, invalid("only replacements can name successors or an unresolved gap")
	}
	switch a.relation {
	case "reuse":
		if n != 1 {
			return a, invalid("reuse requires one provider")
		}
	case "compose", "merge":
		if n < 2 {
			return a, invalid("composition and merge require at least two providers")
		}
	case "replace", "prune", "archive", "separate":
		a.retiring = true
		if n == 0 || (a.relation == "replace" && gap == (len(a.successors) > 0)) {
			return a, invalid("specify departing providers and any replacement or gap")
		}
		for _, id := range a.successors {
			if slices.Contains(a.providers, id) {
				return a, invalid("a departing provider cannot also be its successor")
			}
		}
	case "build":
		if n != 0 {
			return a, invalid("new builds cannot claim a provider")
		}
	default:
		return a, invalid("unknown provider relationship")
	}
	return a, nil
}

type linkChange struct {
	before, after object
	remove        bool
}

// Compare the entire selected delta to the exact saved assignment. Call once
// for review and again for new effects. Receipt lookups use the original
// request and never require today's provider evidence.
func (s *Service) checkMappings(ctx context.Context, p *pb.Proposal, req *atlas.CommitWorldRequest) error {
	decisions := map[string]assignment{}
	changes := map[string]linkChange{}
	for _, change := range req.Changes {
		if change.Kind != "connection" && change.Kind != "decision" {
			continue
		}
		entry := entryAt(p, "atlas/"+change.Kind+"/"+change.Id)
		if entry == nil || !slices.Contains(p.Selection.Paths, entry.Path) {
			return denied("mapping outside reviewed selection")
		}
		raw, err := s.pinned(ctx, entry.BaseDigest)
		if err != nil {
			return err
		}
		var before, after object
		if raw != "" && json.Unmarshal([]byte(raw), &before) != nil {
			return precondition("invalid pinned mapping")
		}
		if !change.Remove && json.Unmarshal([]byte(change.Json), &after) != nil {
			return invalid("invalid proposed mapping")
		}
		if change.Kind == "connection" {
			if before.text("status") == "accepted" || after.text("status") == "accepted" || change.Remove {
				changes[change.Id] = linkChange{before, after, change.Remove}
			}
			continue
		}
		if before.text("type") == "assignment" && before.text("status") == "accepted" {
			return denied("an accepted decision is historical. Propose a successor in Connect")
		}
		if after.text("type") != "assignment" || after.text("status") != "accepted" {
			continue
		}
		a, err := readAssignment(before, after)
		if err != nil {
			return err
		}
		if _, dup := decisions[a.target]; dup {
			return invalid("select one decision per target")
		}
		decisions[a.target] = a
	}
	if len(decisions) == 0 {
		if len(changes) != 0 {
			return denied("review each provider link with its saved Connect decision")
		}
		return nil
	}
	owners := map[string]*graph.SystemItem{}
	needsOwners := false
	for _, a := range decisions {
		needsOwners = needsOwners || len(a.providers) > 0
	}
	if needsOwners {
		if s.inventory == nil {
			return precondition("observed provider directory unavailable")
		}
		result, err := s.inventory.ListSystems(ctx)
		if err != nil || result == nil {
			return precondition("refresh the provider directory before accepting this decision")
		}
		for _, item := range result.Systems {
			if item == nil || item.Missing || item.Manifest == "" || item.Revision == "" {
				continue
			}
			if _, dup := owners[item.Id]; dup {
				return precondition("provider identity is ambiguous")
			}
			owners[item.Id] = item
		}
	}
	for _, a := range decisions {
		for _, id := range slices.Concat(a.providers, a.successors) {
			owner := owners[id]
			if owner == nil || a.versions[id] != owner.Revision {
				return precondition("provider %s is missing or has changed. Refresh and revise in Connect", id)
			}
		}
		if err := s.matchAssignment(ctx, req, a, owners, changes); err != nil {
			return err
		}
	}
	if len(changes) > 0 {
		return denied("provider changes exceed the reviewed assignment")
	}
	return nil
}

func (s *Service) matchAssignment(ctx context.Context, req *atlas.CommitWorldRequest, a assignment, owners map[string]*graph.SystemItem, changes map[string]linkChange) error {
	tile, err := s.world.LoadWorld(ctx, &atlas.LoadWorldRequest{WorldId: req.WorldId, Revision: req.ExpectedRevision, Kind: "tile", Id: a.target})
	var subject object
	if err != nil || len(tile.Documents) != 1 || json.Unmarshal([]byte(tile.Documents[0].Json), &subject) != nil || subject.text("name") != a.targetName {
		return precondition("the provider decision's target is missing or has changed. Revise it in Connect")
	}
	for _, change := range req.Changes {
		if change.Kind == "tile" && change.Id == a.target {
			return precondition("review changes to the target before deciding on its providers")
		}
	}
	query := &atlas.LoadWorldRequest{WorldId: req.WorldId, Revision: req.ExpectedRevision, Kind: "connection", Target: a.target, Limit: 500}
	existing := map[string]object{}
	for {
		page, err := s.world.LoadWorld(ctx, query)
		if err != nil {
			return precondition("unable to check existing provider links")
		}
		for _, doc := range page.Documents {
			var link object
			if json.Unmarshal([]byte(doc.Json), &link) != nil {
				return precondition("invalid prior provider link")
			}
			if link.text("status") != "proposed" && link.text("status") != "accepted" {
				continue
			}
			id := link.text("system")
			if existing[id] != nil {
				return precondition("resolve duplicate links for this target before reviewing")
			}
			existing[id] = link
		}
		if page.NextCursor == "" {
			break
		}
		query.Cursor = page.NextCursor
	}
	next := a.providers
	relation := a.relation
	if a.retiring {
		next = a.successors
		relation = "compose"
		if len(next) == 1 {
			relation = "reuse"
		}
	}
	for system, prior := range existing {
		if slices.Contains(next, system) || (a.retiring && !slices.Contains(a.providers, system)) {
			continue
		}
		id := prior.text("id")
		delta, ok := changes[id]
		if !ok || !delta.remove || !reflect.DeepEqual(prior, delta.before) {
			return denied("include the exact displaced provider links in this review")
		}
		delete(changes, id)
	}
	for _, id := range next {
		key := ""
		for candidate, c := range changes {
			if c.after.text("system") == id && c.after.text("target") == a.target {
				key = candidate
				break
			}
		}
		if key == "" {
			return denied("missing a provider link selected by the decision")
		}
		change := changes[key]
		if !reflect.DeepEqual(change.before, existing[id]) {
			return denied("cannot repurpose a different provider link")
		}
		expected := existing[id]
		if expected == nil {
			expected = object{}
		}
		expected["id"] = key
		expected["system"] = id
		expected["target"] = a.target
		expected["status"] = "accepted"
		expected["relation"] = relation
		expected["rationale"] = a.rationale
		expected["revision"] = owners[id].Revision
		expected["decision"] = a.id
		previous, _ := expected["evidence"].([]any)
		var evidence []any
		for _, v := range append(previous, owners[id].Manifest) {
			if !slices.Contains(evidence, v) {
				evidence = append(evidence, v)
			}
		}
		expected["evidence"] = evidence
		if !reflect.DeepEqual(expected, change.after) {
			return denied("provider identity, evidence or relation differs from the reviewed decision")
		}
		delete(changes, key)
	}
	return nil
}
