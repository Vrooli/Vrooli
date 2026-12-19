package commitments

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/goals"
	"personal-planner/internal/portfolioread"
)

// fakeUpstream is Portfolio's accepted read model reduced to what promises use.
type fakeUpstream struct {
	items    []portfolioread.Tracked
	accepted map[string]bool
}

func (f *fakeUpstream) Current(context.Context) (portfolioread.Snapshot, error) {
	return portfolioread.Snapshot{Items: f.items}, nil
}

func (f *fakeUpstream) SetAccepted(_ context.Context, ref string, accepted bool) error {
	f.accepted[ref] = accepted
	return nil
}

func TestPortfolioChangeIsShownUntilAcceptedOrKept(t *testing.T) {
	db := databasetest.NewSQLite(t)
	db.SetMaxOpenConns(1)
	_, err := db.Exec(goals.Schema() + Schema())
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO goals (id,title,status,progress_method,created_at,updated_at,revision) VALUES ('g','Launch','active','manual',1,1,1)`)
	require.NoError(t, err)
	ctx := t.Context()
	upstream := &fakeUpstream{accepted: map[string]bool{}, items: []portfolioread.Tracked{
		{Present: true, Item: portfolioread.Item{Ref: "step:O10:M3", Title: "Beta to partners", TargetDate: "2032-02-15", Change: "changed"}},
		{Present: false, Item: portfolioread.Item{Ref: "line:O11", Title: "Retired line"}},
	}}
	svc := NewService(NewSQLiteRepository(db, schedule.System()), nil, upstream)

	_, err = svc.Create(ctx, CreateInput{Result: "beta", PromisedBoundary: "2032-01-01", PortfolioRef: "not a ref"})
	require.ErrorAs(t, err, new(ErrInvalidCommitment))
	_, err = svc.Create(ctx, CreateInput{Result: "beta", PromisedBoundary: "2032-01-01", GoalID: "missing"})
	require.ErrorAs(t, err, new(ErrInvalidCommitment))

	promise, err := svc.Create(ctx, CreateInput{Result: "beta", PromisedBoundary: "2032-01-01", GoalID: "g", PortfolioRef: "step:O10:M3"})
	require.NoError(t, err)
	require.Equal(t, "g", promise.GoalID)
	require.Equal(t, &UpstreamChange{PortfolioRef: "step:O10:M3", Kind: UpstreamChanged, Boundary: "2032-02-15", Title: "Beta to partners"}, promise.Upstream)

	_, _, err = svc.ResolveUpstream(ctx, promise.ID, ChoiceAccept, promise.Revision-1)
	require.ErrorAs(t, err, new(ErrRevisionConflict))
	accepted, revision, err := svc.ResolveUpstream(ctx, promise.ID, ChoiceAccept, promise.Revision)
	require.NoError(t, err)
	require.Equal(t, "2032-02-15", accepted.PromisedBoundary)
	require.Nil(t, accepted.Upstream)
	require.NotNil(t, revision)
	require.Equal(t, "Accepted Portfolio's target 2032-02-15", revision.Reason)
	require.True(t, upstream.accepted["step:O10:M3"])

	// Keeping the promised date answers this change only; a later date asks again.
	upstream.items[0].Item.TargetDate = "2032-03-01"
	listed, err := svc.List(ctx)
	require.NoError(t, err)
	require.Equal(t, "2032-03-01", listed[0].Upstream.Boundary)
	kept, revision, err := svc.ResolveUpstream(ctx, promise.ID, ChoiceKeep, listed[0].Revision)
	require.NoError(t, err)
	require.Nil(t, revision, "keeping the date does not revise the promise")
	require.Equal(t, "2032-02-15", kept.PromisedBoundary)
	require.Nil(t, kept.Upstream)

	// Relinking to a ref Portfolio stopped publishing surfaces the omission;
	// it can be kept but not accepted.
	relinked, err := svc.Link(ctx, LinkInput{ID: promise.ID, GoalID: "g", PortfolioRef: "line:O11", ExpectedRevision: kept.Revision})
	require.NoError(t, err)
	require.Equal(t, UpstreamOmitted, relinked.Upstream.Kind)
	_, _, err = svc.ResolveUpstream(ctx, promise.ID, ChoiceAccept, relinked.Revision)
	require.ErrorAs(t, err, new(ErrInvalidCommitment))

	forWork, err := svc.ListForWork(ctx, "none")
	require.NoError(t, err)
	require.Empty(t, forWork)
}
