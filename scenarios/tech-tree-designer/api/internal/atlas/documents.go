package atlas

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas"
)

var kinds = regexp.MustCompile(`^[a-z][a-z0-9-]{0,47}$`)
var levels = []string{"sector", "domain", "capability", "app"}

type columns struct {
	level                *int
	parent, target, pool *string
}

// The shape is extensible, but identity and fields used to build indexes
// must mean the same thing to SQLite, Go and JavaScript.
func object(raw string) (map[string]any, error) {
	if len(raw) > MaxDocumentBytes {
		return nil, fmt.Errorf("%w: document exceeds 128 KiB", ErrLimit)
	}
	d := json.NewDecoder(strings.NewReader(raw))
	value, err := readValue(d, 0)
	m, ok := value.(map[string]any)
	if err != nil {
		return nil, invalid("invalid JSON: %v", err)
	}
	if !ok || strings.TrimSpace(raw[d.InputOffset():]) != "" {
		return nil, invalid("expected one JSON object")
	}
	return m, nil
}

func readValue(d *json.Decoder, depth int) (any, error) {
	if depth > 64 {
		return nil, errors.New("nesting exceeds 64 levels")
	}
	token, err := d.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('{'):
		m := make(map[string]any)
		for d.More() {
			k, err := d.Token()
			if err != nil {
				return nil, err
			}
			name, ok := k.(string)
			if !ok {
				return nil, errors.New("invalid object key")
			}
			if _, dup := m[name]; dup {
				return nil, fmt.Errorf("duplicate key %q", name)
			}
			v, err := readValue(d, depth+1)
			if err != nil {
				return nil, err
			}
			m[name] = v
		}
		_, err = d.Token()
		return m, err
	case json.Delim('['):
		var a []any
		for d.More() {
			v, err := readValue(d, depth+1)
			if err != nil {
				return nil, err
			}
			a = append(a, v)
		}
		_, err = d.Token()
		return a, err
	default:
		return token, nil
	}
}

func validStrings(value any) bool {
	list, ok := value.([]any)
	if !ok {
		return false
	}
	for _, elem := range list {
		if _, ok := elem.(string); !ok {
			return false
		}
	}
	return true
}

// An ordinary edit may describe a hypothesis or assignment draft. Only the
// review owner can accept, revise or retire a provider. Test the previous
// value too, so deletion and changing an assignment's type cannot bypass review.
func (path writePath) checkAcceptance(kind string, data map[string]any) error {
	if path != reviewedSelection && data["status"] == "accepted" &&
		(kind == "connection" || (kind == "decision" && data["type"] == "assignment")) {
		return invalid("accepted provider mappings and assignments require a reviewed selection")
	}
	return nil
}

