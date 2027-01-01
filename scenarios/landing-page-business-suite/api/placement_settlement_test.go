package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/packages/proto/contracts/moneyledger"
	"github.com/vrooli/vrooli/packages/proto/contracts/placement"
	sharedpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/shared"
	"landing-page-business-suite-api/internal/commerce"
	"landing-page-business-suite-api/internal/metrics"
	"landing-page-business-suite-api/internal/stripefacts"
)

// These controls come from the exercise's independent daily processor totals.
// Amounts are USD cents. Effective date can differ from processing date.
func privateStatement() stripefacts.Statement {
	from := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	s := stripefacts.Statement{Reference: "fixture_march", Account: "acct_fixture", Mode: "live", Currency: "usd",
		From: from, Through: from.AddDate(0, 1, 0), Taxes: map[string]int64{"ch_paid": 0, "ch_other": 0}, PendingRefunds: map[string]int64{},
		Daily: map[string]stripefacts.Control{
			"2026-03-01": {Count: 1, Principal: 5000, Fees: 175, Net: 4825},
			"2026-03-02": {Count: 1, Principal: 2000, Fees: 90, Net: 1910},
			"2026-03-03": {Count: 1, Principal: -600, Net: -600},
			"2026-03-04": {Count: 1, Principal: -400, Net: -400},
			"2026-03-05": {Count: 1, Principal: -2000, Fees: 150, Net: -2150},
			"2026-03-10": {Count: 1, Principal: 2000, Net: 2000},
			"2026-03-15": {Count: 1, Principal: 3000, Fees: 120, Net: 2880},
		},
	}
	add := func(day, hour, minute int, id, kind, status, charge, source string, principal, fee, net int64) {
		s.Movements = append(s.Movements, stripefacts.Movement{
			Account: s.Account, Currency: s.Currency, Mode: s.Mode, Effective: time.Date(2026, 3, day, hour, minute, 0, 0, time.UTC),
			ID: id, Kind: kind, Status: status, Charge: charge, Source: source, Amount: principal, Fee: &fee, Net: net, Available: true})
	}
	add(1, 23, 58, "initial", "capture", "succeeded", "ch_paid", "pi_paid", 5000, 175, 4825)
	add(4, 0, 0, "second", "refund", "succeeded", "ch_paid", "re_b", -400, 0, -400)
	add(3, 0, 0, "first", "refund", "succeeded", "ch_paid", "re_a", -600, 0, -600)
	add(10, 0, 0, "won", "return", "won", "ch_paid", "dp_test", 2000, 0, 2000)
	add(5, 0, 0, "loss", "dispute", "won", "ch_paid", "dp_test", -2000, 150, -2150)
	add(15, 0, 0, "cycle", "renewal", "succeeded", "ch_renewal", "in_cycle", 3000, 120, 2880)
	add(2, 0, 0, "other", "capture", "succeeded", "ch_other", "pi_private-unknown", 2000, 90, 1910)
	return s
}

type privateJournal struct {
	Scope    moneyledger.JournalScope
	Postings []*sharedpb.Posting
}

func localJournal(t *testing.T, s stripefacts.Statement) privateJournal {
	t.Helper()
	scope := moneyledger.JournalScope{Actor: "fixture-sales", Adapter: "fixture-sales", Account: "private", Book: "private", Currency: "USD", From: s.From, Through: s.Through}
	components, err := s.Components(scope)
	require.NoError(t, err)
	j := privateJournal{Scope: scope}
	for _, e := range components {
		e.Id = "posting-" + e.ExternalId
		j.Postings = append(j.Postings, &sharedpb.Posting{Id: e.Id, Actor: scope.Actor, Event: e})
	}
	return j
}

