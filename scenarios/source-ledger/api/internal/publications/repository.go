package publications

import "context"

type Repository interface {
	Request(ctx context.Context, scope, requestKey, fingerprint string) (Receipt, error)
	Commit(ctx context.Context, event event, artifact *Artifact) (Receipt, error)
	Current(ctx context.Context, id string) (Current, error)
	CurrentReceipt(ctx context.Context, id string) (Receipt, error)
}
