package commitments

import "context"

type Repository interface {
	List(context.Context) ([]Commitment, error)
	ListRevisions(context.Context, string) ([]Revision, error)
	Create(context.Context, Commitment) (Commitment, error)
	UpdateState(context.Context, string, string, int64) (Commitment, error)
	Revise(context.Context, ReviseInput) (Commitment, Revision, error)
	GetWorkLinks(context.Context, string) (WorkLinks, error)
	ReplaceWorkLinks(context.Context, ReplaceWorkLinksInput) (WorkLinks, error)
	Get(context.Context, string) (Commitment, error)
	Link(context.Context, LinkInput) (Commitment, error)
	ListForWork(context.Context, string) ([]Commitment, error)
	// Resolve applies an owner's answer to an upstream change. A non-empty
	// boundary also revises the promise with reason.
	Resolve(ctx context.Context, id string, expectedRevision int64, decision, boundary, reason string) (Commitment, *Revision, error)
	GoalExists(context.Context, string) (bool, error)
}