func TestRehearseSettlementBoundary(t *testing.T) {
	s := privateStatement()
	j := localJournal(t, s)
	require.Len(t, j.Postings, 11)
	good, err := s.Reconcile(j.Scope, j.Postings)
	require.NoError(t, err)
	require.EqualValues(t, 3675, good.Charges["ch_paid"].ProcessorNet)
	s.Movements = append(s.Movements, s.Movements...)
	slices.Reverse(s.Movements)
	repeat, err := s.Reconcile(j.Scope, j.Postings)
	require.NoError(t, err)
	require.Equal(t, good, repeat)
	for label, alter := range map[string]func(*stripefacts.Statement){
		"missing fee":          func(s *stripefacts.Statement) { s.Movements[0].Fee = nil },
		"FX":                   func(s *stripefacts.Statement) { s.Movements[0].Currency = "aud" },
		"test mixed with live": func(s *stripefacts.Statement) { s.Movements[1].Mode = "test" },
		"other account":        func(s *stripefacts.Statement) { s.Movements[0].Account = "acct_other" },
		"pending refund":       func(s *stripefacts.Statement) { s.Movements[2].Status = "pending" },
		"charge snapshot":      func(s *stripefacts.Statement) { s.Movements[2].Kind = "charge.refunded" },
		"object conflict":      func(s *stripefacts.Statement) { s.Movements[1].Source = "re_a" },
		"unknown charge":       func(s *stripefacts.Statement) { s.Movements[1].Charge = "missing" },
		"wrong dispute":        func(s *stripefacts.Statement) { s.Movements[3].Source = "unmatched" },
		"day drift":            func(s *stripefacts.Statement) { s.Movements[0].Effective = s.Movements[0].Effective.Add(time.Hour) },
		"residual":             func(s *stripefacts.Statement) { delete(s.Daily, "2026-03-04") },
		"changed repeat": func(s *stripefacts.Statement) {
			s.Movements = append(s.Movements, s.Movements[0])
			s.Movements[0].Source = "pi_other"
		},
	} {
		t.Run(label, func(t *testing.T) {
			x := privateStatement()
			alter(&x)
			_, err := x.Reconcile(j.Scope, j.Postings)
			require.ErrorIs(t, err, stripefacts.ErrSettlement)
		})
	}
	_, err = s.Reconcile(j.Scope, j.Postings[1:])
	require.ErrorIs(t, err, moneyledger.ErrUnreconciled)
}

