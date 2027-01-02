// Package atlas owns local revisioned design worlds. It has no authority to
// materialize proposals, dispatch work, or certify an observed implementation.
package atlas

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas"
	"google.golang.org/protobuf/proto"
)

//go:embed schema.sql
var schemaSQL string

func Schema() string { return schemaSQL }

var (
	ErrInvalid  = errors.New("invalid workspace request")
	ErrConflict = errors.New("workspace conflict")
	ErrMissing  = errors.New("world or revision not found")
	ErrLimit    = errors.New("workspace limit exceeded")
)

const (
	MaxRequestBytes  = 4 << 20
	MaxDocumentBytes = 128 << 10
	MaxChanges       = 1000
)

type Service struct {
	db    database.SQLTxExecutor
	clock schedule.Clock
}

func NewService(db database.SQLTxExecutor) *Service {
	s := &Service{db: db, clock: schedule.System()}
	return s
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

func validID(id string) bool {
	return id != "" && len(id) <= 512 && strings.TrimSpace(id) == id && strings.IndexFunc(id, unicode.IsControl) < 0
}

func requestDigest(request proto.Message) ([]byte, error) {
	raw, err := (proto.MarshalOptions{Deterministic: true}).Marshal(request)
	if err != nil {
		return nil, invalid("cannot encode request")
	}
	sum := sha256.Sum256(raw)
	return sum[:], nil
}

// Take the SQLite writer reservation before the first read. This avoids a
// deferred read-to-write upgrade racing another process after receipt lookup.
func (s *Service) writer(ctx context.Context) (*sql.Tx, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE atlas_world SET revision=revision WHERE 0"); err != nil {
		tx.Rollback()
		return nil, err
	}
	return tx, nil
}

