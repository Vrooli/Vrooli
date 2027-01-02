package atlas

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/vrooli/api-core/database"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas"
)

const worldColumns = `w.id,w.name,w.description,coalesce(w.source_world_id,''),coalesce(w.source_revision,0),c.revision,c.created_at,c.document_count`

func worldAt(ctx context.Context, db database.SQLExecutor, id string, revision uint32) (*pb.World, error) {
	if !validID(id) {
		return nil, invalid("world id is required")
	}
	row := db.QueryRowContext(ctx, "SELECT "+worldColumns+` FROM atlas_world w JOIN atlas_commit c
        ON c.world_id=w.id AND c.revision=coalesce(nullif(?,0),w.revision) WHERE w.id=?`, revision, id)
	w := &pb.World{}
	err := row.Scan(&w.Id, &w.Name, &w.Description, &w.SourceWorldId, &w.SourceRevision, &w.Revision, &w.UpdatedAt, &w.DocumentCount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrMissing
	}
	if err != nil {
		return nil, err
	}
	return w, nil
}

type cursor struct {
	Cut      int64  `json:"c,omitempty"`
	After    int64  `json:"a,omitempty"`
	Revision uint32 `json:"r,omitempty"`
	Total    uint32 `json:"t,omitempty"`
	Kind     string `json:"k,omitempty"`
	ID       string `json:"i,omitempty"`
}

type page struct {
	cursor
	key   []byte
	scope []byte
	left  int
	limit int
}

func (p *page) sign(data []byte) []byte {
	h := hmac.New(sha256.New, p.key)
	h.Write(p.scope)
	h.Write(data)
	return h.Sum(nil)
}

func (p *page) next() string {
	data, _ := json.Marshal(p.cursor)
	return base64.RawURLEncoding.EncodeToString(append(p.sign(data), data...))
}

func (s *Service) page(ctx context.Context, token string, limit uint32, scope ...any) (*page, error) {
	if limit > 500 {
		return nil, fmt.Errorf("%w: request at most 500 records per page", ErrLimit)
	}
	if limit == 0 {
		limit = 100
	}
	p := &page{limit: int(limit), left: (1 << 20) - (40 << 10)}
	if err := s.db.QueryRowContext(ctx, "SELECT signing_key FROM atlas_pagination WHERE id=1").Scan(&p.key); err != nil {
		return nil, err
	}
	p.scope, _ = json.Marshal(scope)
	if token == "" {
		return p, nil
	}
	if len(token) > 8192 {
		return nil, invalid("invalid cursor")
	}
	data, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || len(data) <= sha256.Size || !hmac.Equal(p.sign(data[sha256.Size:]), data[:sha256.Size]) || json.Unmarshal(data[sha256.Size:], &p.cursor) != nil {
		return nil, invalid("cursor does not match this query or workspace")
	}
	return p, nil
}

// Count escaped JSON bytes, reserving room for the world, cursor and envelope.
// The per-document byte limit guarantees every first row can fit.
func (p *page) fits(n int, row any) bool {
	if n >= p.limit {
		return false
	}
	b, _ := json.Marshal(row)
	p.left -= len(b) + 16
	return p.left >= 0
}

