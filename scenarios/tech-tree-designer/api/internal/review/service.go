// Package review retains exact proposal inputs, independent review selections
// and owner receipts. Human acceptance of a design is distinct from execution.
package review

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/database"
	atlas "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/review"
	"google.golang.org/protobuf/proto"

	"tech-tree-designer/internal/artifact"
)

//go:embed schema.sql
var schema string

func Schema() string { return artifact.Schema + schema }

type WorldOwner interface {
	LoadWorld(context.Context, *atlas.LoadWorldRequest) (*atlas.LoadWorldResponse, error)
	ValidateReviewedCommit(context.Context, *atlas.CommitWorldRequest) error
	CommitReviewed(context.Context, *atlas.CommitWorldRequest) (*atlas.CommitWorldResponse, error)
	CommitWorld(context.Context, *atlas.CommitWorldRequest) (*atlas.CommitWorldResponse, error)
	LookupCommit(context.Context, *atlas.CommitWorldRequest) (*atlas.Commit, error)
}

type Service struct {
	db        database.SQLTxExecutor
	world     WorldOwner
	inventory Inventory
	root      string
	owners    map[string]Owner
	authority Authority
	files     *artifact.Store
	queue     chan struct{}
	writer    chan struct{}
}

func NewService(db database.SQLTxExecutor, world WorldOwner) *Service {
	return newServiceAt(db, world, artifact.Repository())
}

// NewServiceWithInventory enables reviewed mapping promotion using the same
// observation owner as the Connect inventory.
func NewServiceWithInventory(db database.SQLTxExecutor, world WorldOwner, inventory Inventory) *Service {
	s := NewService(db, world)
	s.inventory = inventory
	return s
}

func newServiceAt(db database.SQLTxExecutor, world WorldOwner, root string) *Service {
	return &Service{db: db, world: world, root: root, authority: operationAuthority{}, files: artifact.NewStore(db, root), queue: make(chan struct{}, 16), writer: make(chan struct{}, 1)}
}

func failure(code connect.Code, msg string, args ...any) error {
	return connect.NewError(code, fmt.Errorf(msg, args...))
}
func invalid(msg string, args ...any) error {
	return failure(connect.CodeInvalidArgument, msg, args...)
}
func conflict(msg string, args ...any) error { return failure(connect.CodeAborted, msg, args...) }
func missing(msg string, args ...any) error  { return failure(connect.CodeNotFound, msg, args...) }
func denied(msg string, args ...any) error {
	return failure(connect.CodePermissionDenied, msg, args...)
}
func precondition(msg string, args ...any) error {
	return failure(connect.CodeFailedPrecondition, msg, args...)
}
func limit(msg string) error    { return failure(connect.CodeResourceExhausted, "%s", msg) }
func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }
func marshal(m proto.Message) []byte {
	b, err := proto.MarshalOptions{Deterministic: true}.Marshal(m)
	// All inputs have already passed protobuf decoding, including UTF-8 checks.
	if err != nil {
		panic(err)
	}
	return b
}
func stamp() string { return time.Now().UTC().Format(time.RFC3339Nano) }

