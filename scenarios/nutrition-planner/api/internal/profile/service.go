package profile

import "context"

type (
	Service interface {
		Get(context.Context, string) (Profile, error)
		GetSnapshot(context.Context, string) (Snapshot, error)
		SaveDraft(context.Context, string, string, *int64) (Profile, error)
		Apply(context.Context, ApplyInput) (Profile, error)
		SetTemporaryPriorities(context.Context, string, int64, *TemporaryPriorities) (Profile, error)
	}
	service struct{ repo Repository }
)

func NewService(r Repository) Service                                  { return &service{r} }
func (s *service) Get(ctx context.Context, id string) (Profile, error) { return s.repo.Get(ctx, id) }
func (s *service) GetSnapshot(ctx context.Context, id string) (Snapshot, error) {
	return s.repo.GetSnapshot(ctx, id)
}
func (s *service) SaveDraft(ctx context.Context, id, draft string, expected *int64) (Profile, error) {
	return s.repo.SaveDraft(ctx, id, draft, expected)
}

func (s *service) Apply(ctx context.Context, in ApplyInput) (Profile, error) {
	return s.repo.Apply(ctx, in)
}

func (s *service) SetTemporaryPriorities(ctx context.Context, id string, expected int64, priorities *TemporaryPriorities) (Profile, error) {
	return s.repo.SetTemporaryPriorities(ctx, id, expected, priorities)
}
