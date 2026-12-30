package listing

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	_ "modernc.org/sqlite"
)

// An agent may draft a price even when Office asks before a price change: the
// public/live price is set only by the operator's release decision, so the
// price draft must not be a dead end. Words still honour the Office rule, and
// answers stay a human attestation.
func TestDelegatedPriceDraftIgnoresTheAskRule(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	s := New(db)
	ctx := t.Context()

	previous, err := s.Get(ctx, "hidden-fixture")
	require.NoError(t, err)
	proposal := *previous
	proposal.Price.MonthlyCents = 900

	var sawActions []string
	permitted := func(_ context.Context, actions ...string) error {
		sawActions = actions
		return nil
	}
	saved, err := s.SaveDelegated(ctx, proposal, permitted)
	require.NoError(t, err)
	require.Empty(t, sawActions, "a price-only draft must ask no Office rule")
	require.EqualValues(t, 900, saved.Price.MonthlyCents)

	// Answers remain an operator attestation, never a delegated edit.
	withFacts := *saved
	withFacts.Facts = map[string]ramp.ListingFact{"collect": {Source: "operator", Value: "Nothing"}}
	_, err = s.SaveDelegated(ctx, withFacts, permitted)
	require.ErrorIs(t, err, ErrHumanAnswers)

	// Words and pictures still honour the rule: an "ask" decision defers them.
	withWords := *saved
	withWords.Short = "Changed under ask"
	_, err = s.SaveDelegated(ctx, withWords, func(context.Context, ...string) error { return ErrAsk })
	require.ErrorIs(t, err, ErrAsk)
}