func (s *Service) CreateWorld(ctx context.Context, req *pb.CreateWorldRequest) (*pb.CreateWorldResponse, error) {
	if !validID(req.RequestId) || !validID(req.Name) || len(req.Name) > 240 || len(req.Description) > 4096 {
		return nil, invalid("supply a request ID, a name up to 240 bytes and a description up to 4096 bytes")
	}
	fork := req.SourceWorldId != ""
	if fork != (req.SourceRevision != 0) || (fork && req.ImportOntology) {
		return nil, invalid("a fork requires both a source world and an exact source revision, without an ontology import")
	}
	digest, err := requestDigest(req)
	if err != nil {
		return nil, err
	}
	tx, err := s.writer(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var existing string
	var saved []byte
	err = tx.QueryRowContext(ctx, "SELECT world_id,request_digest FROM atlas_commit WHERE revision=1 AND request_id=?", req.RequestId).Scan(&existing, &saved)
	if err == nil {
		if !bytes.Equal(saved, digest) {
			return nil, fmt.Errorf("%w: creation request ID already used with different content", ErrConflict)
		}
		w, err := worldAt(ctx, tx, existing, 1)
		if err != nil {
			return nil, err
		}
		return &pb.CreateWorldResponse{World: w, Replayed: true}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	id := rand.Text()
	message := "Created " + req.Name
	var docs []*pb.Change
	if req.ImportOntology {
		docs, err = ontologySnapshot(ctx, tx, false)
		if err != nil {
			return nil, err
		}
		message = "Captured local ontology and links"
	}
	w, err := s.create(ctx, tx, id, req, digest, message, docs)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return &pb.CreateWorldResponse{World: w}, nil
}

func (s *Service) create(ctx context.Context, tx *sql.Tx, id string, req *pb.CreateWorldRequest, digest []byte, message string, docs []*pb.Change) (*pb.World, error) {
	var source *pb.World
	var err error
	if req.SourceWorldId != "" {
		source, err = worldAt(ctx, tx, req.SourceWorldId, req.SourceRevision)
		if err != nil {
			return nil, err
		}
		message = fmt.Sprintf("Forked %s at revision %d", source.Name, source.Revision)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO atlas_world(id,name,description,source_world_id,source_revision,revision)
                        VALUES(?,?,?,NULLIF(?,''),NULLIF(?,0),1)`, id, req.Name, req.Description, req.SourceWorldId, req.SourceRevision)
	if err != nil {
		return nil, err
	}
	var count uint32
	if source != nil {
		_, err = tx.ExecContext(ctx, `INSERT INTO atlas_document(world_id,kind,id,revision,digest,level,parent,target,pool)
              SELECT ?,kind,id,1,digest,level,parent,target,pool FROM atlas_document
              WHERE world_id=? AND revision<=? AND (until_revision IS NULL OR until_revision>?)`, id, source.Id, source.Revision, source.Revision)
		if err != nil {
			return nil, err
		}
		count = source.DocumentCount
	} else if len(docs) > 0 {
		count, err = apply(ctx, tx, id, 1, 0, docs, authored)
		if err != nil {
			return nil, err
		}
	}
	commit := &pb.Commit{Revision: 1, Message: message, RequestId: req.RequestId, Changed: count, DocumentCount: count}
	return s.record(ctx, tx, id, digest, commit)
}

func (s *Service) record(ctx context.Context, tx *sql.Tx, id string, digest []byte, c *pb.Commit) (*pb.World, error) {
	c.CreatedAt = s.clock.Now().UTC().Format(time.RFC3339Nano)
	_, err := tx.ExecContext(ctx, `INSERT INTO atlas_commit(world_id,revision,request_id,request_digest,message,created_at,changed,document_count)
               VALUES(?,?,?,?,?,?,?,?)`, id, c.Revision, c.RequestId, digest, c.Message, c.CreatedAt, c.Changed, c.DocumentCount)
	if err != nil {
		return nil, err
	}
	return worldAt(ctx, tx, id, c.Revision)
}

// The caller selects the write path in Go. No request field, including the
// idempotency key, can turn an ordinary Connect call into a reviewed selection.
type writePath uint8

const (
	authored writePath = iota
	reviewedSelection
)

func (s *Service) CommitWorld(ctx context.Context, req *pb.CommitWorldRequest) (*pb.CommitWorldResponse, error) {
	return s.commit(ctx, req, authored, true)
}

// ValidateCommit runs the same request, revision, document and link checks as
// CommitWorld in a rollback-only transaction. It reserves neither a revision
// nor a request ID. A later commit always checks the current base again.
func (s *Service) ValidateCommit(ctx context.Context, req *pb.CommitWorldRequest) error {
	_, err := s.commit(ctx, req, authored, false)
	return err
}

// ValidateReviewedCommit is the review owner's rollback-only preflight for a
// selected change set. It cannot grant acceptance or reserve a revision.
func (s *Service) ValidateReviewedCommit(ctx context.Context, req *pb.CommitWorldRequest) error {
	_, err := s.commit(ctx, req, reviewedSelection, false)
	return err
}

// CommitReviewed is internal to the review owner. The owner checks its saved
// selection and provider evidence before invoking this operation. The world
// revision must still match when the SQLite writer reservation is acquired.
func (s *Service) CommitReviewed(ctx context.Context, req *pb.CommitWorldRequest) (*pb.CommitWorldResponse, error) {
	return s.commit(ctx, req, reviewedSelection, true)
}

func (s *Service) commit(ctx context.Context, req *pb.CommitWorldRequest, path writePath, persist bool) (*pb.CommitWorldResponse, error) {
	if !validID(req.WorldId) || !validID(req.RequestId) || req.ExpectedRevision == 0 || strings.TrimSpace(req.Message) == "" || len(req.Message) > 2048 || len(req.Changes) == 0 {
		return nil, invalid("supply world, expected revision, request ID, a message up to 2048 bytes and at least one change")
	}
	if len(req.Changes) > MaxChanges || proto.Size(req) > MaxRequestBytes {
		return nil, fmt.Errorf("%w: a commit may contain up to %d changes and 4 MiB", ErrLimit, MaxChanges)
	}
	digest, err := requestDigest(req)
	if err != nil {
		return nil, err
	}
	tx, err := s.writer(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	receipt, err := lookupCommit(ctx, tx, req, digest)
	if err != nil {
		return nil, err
	}
	if receipt != nil {
		w, err := worldAt(ctx, tx, req.WorldId, receipt.Revision)
		if err != nil {
			return nil, err
		}
		return &pb.CommitWorldResponse{World: w, Commit: receipt, Replayed: true}, nil
	}

	head, err := worldAt(ctx, tx, req.WorldId, 0)
	if err != nil {
		return nil, err
	}
	if req.ExpectedRevision != head.Revision {
		return nil, fmt.Errorf("%w: expected revision %d, current revision %d. Reload before editing", ErrConflict, req.ExpectedRevision, head.Revision)
	}
	revision := head.Revision + 1
	res, err := tx.ExecContext(ctx, `UPDATE atlas_world SET revision=? WHERE id=? AND revision=?`, revision, head.Id, head.Revision)
	if err != nil {
		return nil, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n != 1 {
		return nil, ErrConflict
	}

	count, err := apply(ctx, tx, head.Id, revision, head.DocumentCount, req.Changes, path)
	if err != nil {
		return nil, err
	}
	if !persist {
		return nil, tx.Rollback()
	}
	receipt = &pb.Commit{Revision: revision, RequestId: req.RequestId, Message: req.Message, Changed: uint32(len(req.Changes)), DocumentCount: count}
	w, err := s.record(ctx, tx, head.Id, digest, receipt)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return &pb.CommitWorldResponse{World: w, Commit: receipt}, nil
}

// LookupCommit lets a proposal owner recover after an interrupted acknowledgement.
// A request key alone is insufficient evidence that these exact bytes committed.
func (s *Service) LookupCommit(ctx context.Context, req *pb.CommitWorldRequest) (*pb.Commit, error) {
	digest, err := requestDigest(req)
	if err != nil {
		return nil, err
	}
	return lookupCommit(ctx, s.db, req, digest)
}

func lookupCommit(ctx context.Context, db database.SQLExecutor, req *pb.CommitWorldRequest, digest []byte) (*pb.Commit, error) {
	var saved []byte
	receipt := &pb.Commit{}
	err := db.QueryRowContext(ctx, `SELECT request_digest,revision,request_id,message,created_at,changed,document_count
          FROM atlas_commit WHERE world_id=? AND request_id=?`, req.WorldId, req.RequestId).
		Scan(&saved, &receipt.Revision, &receipt.RequestId, &receipt.Message, &receipt.CreatedAt, &receipt.Changed, &receipt.DocumentCount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if receipt.Revision == 1 || !bytes.Equal(saved, digest) {
		return nil, fmt.Errorf("%w: request ID already used with different content", ErrConflict)
	}
	return receipt, nil
}