func parse(c *pb.Change, path writePath) (columns, error) {
	var out columns
	m, err := object(c.Json)
	if err != nil {
		return out, err
	}
	if m["id"] != c.Id {
		return out, invalid("JSON id must match document id")
	}
	if err := path.checkAcceptance(c.Kind, m); err != nil {
		return out, err
	}
	name, _ := m["name"].(string)
	switch c.Kind {
	case "tile":
		parent, ok := m["parent"].(string)
		kind, _ := m["kind"].(string)
		level := slices.Index(levels, kind)
		if !ok || strings.TrimSpace(name) == "" || level < 0 || (level == 0) != (parent == "") {
			return out, invalid("tiles need a name and a parent in the sector, domain, capability, app hierarchy")
		}
		for _, key := range []string{"color", "description", "notes", "outcome", "excludes", "ref", "source", "generatedText", "generatedBy", "legacyKind"} {
			if v, exists := m[key]; exists {
				if _, ok := v.(string); !ok {
					return out, invalid("%s must be text", key)
				}
			}
		}
		for _, key := range []string{"order", "weight"} {
			if v, exists := m[key]; exists {
				if _, ok := v.(float64); !ok {
					return out, invalid("%s must be a number", key)
				}
			}
		}
		for _, key := range []string{"aliases", "tags"} {
			if v, exists := m[key]; exists && !validStrings(v) {
				return out, invalid("%s must be a list of text values", key)
			}
		}
		for _, key := range []string{"archived", "locked"} {
			if v, exists := m[key]; exists {
				if _, ok := v.(bool); !ok {
					return out, invalid("%s must be true or false", key)
				}
			}
		}
		if v, exists := m["checks"]; exists {
			checks, ok := v.([]any)
			if !ok || len(checks) > 8 {
				return out, invalid("checks must be a list of at most 8 tests")
			}
			for _, item := range checks {
				text, ok := item.(string)
				if !ok || strings.TrimSpace(text) == "" || utf8.RuneCountInString(text) > 400 {
					return out, invalid("each test must contain 1 to 400 characters")
				}
			}
		}
		out.level, out.parent = &level, &parent
	case "connection":
		for _, key := range []string{"system", "target", "relation", "status"} {
			v, _ := m[key].(string)
			if !validID(v) {
				return out, invalid("missing or invalid %s", key)
			}
		}
		for _, key := range []string{"role", "risk", "revision", "rationale"} {
			if v, ok := m[key]; ok {
				if _, ok := v.(string); !ok {
					return out, invalid("%s must be text", key)
				}
			}
		}
		if v, ok := m["order"]; ok {
			if _, ok := v.(float64); !ok {
				return out, invalid("order must be a number")
			}
		}
		if v, ok := m["evidence"]; ok && !validStrings(v) {
			return out, invalid("evidence must be a list of text values")
		}
		target := m["target"].(string)
		out.target = &target
	case "contract", "simulation":
		check := validateContract
		if c.Kind == "simulation" {
			check = validateSimulation
		}
		if err := check(json.RawMessage(c.Json)); err != nil {
			return out, invalid("%v", err)
		}
	case "market", "market-link", "release":
		out.pool, err = validateMarket(c.Kind, m)
		if err != nil {
			return out, err
		}
	}
	return out, nil
}

