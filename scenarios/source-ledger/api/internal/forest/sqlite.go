package forest

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"source-ledger/internal/policy"
	"source-ledger/internal/sourcepolicy"
	vectorcodec "source-ledger/internal/vector"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
)

type SQLiteRepository struct {
	db          database.SQLTxExecutor
	generations *vectorcodec.SQLiteGenerationServing
}

func NewSQLiteRepository(db database.SQLTxExecutor, generations ...*vectorcodec.SQLiteGenerationServing) *SQLiteRepository {
	repo := &SQLiteRepository{db: db}
	if len(generations) > 0 {
		repo.generations = generations[0]
	}
	return repo
}
func (r *SQLiteRepository) CreateSummary(ctx context.Context, s Summary, edges []Edge) (Summary, error) {
	if s.ID == "" {
		s.ID = uuid.NewString()
	}
	s.Scope = string(policy.ScopeFromContext(ctx))
	if s.CreatedAt.IsZero() {
		s.CreatedAt = time.Now().UTC()
	}
	if s.Generation == 0 {
		s.Generation = 1
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return Summary{}, err
	}
	defer func() { _ = tx.Rollback() }()
	// Acquire the SQLite writer slot before validating eligibility. A trust
	// change either removes this result after commit or is observed here and
	// prevents the summary from being stored.
	if _, err = tx.ExecContext(ctx, `INSERT INTO summaries (id,scope,body,facet_id,vector_json,vector_blob,depth,generation,created_at) VALUES (?,?,?,?,?,?,?,?,?)`, s.ID, s.Scope, s.Body, s.FacetID, "", vectorcodec.Encode(s.Vector), s.Depth, s.Generation, s.CreatedAt.Format(time.RFC3339Nano)); err != nil {
		return Summary{}, err
	}
	for _, edge := range edges {
		var child string
		switch edge.ChildKind {
		case "entry":
			child = `SELECT 1 FROM entries e WHERE e.id=? AND e.scope=? AND ` + sourcepolicy.Visible
		case "summary":
			child = `SELECT 1 FROM summaries s WHERE s.id=? AND s.scope=? AND s.id<>?`
		default:
			return Summary{}, fmt.Errorf("unknown child kind %q", edge.ChildKind)
		}
		args := []any{edge.ChildID, s.Scope}
		if edge.ChildKind == "summary" {
			args = append(args, s.ID)
		}
		args = append(args, edge.ChildID, edge.ChildKind)
		var eligible bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(`+child+`)
            AND NOT EXISTS(SELECT 1 FROM tree_edges WHERE child_id=? AND child_kind=?)`, args...).Scan(&eligible); err != nil {
			return Summary{}, err
		}
		if !eligible {
			return Summary{}, fmt.Errorf("%w: %s/%s", ErrCandidateChanged, edge.ChildKind, edge.ChildID)
		}
	}
	for _, e := range edges {
		e.ParentID = s.ID
		if _, err = tx.ExecContext(ctx, `INSERT INTO tree_edges (parent_id,child_id,child_kind) VALUES (?,?,?)`, e.ParentID, e.ChildID, e.ChildKind); err != nil {
			return Summary{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return Summary{}, err
	}
	return s, nil
}

func (r *SQLiteRepository) Nodes(ctx context.Context, limit int) ([]Node, error) {
	scope := policy.ScopeFromContext(ctx)
	rows, err := r.db.QueryContext(ctx, `
WITH latest_assignment AS (
  SELECT entry_id,facet_id FROM (
    SELECT entry_id,facet_id,ROW_NUMBER() OVER (PARTITION BY entry_id ORDER BY assigned_at DESC,id DESC) AS rn
    FROM facet_assignments
  ) WHERE rn=1
)
SELECT e.id,e.id,COALESCE(la.facet_id,e.facet_id),e.body,e.created_at,0,0,0
FROM entries e LEFT JOIN latest_assignment la ON la.entry_id=e.id
WHERE e.scope=? AND `+sourcepolicy.Visible+` AND NOT EXISTS(SELECT 1 FROM tree_edges WHERE child_id=e.id AND child_kind='entry')
UNION ALL
SELECT s.id,s.id,s.facet_id,s.body,s.created_at,s.depth,s.generation,1
FROM summaries s WHERE s.scope=? AND NOT EXISTS(SELECT 1 FROM tree_edges WHERE child_id=s.id AND child_kind='summary')
ORDER BY 5,1`+nodeLimitClause(limit), append([]any{scope, scope}, limitArg(limit)...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Node
	for rows.Next() {
		var n Node
		var created string
		if err := rows.Scan(&n.ID, &n.EntryID, &n.FacetID, &n.Body, &created, &n.Depth, &n.Generation, &n.Summary); err != nil {
			return nil, err
		}
		n.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	vectors, err := r.nodeVectors(ctx, out)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Vectors = vectors[out[i].ID]
	}
	return out, nil
}

func nodeLimitClause(limit int) string {
	if limit > 0 {
		return " LIMIT ?"
	}
	return ""
}

func limitArg(limit int) []any {
	if limit > 0 {
		return []any{limit}
	}
	return nil
}

func (r *SQLiteRepository) nodeVectors(ctx context.Context, nodes []Node) (map[string][][]float64, error) {
	ids := make([]string, 0, len(nodes))
	for _, node := range nodes {
		ids = append(ids, node.ID)
	}
	return vectorcodec.EntryVectors(ctx, r.db, r.generations, string(policy.ScopeFromContext(ctx)), ids...)
}

func (r *SQLiteRepository) Frontier(ctx context.Context) ([]Summary, error) {
	var vectors map[string][][]float64
	var active bool
	var err error
	if r.generations != nil {
		vectors, active, err = r.generations.FrontierVectors(ctx, string(policy.ScopeFromContext(ctx)))
		if err != nil {
			return nil, err
		}
	}
	rows, err := r.db.QueryContext(ctx, `SELECT s.id,s.body,s.facet_id,s.vector_blob,s.vector_json,s.depth,s.generation,s.created_at FROM summaries s LEFT JOIN tree_edges e ON e.child_id=s.id AND e.child_kind='summary' WHERE s.scope=? AND e.parent_id IS NULL ORDER BY s.created_at,s.id`, policy.ScopeFromContext(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Summary
	for rows.Next() {
		var s Summary
		var created, raw string
		var blob []byte
		if err := rows.Scan(&s.ID, &s.Body, &s.FacetID, &blob, &raw, &s.Depth, &s.Generation, &created); err != nil {
			return nil, err
		}
		if active {
			if v := vectors[s.ID]; len(v) > 0 {
				s.Vector = v[0]
			}
		} else {
			var decodeErr error
			if len(blob) > 0 {
				s.Vector, decodeErr = vectorcodec.Decode(blob)
			} else if raw != "" {
				decodeErr = json.Unmarshal([]byte(raw), &s.Vector)
			}
			if decodeErr != nil {
				return nil, fmt.Errorf("decode summary vector: %w", decodeErr)
			}
		}
		s.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *SQLiteRepository) Rebuild(ctx context.Context) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	scope := policy.ScopeFromContext(ctx)
	if _, err = tx.ExecContext(ctx, `DELETE FROM tree_edges WHERE parent_id IN (SELECT id FROM summaries WHERE scope=?)`, scope); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM summaries WHERE scope=?`, scope); err != nil {
		return err
	}
	return tx.Commit()
}