// Each step exercises the same read model, with the journal coming either
// from a test double or a real local Money Ledger restart and retry.
func TestRetainedPlacementRevenue(t *testing.T) {
	ctx := t.Context()
	tx, run, published := seedPublishedVisits(t)
	q := testSelection(t, published)
	run(`UPDATE checkout_sessions SET subscription_id='sub_fixture',session_type='subscription' WHERE session_id='paid';
       UPDATE stripe_checkout_fees SET charge_id=CASE WHEN session_id='paid' THEN 'ch_paid' ELSE 'ch_other' END;
       DELETE FROM checkout_sessions WHERE session_id IN ('mixed','conflict');
       INSERT INTO stripe_webhook_events(stripe_event_id,stripe_object_id,livemode,status,event_type,payload_sha256,processed_at)
       VALUES ('init','in_initial',true,'processed','invoice.paid',repeat('f',64),'2026-03-02'),
              ('cycle_a','in_cycle',true,'processed','invoice.paid',repeat('f',64),'2026-03-15'),
              ('cycle_b','in_cycle',true,'processed','invoice.paid',repeat('e',64),'2026-03-15'),
              ('cum_1000','ch_paid',true,'processed','charge.refunded',repeat('f',64),'2026-03-04'),
              ('cum_600','ch_paid',true,'processed','charge.refunded',repeat('e',64),'2026-03-05');
       INSERT INTO stripe_cycle_payment_evidence(stripe_event_id,subscription_id,amount_minor,currency,paid_at)
       VALUES ('cycle_a','sub_fixture',3000,'usd','2026-03-15'), ('cycle_b','sub_fixture',3000,'usd','2026-03-15');`)
	s := privateStatement()
	j := localJournal(t, s)
	dir := os.Getenv("LPBS_PRIVATE_REPLAY")
	if dir != "" {
		data, err := os.ReadFile(filepath.Join(dir, "journal.json"))
		require.NoError(t, err)
		j = privateJournal{}
		require.NoError(t, json.Unmarshal(data, &j))
		require.Equal(t, "fixture-sales", j.Scope.Actor)
		t.Log("isolated Money Ledger restart and replay joined")
	}
	read := func(at time.Time) placement.Report {
		t.Helper()
		r, err := metrics.PlacementResults(ctx, tx, "fixture", q, at)
		require.NoError(t, err)
		require.NoError(t, r.Check(q, at))
		return r
	}
	observe := func(statement stripefacts.Statement, journal privateJournal) error {
		return commerce.ObserveReconciledSettlement(ctx, tx, "fixture", statement, journal.Scope, journal.Postings)
	}
	before := read(s.Through)
	require.Nil(t, before.Bundle[0].Settlement)
	require.Error(t, observe(s, privateJournal{j.Scope, j.Postings[:10]}))
	require.Equal(t, before, read(s.Through))
	// Effective-date history retains prior exposure after the dispute closes.
	for _, step := range []struct {
		day       int
		net, open int64
	}{
		{2, 4825, 0}, {5, 3825, 0}, {6, 1675, 2000}, {11, 3675, 0}, {16, 6555, 0},
	} {
		part := privateStatement()
		part.Reference = "private_" + time.Date(2026, 3, step.day, 0, 0, 0, 0, time.UTC).Format("02")
		part.Through = time.Date(2026, 3, step.day, 0, 0, 0, 0, time.UTC)
		if step.day == 2 {
			part.Through = part.Through.Add(2 * time.Minute)
		}
		part.Movements = slices.DeleteFunc(part.Movements, func(m stripefacts.Movement) bool { return !m.Effective.Before(part.Through) })
		for day := range part.Daily {
			if day > part.Through.Format(time.DateOnly) || day == part.Through.Format(time.DateOnly) && step.day != 2 {
				delete(part.Daily, day)
			}
		}

		if step.open > 0 {
			for i, m := range part.Movements {
				if m.Kind == "dispute" {
					part.Movements[i].Status = "open"
				}
			}
		}
		require.NoError(t, observe(part, localJournal(t, part)))
		// Payment was processed on day two, after day one's balance movement.
		at := part.Through
		if step.day == 2 {
			at = at.Add(time.Hour)
		}
		current := read(at).Releases[0].Week.Amounts[0].Settlement
		require.NotNil(t, current)
		require.Equal(t, step.net, current.ProcessorNet)
		require.Equal(t, step.open, current.Initial.Disputes)
		if step.open > 0 {
			require.Nil(t, current.InitialNet)
		}
		t.Logf("March %d snapshot, placement processor net %d, open disputes %d", step.day, current.ProcessorNet, current.Initial.Disputes)
	}
	for range 2 {
		slices.Reverse(s.Movements)
		require.NoError(t, observe(s, j))
	}
	after := read(s.Through)
	require.Equal(t, "complete", after.Coverage[4].State)
	require.EqualValues(t, 2, after.Bundle[0].Orders)
	require.EqualValues(t, 7000, after.Bundle[0].Gross)
	require.EqualValues(t, 8465, after.Bundle[0].Settlement.ProcessorNet)
	require.EqualValues(t, 535, after.Bundle[0].Settlement.Initial.Fees+after.Bundle[0].Settlement.Renewals.Fees)
	require.EqualValues(t, 1910, after.Unlinked[0].Settlement.ProcessorNet)
	c := after.Releases[0].Cohort
	require.EqualValues(t, 10, c.Sessions)
	require.EqualValues(t, 3, c.Starters)
	require.EqualValues(t, 1, c.Buyers)
	require.Nil(t, c.MatchedOffer)
	a := c.Amounts[0].Settlement
	require.EqualValues(t, 1000, a.Initial.Refunded)
	require.EqualValues(t, 4000, *a.NetSales)
	require.EqualValues(t, 3675, *a.InitialNet)
	require.EqualValues(t, 3000, a.RenewalGross)
	require.EqualValues(t, 6555, a.ProcessorNet)
	raw, err := json.MarshalIndent(map[string]any{"scope": "isolated settlement replay", "selection": q, "report": after}, "", "  ")
	require.NoError(t, err)
	for _, str := range []string{"pi_paid", "acct_fixture", "private-person", "ch_paid", "dp_test", "sub_fixture", "fixture-sales"} {
		require.NotContains(t, string(raw), str)
	}
	if dir != "" {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "report.json"), raw, 0600))
	}
	t.Logf("10 eligible sessions, 3 started, 1 bought. 5000 linked of 7000 gross. 10000 with renewals less 1000 refunded and 535 fees = 8465, zero residual.")
	// A later reversal belongs to the original paid visit. It must not
	// rewrite the March receipt or create a new customer in April.
	late := privateStatement()
	late.Reference = "fixture_april"
	late.Through = s.Through.AddDate(0, 0, 6)
	adjustment := late.Movements[1]
	adjustment.ID, adjustment.Source = "late", "re_late"
	adjustment.Effective = s.Through.AddDate(0, 0, 5)
	adjustment.Amount, adjustment.Net = -500, -500
	late.Movements = append(late.Movements, adjustment)
	late.Daily["2026-04-06"] = stripefacts.Control{Count: 1, Principal: -500, Net: -500}
	lateBook := localJournal(t, late)
	require.NoError(t, observe(late, lateBook))
	corrected := read(late.Through)
	require.EqualValues(t, 2, corrected.Bundle[0].Orders)
	require.EqualValues(t, 7965, corrected.Bundle[0].Settlement.ProcessorNet)
	require.EqualValues(t, 3175, *corrected.Releases[0].Cohort.Amounts[0].Settlement.InitialNet)
	require.Equal(t, after, read(s.Through))
	require.NotEqual(t, after.Digest, corrected.Digest)
	if dir != "" {
		raw, err = json.MarshalIndent(map[string]any{"scope": "isolated settlement replay", "selection": q, "report": corrected}, "", "  ")
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "late.json"), raw, 0600))
	}
	run(`DELETE FROM stripe_checkout_fees WHERE session_id='paid'`)
	missing := read(s.Through)
	require.EqualValues(t, 7000, missing.Bundle[0].Gross)
	require.Nil(t, missing.Bundle[0].Settlement)
	require.Nil(t, missing.Releases[0].Week.Amounts[0].Settlement)
	require.Error(t, observe(s, j))
}