func apply(ctx context.Context, tx *sql.Tx, world string, revision, count uint32, changes []*pb.Change, path writePath) (uint32, error) {
	closeVersion, err := tx.PrepareContext(ctx, `UPDATE atlas_document SET until_revision=? WHERE world_id=? AND kind=? AND id=? AND until_revision IS NULL`)
	if err != nil {
		return 0, err
	}
	defer closeVersion.Close()
	body, err := tx.PrepareContext(ctx, `INSERT INTO atlas_body(digest,json) VALUES(?,?) ON CONFLICT(digest) DO NOTHING`)
	if err != nil {
		return 0, err
	}
	defer body.Close()
	insert, err := tx.PrepareContext(ctx, `INSERT INTO atlas_document(world_id,kind,id,revision,digest,level,parent,target,pool) VALUES(?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return 0, err
	}
	defer insert.Close()
	seen := make(map[[2]string]bool, len(changes))
	releases, briefs := false, false
	for _, c := range changes {
		if c == nil || !validID(c.Id) || !kinds.MatchString(c.Kind) {
			return 0, invalid("invalid document kind or id")
		}
		key := [2]string{c.Kind, c.Id}
		if seen[key] {
			return 0, invalid("duplicate %s %q in one commit", c.Kind, c.Id)
		}
		seen[key] = true
		releases = releases || c.Kind == "release"
		if c.Kind == "brief" || c.Kind == "brief-event" {
			briefs = true
			if !c.Remove {
				if err := checkBriefIdentity(ctx, tx, world, c); err != nil {
					return 0, err
				}
			}
		}
		r, err := closeVersion.ExecContext(ctx, revision, world, c.Kind, c.Id)
		if err != nil {
			return 0, err
		}
		n, err := r.RowsAffected()
		if err != nil {
			return 0, err
		}
		if n > 0 && path != reviewedSelection && (c.Kind == "connection" || c.Kind == "decision") {
			var raw string
			err = tx.QueryRowContext(ctx, `SELECT b.json FROM atlas_document d JOIN atlas_body b ON b.digest=d.digest
				WHERE d.world_id=? AND d.kind=? AND d.id=? AND d.until_revision=?`,
				world, c.Kind, c.Id, revision).Scan(&raw)
			if err != nil {
				return 0, err
			}
			previous, err := object(raw)
			if err != nil {
				return 0, err
			}
			if err := path.checkAcceptance(c.Kind, previous); err != nil {
				return 0, fmt.Errorf("%s %q: %w", c.Kind, c.Id, err)
			}
		}
		if c.Remove {
			if c.Json != "" && c.Json != "{}" {
				return 0, invalid("remove must not include replacement content")
			}
			if n != 1 {
				return 0, invalid("cannot remove missing %s %q", c.Kind, c.Id)
			}
			count--
			continue
		}
		cols, err := parse(c, path)
		if err != nil {
			return 0, fmt.Errorf("%s %q: %w", c.Kind, c.Id, err)
		}
		sum := sha256.Sum256([]byte(c.Json))
		if _, err = body.ExecContext(ctx, sum[:], c.Json); err != nil {
			return 0, err
		}
		if _, err = insert.ExecContext(ctx, world, c.Kind, c.Id, revision, sum[:], cols.level, cols.parent, cols.target, cols.pool); err != nil {
			return 0, err
		}
		if n == 0 {
			count++
		}
	}
	if err := validateLinks(ctx, tx, world, revision); err != nil {
		return 0, err
	}
	if briefs {
		if err := validateBriefLinks(ctx, tx, world, revision); err != nil {
			return 0, err
		}
	}
	if releases {
		if err := validatePrerequisites(ctx, tx, world); err != nil {
			return 0, err
		}
	}
	return count, nil
}

// Validate the final transaction state. Either end of a link can change in
// the batch. An edge to exactly one level lower also rules out ancestry cycles.
func validateLinks(ctx context.Context, tx *sql.Tx, world string, revision uint32) error {
	checks := []struct{ problem, index, condition string }{
		{"missing parent or invalid hierarchy (sector → domain → capability → app)", "atlas_doc_created",
			`d.revision=? AND d.parent<>'' AND NOT EXISTS(SELECT 1 FROM atlas_document p
             WHERE p.world_id=d.world_id AND p.kind='tile' AND p.id=d.parent AND p.until_revision IS NULL AND p.level=d.level-1)`},
		{"tile is still referenced or has children at the wrong level", "atlas_doc_closed",
			`d.until_revision=? AND d.kind='tile' AND NOT EXISTS(SELECT 1 FROM atlas_document n
             WHERE n.world_id=d.world_id AND n.kind='tile' AND n.id=d.id AND n.until_revision IS NULL AND n.level=d.level)
             AND (EXISTS(SELECT 1 FROM atlas_document a WHERE a.world_id=d.world_id AND a.parent=d.id AND a.until_revision IS NULL)
             OR EXISTS(SELECT 1 FROM atlas_document a WHERE a.world_id=d.world_id AND a.target=d.id AND a.until_revision IS NULL)
             OR EXISTS(SELECT 1 FROM atlas_document a WHERE a.world_id=d.world_id AND a.kind IN ('release','market-link','contract','simulation') AND a.id=d.id AND a.until_revision IS NULL))`},
		{"missing target tile", "atlas_doc_created",
			`d.revision=? AND (d.target IS NOT NULL OR d.kind IN ('release','market-link','simulation','contract')) AND NOT EXISTS(SELECT 1 FROM atlas_document t
             WHERE t.world_id=d.world_id AND t.kind='tile' AND t.id=coalesce(d.target,d.id) AND t.until_revision IS NULL
             AND (d.kind NOT IN ('release','market-link') OR t.level=3))`},
		{"unknown market", "atlas_doc_created",
			`d.revision=? AND d.pool IS NOT NULL AND NOT EXISTS(SELECT 1 FROM atlas_document m
             WHERE m.world_id=d.world_id AND m.kind='market' AND m.id=d.pool AND m.until_revision IS NULL)`},
		{"market still referenced", "atlas_doc_closed",
			`d.until_revision=? AND d.kind='market' AND NOT EXISTS(SELECT 1 FROM atlas_document m
             WHERE m.world_id=d.world_id AND m.kind='market' AND m.id=d.id AND m.until_revision IS NULL)
             AND EXISTS(SELECT 1 FROM atlas_document a WHERE a.world_id=d.world_id AND a.pool=d.id AND a.until_revision IS NULL)`},
	}
	for _, check := range checks {
		var id, kind string
		err := tx.QueryRowContext(ctx, "SELECT kind,id FROM atlas_document d INDEXED BY "+check.index+" WHERE d.world_id=? AND "+check.condition+" LIMIT 1", world, revision).Scan(&kind, &id)
		if err == nil {
			return invalid("%s %q: %s", kind, id, check.problem)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	return nil
}
