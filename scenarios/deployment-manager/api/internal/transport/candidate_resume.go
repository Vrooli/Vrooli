package transport

import (
	"context"
	"database/sql"
	"errors"

	"connectrpc.com/connect"
	"deployment-manager/releases"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
)

// Only a reciprocal finalization established by the signing service can skip
// materialization. An unbound record is a valid interrupted preparation.
func (s releasesService) intentResult(ctx context.Context, record *releases.CandidateIntentRecord) (*connect.Response[releasesv1.GetCandidateIntentResponse], error) {
	value, err := intentRecordProto(record)
	if err != nil {
		return nil, err
	}
	result := &releasesv1.GetCandidateIntentResponse{CandidateIntent: value}
	repo := s.releaseIdentity.(releases.CandidateIntentRepository)
	id, err := repo.CandidateIntentCandidate(ctx, record.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return connect.NewResponse(result), nil
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	reverse, err := repo.CandidateIntentForCandidate(ctx, id)
	if err != nil || reverse != record.ID {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("candidate finalization could not be confirmed"))
	}
	c, err := s.releaseIdentity.GetCandidate(ctx, id)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	if c == nil || c.ID != id {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("candidate finalization could not be confirmed"))
	}
	result.Candidate, err = candidateRecordProto(c)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(result), nil
}
