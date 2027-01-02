package office

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	_ "modernc.org/sqlite"
)

// A proposal never touches the live Office record, supersedes an earlier open
// proposal for the same subject, and rejects an invalid edit before storing it.
func TestProposalSupersedesAndNeverTouchesLiveOffice(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	catalog, err := ramp.Shops()
	require.NoError(t, err)
	s := New(db, catalog)
	ctx := t.Context()

	first, err := s.Propose(ctx, "agent", Edit{Kind: "seller", Seller: Seller{Kind: "me", Name: "First"}})
	require.NoError(t, err)
	require.Equal(t, ProposalPending, first.State)

	// The live record is untouched until an operator approves.
	state, err := s.Load(ctx)
	require.NoError(t, err)
	require.Empty(t, state.Seller.Name)
	require.Zero(t, state.Revision)

	// A newer proposal for the same subject supersedes the earlier one.
	second, err := s.Propose(ctx, "agent", Edit{Kind: "seller", Seller: Seller{Kind: "me", Name: "Second"}})
	require.NoError(t, err)
	require.NotEqual(t, first.ID, second.ID)

	list, err := s.Proposals(ctx)
	require.NoError(t, err)
	states := map[int64]string{}
	for _, p := range list {
		states[p.ID] = p.State
	}
	require.Equal(t, ProposalSuperseded, states[first.ID])
	require.Equal(t, ProposalPending, states[second.ID])

	// A superseded proposal can no longer be approved.
	_, err = s.ApproveProposal(ctx, first.ID, "operator")
	require.ErrorIs(t, err, ErrProposalClosed)

	// Approving the open one applies it and closes it.
	approved, err := s.ApproveProposal(ctx, second.ID, "operator")
	require.NoError(t, err)
	require.Equal(t, ProposalApproved, approved.State)
	state, err = s.Load(ctx)
	require.NoError(t, err)
	require.Equal(t, "Second", state.Seller.Name)
	require.EqualValues(t, 1, state.Revision)

	// An invalid edit is refused and never stored.
	_, err = s.Propose(ctx, "agent", Edit{Revision: 1, Kind: "rule", ID: "open", Value: "go"})
	require.ErrorIs(t, err, ErrInvalid)
	open, err := s.Proposals(ctx)
	require.NoError(t, err)
	require.Len(t, open, 2, "an invalid proposal must not be stored")
}
