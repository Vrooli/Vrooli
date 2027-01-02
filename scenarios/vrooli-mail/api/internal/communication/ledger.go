package communication

import (
	"bytes"
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"strings"

	conversations "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations"
	"google.golang.org/protobuf/proto"
)

//go:embed schema.sql
var schema string

func Schema() string { return schema }

var ErrProposalConflict = errors.New("proposal terms or receipt conflict")

type LedgerDB interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type SQLProposalLedger struct{ db LedgerDB }

func NewSQLProposalLedger(db LedgerDB) *SQLProposalLedger { return &SQLProposalLedger{db: db} }

type StoredProposal struct {
	Request       *conversations.AskRequest
	AskID, Status string
}

// Reserve is safe to retry after an uncertain write. It cannot replace terms.
func (l *SQLProposalLedger) Reserve(ctx context.Context, scope ProposalScope, id string, request *conversations.AskRequest) error {
	if !scope.valid() || strings.TrimSpace(id) == "" || request == nil || request.IdempotencyKey == "" || request.TemplateName != "email-decision" {
		return ErrInvalidDecision
	}
	key, err := decisionIdempotencyKey(id, request)
	if err != nil || key != request.IdempotencyKey {
		return ErrInvalidDecision
	}
	encoded, err := (proto.MarshalOptions{Deterministic: true}).Marshal(request)
	if err != nil || len(encoded) > 2<<20 {
		return ErrInvalidDecision
	}
	_, err = l.db.ExecContext(ctx, `INSERT INTO mail_communication_proposals (proposal_id,owner_subject,account_id,idempotency_key,request_bytes,status) VALUES (?,?,?,?,?,'reserved') ON CONFLICT(proposal_id) DO NOTHING`, id, scope.OwnerSubject, scope.AccountID, request.IdempotencyKey, encoded)
	if err != nil {
		return err
	}
	var existing []byte
	if err = l.db.QueryRowContext(ctx, `SELECT request_bytes FROM mail_communication_proposals WHERE proposal_id = ? AND owner_subject = ? AND account_id = ?`, id, scope.OwnerSubject, scope.AccountID).Scan(&existing); errors.Is(err, sql.ErrNoRows) {
		return ErrProposalConflict
	} else if err != nil {
		return err
	}
	if !bytes.Equal(existing, encoded) {
		return ErrProposalConflict
	}
	return nil
}

// Record is idempotent for the same ask. A conflicting receipt cannot replace
// it, and a needs-review receipt can never silently become usable on retry.
func (l *SQLProposalLedger) Record(ctx context.Context, scope ProposalScope, id, askID string, usable bool) error {
	if !scope.valid() || strings.TrimSpace(id) == "" || strings.TrimSpace(askID) == "" {
		return ErrInvalidDecision
	}
	flag := 0
	if usable {
		flag = 1
	}
	result, err := l.db.ExecContext(ctx, `UPDATE mail_communication_proposals SET ask_id = ?, status = CASE WHEN ? = 0 THEN 'needs_review' ELSE 'ready' END WHERE proposal_id = ? AND owner_subject = ? AND account_id = ? AND (ask_id = '' OR ask_id = ?) AND NOT (status = 'needs_review' AND ? = 1)`, askID, flag, id, scope.OwnerSubject, scope.AccountID, askID, flag)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrProposalConflict
	}
	return nil
}

// Get is for the future authorized reconciliation path; it is not a public
// read surface. Its caller must enforce the proposal's owner and account scope.
func (l *SQLProposalLedger) Get(ctx context.Context, scope ProposalScope, id string) (StoredProposal, error) {
	if !scope.valid() {
		return StoredProposal{}, ErrInvalidDecision
	}
	var bytes []byte
	var result StoredProposal
	if err := l.db.QueryRowContext(ctx, `SELECT request_bytes, ask_id, status FROM mail_communication_proposals WHERE proposal_id = ? AND owner_subject = ? AND account_id = ?`, id, scope.OwnerSubject, scope.AccountID).Scan(&bytes, &result.AskID, &result.Status); err != nil {
		return StoredProposal{}, err
	}
	result.Request = &conversations.AskRequest{}
	if err := proto.Unmarshal(bytes, result.Request); err != nil {
		return StoredProposal{}, err
	}
	return result, nil
}
