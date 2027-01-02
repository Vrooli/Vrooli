package atlas

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"tech-tree-designer/internal/ontology"

	repo "github.com/vrooli/repo-contract-go"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas"
)

//go:embed learning.json
var learningJSON []byte

//go:embed links.json
var linksJSON []byte

//go:embed portfolio.json
var portfolioJSON []byte

//go:embed direction.json
var directionJSON []byte

// Initialize creates each starting world at most once. Reading another
// ontology snapshot later is an explicit creation, never a destructive sync.
func (s *Service) Initialize(ctx context.Context) error {
	tx, err := s.writer(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, seed := range []struct{ id, name, description string }{
		{"learning", "Learning systems", "Explore 100 proposed applications for learning. Markets, releases and connections are working assumptions."},
		{"repository", "Repository ontology", "A local ontology snapshot. Existing links remain proposals until reviewed."},
		{"atlas", "Atlas direction", "Explore why Atlas exists, which assumptions need evidence and what to test next."},
	} {
		var exists bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM atlas_world WHERE id=?)`, seed.id).Scan(&exists); err != nil {
			return err
		}
		if exists {
			continue
		}
		var docs []*pb.Change
		switch seed.id {
		case "learning":
			docs, err = learningSeed()
		case "atlas":
			docs, err = appendRecords(nil, directionJSON)
		case "repository":
			docs, err = ontologySnapshot(ctx, tx, true)
		}
		if err != nil {
			return fmt.Errorf("prepare %s: %w", seed.name, err)
		}
		req := &pb.CreateWorldRequest{Name: seed.name, Description: seed.description, RequestId: "seed-" + seed.id}
		digest, err := requestDigest(req)
		if err != nil {
			return err
		}
		if _, err = s.create(ctx, tx, seed.id, req, digest, "Initialized "+seed.name, docs); err != nil {
			return fmt.Errorf("create %s: %w", seed.name, err)
		}
	}
	return tx.Commit()
}

func learningSeed() ([]*pb.Change, error) {
	var docs []*pb.Change
	for kind, source := range map[string][]byte{"tile": learningJSON, "connection": linksJSON} {
		var records []json.RawMessage
		if err := json.Unmarshal(source, &records); err != nil {
			return nil, err
		}
		for _, r := range records {
			var key struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(r, &key); err != nil {
				return nil, err
			}
			docs = append(docs, &pb.Change{Kind: kind, Id: key.ID, Json: string(r)})
		}
	}
	return appendRecords(docs, portfolioJSON)
}

func appendRecords(docs []*pb.Change, source []byte) ([]*pb.Change, error) {
	var records []struct {
		Kind, ID string
		Data     json.RawMessage
	}
	if err := json.Unmarshal(source, &records); err != nil {
		return nil, err
	}
	for _, r := range records {
		docs = append(docs, &pb.Change{Kind: r.Kind, Id: r.ID, Json: string(r.Data)})
	}
	return docs, nil
}

func macroTopology() (ontology.TopologyImport, error) {
	root, err := repo.FindRepoRootFromEnvOrCWD()
	if err != nil {
		return ontology.TopologyImport{}, err
	}
	path, err := repo.ResolveScenarioPath(root, "tech-tree-designer")
	if err != nil {
		return ontology.TopologyImport{}, err
	}
	data, err := os.ReadFile(filepath.Join(path, "data", "seed", "macro_topology.json"))
	if err != nil {
		return ontology.TopologyImport{}, err
	}
	return ontology.ParseTopology(data)
}

// Preserve original keys, classification, typed edges and timestamps. Display
// levels describe position only. A fourth level cannot make a legacy link a
// verified implementation. Unplaceable facts stay inspectable in quarantine.
func ontologySnapshot(ctx context.Context, tx *sql.Tx, fallback bool) ([]*pb.Change, error) {
	legacy := ontology.NewSQLiteRepository(tx)
	caps, err := legacy.ListCapabilities(ctx, ontology.CapabilityFilter{})
	if err != nil {
		return nil, err
	}
	edges, err := legacy.ListCapabilityEdges(ctx)
	if err != nil {
		return nil, err
	}
	origin := "OntologyService"
	if len(caps) == 0 && fallback {
		topology, err := macroTopology()
		if err != nil {
			return nil, err
		}
		caps, edges, origin = topology.Capabilities, topology.Edges, "data/seed/macro_topology.json"
	}
	links, err := legacy.ListFulfillments(ctx, ontology.FulfillmentFilter{})
	if err != nil {
		return nil, err
	}
	docs := make([]*pb.Change, 0, len(caps)+len(edges)+len(links))
	add := func(kind, id string, data map[string]any) error {
		if !validID(id) {
			data["sourceId"] = id
			id = fmt.Sprintf("legacy-%x", sha256.Sum256([]byte(id)))
		}
		data["id"] = id
		data["source"] = origin
		raw, err := json.Marshal(data)
		if err != nil {
			return err
		}
		if len(raw) > MaxDocumentBytes {
			// Keep the source intact and accessible even for records too
			// large for paged documents. Never truncate a note in place.
			raw, err = json.Marshal(map[string]any{"id": id, "source": origin, "reason": "Oversized record retained in source", "kind": kind, "bytes": len(raw)})
			if err != nil {
				return err
			}
			kind = "quarantine-" + strings.TrimPrefix(kind, "quarantine-")
		}
		docs = append(docs, &pb.Change{Kind: kind, Id: id, Json: string(raw)})
		return nil
	}

	parents := map[string]string{}
	for _, c := range caps {
		parents[c.ID] = c.ParentID
	}
	placed := map[string]bool{}
	for _, c := range caps {
		depth := 0
		for next := c.ParentID; next != ""; {
			depth++
			parent, exists := parents[next]
			if !exists || depth >= len(levels) {
				depth = -1
				break
			}
			next = parent
		}
		data := map[string]any{"name": c.Name, "slug": c.Slug, "description": c.Description, "parent": c.ParentID, "order": c.SortOrder, "weight": c.Importance,
			"legacyKind": ontology.KindToStorage(c.Kind), "ref": c.ID}
		if !c.CreatedAt.IsZero() {
			data["createdAt"] = c.CreatedAt.Format(time.RFC3339Nano)
		}
		if !c.UpdatedAt.IsZero() {
			data["updatedAt"] = c.UpdatedAt.Format(time.RFC3339Nano)
		}
		kind := "tile"
		if depth == -1 || !validID(c.ID) || strings.TrimSpace(c.Name) == "" {
			kind = "quarantine-tile"
			data["reason"] = "Invalid identity or missing, cyclic or oversized hierarchy"
		} else {
			data["kind"] = levels[depth]
		}
		if err := add(kind, c.ID, data); err != nil {
			return nil, err
		}
		placed[c.ID] = docs[len(docs)-1].Kind == "tile"
	}
	// The source order is independent of depth. An oversized parent can be
	// quarantined after its child, so inspect all ancestors once placement is known.
	for i, c := range caps {
		if placed[c.ID] {
			for p := c.ParentID; p != ""; p = parents[p] {
				if !placed[p] {
					docs[i].Kind = "quarantine-tile"
					placed[c.ID] = false
					break
				}
			}
		}
	}
	// The macro source repeats two progression records. Match the typed
	// triple used by the ontology store, retaining the source multiplicity.
	occurrences := make(map[ontology.CapabilityEdge]int, len(edges))
	for _, edge := range edges {
		occurrences[edge]++
	}
	for _, edge := range edges {
		count := occurrences[edge]
		if count == 0 {
			continue
		}
		delete(occurrences, edge)
		relation := ontology.EdgeTypeToStorage(edge.Type)
		kind := "edge"
		if !placed[edge.FromID] || !placed[edge.ToID] {
			kind = "quarantine-edge"
		}
		key := relation + ":" + url.QueryEscape(edge.FromID) + ":" + url.QueryEscape(edge.ToID)
		if err := add(kind, key, map[string]any{"from": edge.FromID, "to": edge.ToID, "relation": relation, "sourceOccurrences": count}); err != nil {
			return nil, err
		}
	}
	for _, link := range links {
		kind := "connection"
		if !placed[link.CapabilityID] || !validID(link.ScenarioSlug) {
			kind = "quarantine-connection"
		}
		key := url.QueryEscape(link.CapabilityID) + ":" + url.QueryEscape(link.ScenarioSlug)
		if err := add(kind, key, map[string]any{"target": link.CapabilityID, "system": link.ScenarioSlug,
			"relation": "reuse", "status": "proposed", "rationale": link.Note, "createdAt": link.CreatedAt.Format(time.RFC3339Nano)}); err != nil {
			return nil, err
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT scenario_slug,reason,created_at FROM coverage_exclusion ORDER BY scenario_slug`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var slug, reason, at string
		if err := rows.Scan(&slug, &reason, &at); err != nil {
			return nil, err
		}
		if err := add("exclusion", slug, map[string]any{"system": slug, "reason": reason, "createdAt": at}); err != nil {
			return nil, err
		}
	}
	return docs, rows.Err()
}