var key = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,119}$`)

type mutation interface {
	proto.Message
	GetRequestId() string
	GetId() string
}

// Serialize local mutations without holding a database transaction over an
// owner call. A duplicate request returns the original revision with current
// receipts. In particular, replay never dispatches an operation a second time.
func (s *Service) mutate(ctx context.Context, req mutation, run func(string) (uint32, error)) (*pb.Proposal, error) {
	if !key.MatchString(req.GetRequestId()) || !key.MatchString(req.GetId()) {
		return nil, invalid("supply a stable proposal ID and a unique request ID")
	}
	select {
	case s.queue <- struct{}{}:
		defer func() { <-s.queue }()
	default:
		return nil, limit("review queue is full")
	}
	select {
	case s.writer <- struct{}{}:
		defer func() { <-s.writer }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	h := sha256.New()
	h.Write([]byte(req.ProtoReflect().Descriptor().FullName()))
	h.Write(marshal(req))
	fingerprint := fmt.Sprintf("%x", h.Sum(nil))
	var prior string
	var revision uint32
	err := s.db.QueryRowContext(ctx, "SELECT digest,revision FROM review_request WHERE request_id=?", req.GetRequestId()).Scan(&prior, &revision)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		revision, err = run(fingerprint)
		if err != nil {
			return nil, err
		}
	case err != nil:
		return nil, err
	case prior != fingerprint:
		return nil, conflict("request ID already names different content")
	}
	return s.GetProposal(ctx, &pb.GetProposalRequest{Id: req.GetId(), Revision: revision})
}

func record(ctx context.Context, tx *sql.Tx, req mutation, fingerprint string, revision uint32) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO review_request(request_id,digest,id,revision) VALUES(?,?,?,?)", req.GetRequestId(), fingerprint, req.GetId(), revision)
	return err
}

const currentState = `COALESCE(
 (SELECT ev.state FROM review_event ev WHERE ev.id=r.id AND ev.revision=r.revision AND ev.path='' ORDER BY sequence DESC LIMIT 1),
 CASE WHEN s.selection IS NULL THEN 'draft' ELSE 'reviewed' END)`

func (s *Service) ListProposals(ctx context.Context, req *pb.ListProposalsRequest) (*pb.ListProposalsResponse, error) {
	// Pin the directory membership to the initial sequence. New amendments do
	// not hide older members half way through a paginated read.
	if req.WorldId == "" {
		return nil, invalid("choose a world")
	}
	var cut, before int64
	if req.Cursor != "" {
		b, err := base64.RawURLEncoding.DecodeString(req.Cursor)
		parts := strings.SplitN(string(b), "/", 3)
		if err != nil || len(parts) != 3 || parts[2] != req.WorldId {
			return nil, invalid("invalid world cursor")
		}
		cut, err = strconv.ParseInt(parts[0], 10, 64)
		if err != nil {
			return nil, invalid("invalid revision cursor")
		}
		before, err = strconv.ParseInt(parts[1], 10, 64)
		if err != nil || before <= 0 || before > cut {
			return nil, invalid("invalid page cursor")
		}
	} else {
		if err := s.db.QueryRowContext(ctx, "SELECT COALESCE(MAX(sequence),0) FROM review_revision WHERE world=?", req.WorldId).Scan(&cut); err != nil {
			return nil, err
		}
		before = cut + 1
	}
	rows, err := s.db.QueryContext(ctx, `SELECT r.sequence,r.summary,`+currentState+`
  FROM review_revision r LEFT JOIN review_selection s USING(id,revision)
  WHERE r.world=? AND r.sequence<? AND NOT EXISTS (
  SELECT 1 FROM review_revision n WHERE n.id=r.id AND n.revision>r.revision AND n.sequence<=?)
  ORDER BY r.sequence DESC LIMIT 51`, req.WorldId, before, cut)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &pb.ListProposalsResponse{}
	for rows.Next() {
		if len(out.Proposals) == 50 {
			out.NextCursor = base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%d/%d/%s", cut, before, req.WorldId)))
			break
		}
		var raw []byte
		var state string
		if err := rows.Scan(&before, &raw, &state); err != nil {
			return nil, err
		}
		summary := &pb.ProposalSummary{}
		if err := proto.Unmarshal(raw, summary); err != nil {
			return nil, err
		}
		summary.State = state
		out.Proposals = append(out.Proposals, summary)
	}
	return out, rows.Err()
}

func (s *Service) GetProposal(ctx context.Context, req *pb.GetProposalRequest) (*pb.Proposal, error) {
	var data, selection []byte
	var state string
	var head uint32
	err := s.db.QueryRowContext(ctx, `SELECT r.manifest,s.selection,`+currentState+`,
 (SELECT MAX(n.revision) FROM review_revision n WHERE n.id=r.id)
 FROM review_revision r LEFT JOIN review_selection s USING(id,revision)
 WHERE r.id=? AND (?=0 OR r.revision=?) ORDER BY r.revision DESC LIMIT 1`, req.Id, req.Revision, req.Revision).Scan(&data, &selection, &state, &head)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, missing("proposal revision unavailable")
	}
	if err != nil {
		return nil, err
	}
	p := &pb.Proposal{}
	if err := proto.Unmarshal(data, p); err != nil {
		return nil, err
	}
	expected := p.Summary.ManifestDigest
	p.Summary.ManifestDigest = ""
	if expected != digest(marshal(p)) {
		return nil, failure(connect.CodeDataLoss, "manifest failed its integrity check")
	}
	p.Summary.ManifestDigest = expected
	p.HeadRevision = head
	p.Summary.State = state
	if selection == nil {
		return p, nil
	}
	p.Selection = &pb.Selection{}
	if err := proto.Unmarshal(selection, p.Selection); err != nil {
		return nil, err
	}
	if selectionDigest(p) != p.Selection.Digest {
		return nil, failure(connect.CodeDataLoss, "selection failed its integrity check")
	}
	rows, err := s.db.QueryContext(ctx, `SELECT receipt FROM review_event e
 WHERE e.id=? AND e.revision=? AND e.path<>'' AND e.sequence=(
 SELECT MAX(n.sequence) FROM review_event n WHERE n.id=e.id AND n.revision=e.revision AND n.path=e.path)
 ORDER BY sequence`, req.Id, p.Summary.Revision)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		r := &pb.EntryReceipt{}
		if err := proto.Unmarshal(raw, r); err != nil {
			return nil, err
		}
		p.Receipts = append(p.Receipts, r)
	}
	return p, rows.Err()
}

func (s *Service) pinned(ctx context.Context, hash string) (string, error) {
	if hash == "" {
		return "", nil
	}
	var raw []byte
	err := s.db.QueryRowContext(ctx, "SELECT content FROM review_content WHERE digest=?", hash).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) || err == nil && digest(raw) != hash {
		return "", failure(connect.CodeDataLoss, "retained content missing or corrupt. Restore the exact pin before continuing")
	}
	return string(raw), err
}

func (s *Service) base(path string) (string, string, error) {
	if _, err := classify(path); err != nil {
		return "", "", err
	}
	if strings.HasPrefix(path, "atlas/") {
		return "", "", invalid("read authored documents through Atlas")
	}
	if s.root == "" {
		return "", "", precondition("repository root unavailable")
	}
	text, mode, err := artifact.Read(s.root, path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", "", nil
	}
	if err != nil {
		return "", "", denied("cannot pin %s: %s", path, err.Error())
	}
	return text, mode, nil
}

func (s *Service) ReadContent(ctx context.Context, req *pb.ReadContentRequest) (*pb.ReadContentResponse, error) {
	var text, hash, mode string
	var err error
	if req.Id == "" {
		if req.Revision != 0 {
			return nil, invalid("supply both proposal ID and revision")
		}
		text, mode, err = s.base(req.Path)
		if mode != "" {
			hash = digest([]byte(text))
		}
	} else {
		if req.Revision == 0 {
			return nil, invalid("pinned reads require an exact revision")
		}
		p, e := s.GetProposal(ctx, &pb.GetProposalRequest{Id: req.Id, Revision: req.Revision})
		if e != nil {
			return nil, e
		}
		entry := entryAt(p, req.Path)
		if entry == nil {
			return nil, missing("entry absent from the requested revision")
		}
		hash = entry.Digest
		if req.Base {
			hash, mode = entry.BaseDigest, entry.BaseMode
		}
		text, err = s.pinned(ctx, hash)
	}
	if err != nil {
		return nil, err
	}
	if (req.Offset > 0 || req.ExpectedDigest != "") && req.ExpectedDigest != hash {
		return nil, conflict("content changed, reload the first page")
	}
	begin := int(req.Offset)
	if begin > len(text) || (begin < len(text) && !utf8.RuneStart(text[begin])) {
		return nil, invalid("invalid UTF-8 offset")
	}
	end := min(begin+128*1024, len(text))
	for end < len(text) && !utf8.RuneStart(text[end]) {
		end--
	}
	out := &pb.ReadContentResponse{Text: text[begin:end], Size: uint32(len(text)), Digest: hash, Mode: mode, Absent: hash == ""}
	if end < len(text) {
		out.NextOffset = uint32(end)
	}
	return out, nil
}

func entryAt(p *pb.Proposal, path string) *pb.Entry {
	for _, e := range p.GetEntries() {
		if e.Path == path {
			return e
		}
	}
	return nil
}