func (s *Service) ListWorlds(ctx context.Context, req *pb.ListWorldsRequest) (*pb.ListWorldsResponse, error) {
	p, err := s.page(ctx, req.Cursor, req.Limit, "worlds")
	if err != nil {
		return nil, err
	}
	if req.Cursor == "" {
		if err = s.db.QueryRowContext(ctx, "SELECT coalesce(max(sequence),0) FROM atlas_commit").Scan(&p.Cut); err != nil {
			return nil, err
		}
	}
	// Both membership and each head revision are fixed at the same cut.
	rows, err := s.db.QueryContext(ctx, "SELECT "+worldColumns+`, born.sequence FROM atlas_commit born
       JOIN atlas_world w ON w.id=born.world_id
       JOIN atlas_commit c ON c.sequence=(SELECT max(seq.sequence) FROM atlas_commit seq WHERE seq.world_id=w.id AND seq.sequence<=?)
       WHERE born.revision=1 AND born.sequence>? AND born.sequence<=? ORDER BY born.sequence LIMIT ?`, p.Cut, p.After, p.Cut, p.limit+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	resp := &pb.ListWorldsResponse{}
	for rows.Next() {
		w := &pb.World{}
		var checkpoint int64
		if err = rows.Scan(&w.Id, &w.Name, &w.Description, &w.SourceWorldId, &w.SourceRevision, &w.Revision, &w.UpdatedAt, &w.DocumentCount, &checkpoint); err != nil {
			return nil, err
		}
		if !p.fits(len(resp.Worlds), w) {
			resp.NextCursor = p.next()
			break
		}
		resp.Worlds = append(resp.Worlds, w)
		p.After = checkpoint
	}
	return resp, rows.Err()
}

func (s *Service) LoadWorld(ctx context.Context, req *pb.LoadWorldRequest) (*pb.LoadWorldResponse, error) {
	if len(req.Query) > 512 || len(req.Id) > 512 || len(req.GetParent()) > 512 || len(req.Target) > 512 || len(req.Kind) > 48 {
		return nil, invalid("filter too long")
	}
	p, err := s.page(ctx, req.Cursor, req.Limit, "load", req.WorldId, req.Kind, req.Id, req.Parent, req.Target, req.Query)
	if err != nil {
		return nil, err
	}
	if req.Cursor == "" {
		p.Revision = req.Revision
	} else if req.Revision != 0 && req.Revision != p.Revision {
		return nil, invalid("cursor is for another revision")
	}
	world, err := worldAt(ctx, s.db, req.WorldId, p.Revision)
	if err != nil {
		return nil, err
	}
	p.Revision = world.Revision
	// Every query reads the same immutable revision, even across separate
	// requests while newer commits are closing document intervals.
	where := ` WHERE d.world_id=? AND d.revision<=? AND (d.until_revision IS NULL OR d.until_revision>?)`
	args := []any{world.Id, p.Revision, p.Revision}
	// A revision-range scan would sort every matching row before returning
	// the first page. Choose an ordered index for each secondary lookup.
	from := " FROM atlas_document d"
	switch {
	case req.Id != "" && req.Kind == "":
		from += " INDEXED BY atlas_ids"
	case req.Parent != nil:
		from += " INDEXED BY atlas_children"
	case req.Target != "":
		from += " INDEXED BY atlas_connections"
	}
	if req.Kind != "" {
		where += " AND d.kind=?"
		args = append(args, req.Kind)
	}
	if req.Id != "" {
		where += " AND d.id=?"
		args = append(args, req.Id)
	}
	if req.Parent != nil {
		where += " AND d.parent=?"
		args = append(args, *req.Parent)
	}
	if req.Target != "" {
		where += " AND d.target=?"
		args = append(args, req.Target)
	}
	join := " JOIN atlas_body b ON b.digest=d.digest"
	if req.Query != "" {
		if strings.ContainsRune(req.Query, 0) {
			return nil, invalid("query must not contain null bytes")
		}
		if utf8.RuneCountInString(req.Query) >= 3 {
			// FTS expression operators, wildcards and quotes are literal text.
			from = " FROM atlas_document d INDEXED BY atlas_digests"
			where += ` AND d.digest IN (
                SELECT body.digest FROM atlas_search JOIN atlas_body body ON body.address=atlas_search.rowid
                WHERE atlas_search MATCH ?)`
			args = append(args, `"`+strings.ReplaceAll(req.Query, `"`, `""`)+`"`)
		} else {
			if world.DocumentCount > 10000 {
				return nil, fmt.Errorf("%w: search larger worlds with at least three characters", ErrLimit)
			}
			where += " AND instr(lower(b.json),lower(?))>0"
			args = append(args, req.Query)
		}
	}
	if req.Cursor == "" {
		p.Total = world.DocumentCount
		if len(args) > 3 {
			countFrom := from
			if req.Query != "" && utf8.RuneCountInString(req.Query) < 3 {
				countFrom += join
			}
			if err = s.db.QueryRowContext(ctx, "SELECT count(*)"+countFrom+where, args...).Scan(&p.Total); err != nil {
				return nil, err
			}
		}
	} else if req.Kind != "" {
		where += " AND d.id>?"
		args = append(args, p.ID)
	} else {
		where += " AND (d.kind,d.id)>(?,?)"
		args = append(args, p.Kind, p.ID)
	}
	query := "SELECT d.kind,d.id,d.revision,b.json" + from + join + where + " ORDER BY d.kind,d.id LIMIT ?"
	rows, err := s.db.QueryContext(ctx, query, append(args, p.limit+1)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	resp := &pb.LoadWorldResponse{World: world, Total: p.Total}
	for rows.Next() {
		doc := &pb.Document{}
		if err = rows.Scan(&doc.Kind, &doc.Id, &doc.Revision, &doc.Json); err != nil {
			return nil, err
		}
		if !p.fits(len(resp.Documents), doc) {
			resp.NextCursor = p.next()
			break
		}
		resp.Documents = append(resp.Documents, doc)
		p.Kind, p.ID = doc.Kind, doc.Id
	}
	return resp, rows.Err()
}

func (s *Service) ListHistory(ctx context.Context, req *pb.ListHistoryRequest) (*pb.ListHistoryResponse, error) {
	if (req.Kind == "") != (req.Id == "") {
		return nil, invalid("document history needs both kind and id")
	}
	p, err := s.page(ctx, req.Cursor, req.Limit, "history", req.WorldId, req.Kind, req.Id)
	if err != nil {
		return nil, err
	}
	if req.Cursor == "" {
		w, err := worldAt(ctx, s.db, req.WorldId, 0)
		if err != nil {
			return nil, err
		}
		p.After = int64(w.Revision) + 1
	}
	query := `SELECT revision,request_id,message,created_at,changed,document_count FROM atlas_commit
      WHERE world_id=? AND revision<?`
	args := []any{req.WorldId, p.After}
	if req.Kind != "" {
		query += ` AND revision IN (SELECT revision FROM atlas_document WHERE world_id=? AND kind=? AND id=?
                  UNION SELECT until_revision FROM atlas_document WHERE world_id=? AND kind=? AND id=? AND until_revision IS NOT NULL)`
		args = append(args, req.WorldId, req.Kind, req.Id, req.WorldId, req.Kind, req.Id)
	}
	rows, err := s.db.QueryContext(ctx, query+" ORDER BY revision DESC LIMIT ?", append(args, p.limit+1)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	resp := &pb.ListHistoryResponse{}
	for rows.Next() {
		c := &pb.Commit{}
		if err = rows.Scan(&c.Revision, &c.RequestId, &c.Message, &c.CreatedAt, &c.Changed, &c.DocumentCount); err != nil {
			return nil, err
		}
		if !p.fits(len(resp.Commits), c) {
			resp.NextCursor = p.next()
			break
		}
		resp.Commits = append(resp.Commits, c)
		p.After = int64(c.Revision)
	}
	return resp, rows.Err()
}
