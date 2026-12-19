package commitments

import (
	"context"
	"testing"
)

type fakeRepository struct {
	commitment Commitment
	revision   Revision
	links      WorkLinks
}

func (f *fakeRepository) GetWorkLinks(_ context.Context, id string) (WorkLinks, error) {
	if f.links.CommitmentID == "" {
		return WorkLinks{CommitmentID: id, WorkItemIDs: []string{}}, nil
	}
	return f.links, nil
}
func (f *fakeRepository) ReplaceWorkLinks(_ context.Context, in ReplaceWorkLinksInput) (WorkLinks, error) {
	f.links = WorkLinks{CommitmentID: in.CommitmentID, WorkItemIDs: in.WorkItemIDs, Revision: in.ExpectedRevision + 1}
	return f.links, nil
}

type fakeWorkReader map[string]bool

func (f fakeWorkReader) ExistingWorkItemIDs(_ context.Context, ids []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, id := range ids {
		out[id] = f[id]
	}
	return out, nil
}

func (f *fakeRepository) List(context.Context) ([]Commitment, error) {
	return []Commitment{f.commitment}, nil
}

func TestWorkLinkServiceRejectsInvalidAndMissingIDs(t *testing.T) {
	repo := &fakeRepository{}
	svc := NewService(repo, fakeWorkReader{"w1": true, "w2": true}, nil)
	for _, ids := range [][]string{{"w1", ""}, {"w1", "w1"}, {"missing"}} {
		_, err := svc.ReplaceWorkLinks(t.Context(), ReplaceWorkLinksInput{CommitmentID: "c1", WorkItemIDs: ids})
		if err == nil {
			t.Fatalf("accepted IDs %v", ids)
		}
	}
	if repo.links.CommitmentID != "" {
		t.Fatalf("invalid request mutated links: %+v", repo.links)
	}
}
func (f *fakeRepository) Get(context.Context, string) (Commitment, error) { return Commitment{}, nil }
func (f *fakeRepository) Link(context.Context, LinkInput) (Commitment, error) {
	return Commitment{}, nil
}
func (f *fakeRepository) ListForWork(context.Context, string) ([]Commitment, error) { return nil, nil }
func (f *fakeRepository) Resolve(context.Context, string, int64, string, string, string) (Commitment, *Revision, error) {
	return Commitment{}, nil, nil
}
func (f *fakeRepository) GoalExists(context.Context, string) (bool, error) { return true, nil }

func (f *fakeRepository) ListRevisions(context.Context, string) ([]Revision, error) {
	return []Revision{f.revision}, nil
}
func (f *fakeRepository) Create(_ context.Context, c Commitment) (Commitment, error) {
	c.ID = "c-1"
	f.commitment = c
	return c, nil
}
func (f *fakeRepository) UpdateState(_ context.Context, id, state string, revision int64) (Commitment, error) {
	f.commitment.ID = id
	f.commitment.State = state
	f.commitment.Revision = revision + 1
	return f.commitment, nil
}
func (f *fakeRepository) Revise(_ context.Context, in ReviseInput) (Commitment, Revision, error) {
	f.commitment.ID = in.ID
	f.commitment.PromisedBoundary = in.PromisedBoundary
	f.commitment.Revision = in.ExpectedRevision + 1
	f.revision = Revision{CommitmentID: in.ID, PromisedBoundary: in.PromisedBoundary, Revision: f.commitment.Revision}
	return f.commitment, f.revision, nil
}

func TestServicePreservesExplicitPromiseBoundaries(t *testing.T) {
	repo := &fakeRepository{}
	service := NewService(repo, nil, nil)
	created, err := service.Create(context.Background(), CreateInput{Result: "Send the brief", PromisedBoundary: "2026-10-01"})
	if err != nil || created.State != StateProposed || created.Risk != RiskUnknown || created.AcknowledgmentStatus != AcknowledgmentUnknown {
		t.Fatalf("created=%+v err=%v", created, err)
	}
	updated, err := service.UpdateState(context.Background(), created.ID, StateActive, created.Revision)
	if err != nil || updated.State != StateActive {
		t.Fatalf("updated=%+v err=%v", updated, err)
	}
	revised, revision, err := service.Revise(context.Background(), ReviseInput{ID: created.ID, PromisedBoundary: "2026-10-03", Reason: "scope changed", ExpectedRevision: updated.Revision})
	if err != nil || revised.PromisedBoundary != "2026-10-03" || revision.Reason != "" || revision.Revision != revised.Revision {
		t.Fatalf("revised=%+v revision=%+v err=%v", revised, revision, err)
	}
}

func TestServiceRejectsInvalidPromiseBoundaries(t *testing.T) {
	svc := NewService(&fakeRepository{}, nil, nil)
	for _, boundary := range []string{"", "after lunch", "2026-02-30", "2026-12-07T25:00"} {
		_, err := svc.Create(t.Context(), CreateInput{Result: "Something useful", PromisedBoundary: boundary})
		if _, ok := err.(ErrInvalidCommitment); !ok {
			t.Fatalf("create boundary %q error = %v, want validation error", boundary, err)
		}
		_, _, err = svc.Revise(t.Context(), ReviseInput{ID: "existing", PromisedBoundary: boundary})
		if _, ok := err.(ErrInvalidCommitment); !ok {
			t.Fatalf("revise boundary %q error = %v, want validation error", boundary, err)
		}
	}
}
