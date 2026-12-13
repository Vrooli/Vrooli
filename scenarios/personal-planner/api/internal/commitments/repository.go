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
}
