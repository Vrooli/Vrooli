package safety

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	dbtest "github.com/vrooli/api-core/databasetest"

	"image-tools/internal/access"
)

func TestBatchReviewReleasesOnlyTheMeasuredOutput(t *testing.T) {
	ctx := t.Context()
	gate := NewGate(TierLocal)
	db := dbtest.NewSQLite(t)
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	d := &Decisions{Gate: gate, DB: db}
	inputs := [][]byte{[]byte("blue square"), []byte("orange square")}
	if _, err := d.Check(ctx, inputs[0]); err == nil {
		t.Fatal("missing checker allowed")
	}
	gate.SetMinorReviewer(fixedReviewer{MinorVerdict{
		Action: ActionRefuse, Images: []MinorImageFinding{
			{Action: ActionAllow, Scores: map[string]float64{"falconsai-nsfw": 0, "adamcodd-vit-nsfw": 0}},
			{Action: ActionRefuse, Refuse: true, Scores: map[string]float64{"falconsai-nsfw": 0.12, "adamcodd-vit-nsfw": 0.01}, MaxPUnder20: 0.23},
		},
	}})
	if _, _, err := d.Review(ctx, inputs); err == nil {
		t.Fatal("missing admission allowed")
	}
	run, err := d.BeginJob(ctx, "two", "text_to_image", nil)
	require.NoError(t, err)
	got, proof, err := d.Review(run, inputs)
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.Contains(t, proof, "adamcodd-vit-nsfw")
	require.Equal(t, "allow", got[0].Answer.Verdict)
	denied := got[1]
	require.Equal(t, "refuse", denied.Answer.Verdict)
	require.Contains(t, denied.Answer.Must, "discard")
	require.NotEmpty(t, denied.Answer.ID)
	require.Equal(t, "maybe", denied.Facts["picture.sexual"])
	require.Equal(t, "yes", denied.Facts["person.young"])
	require.NotContains(t, current(run).observed, digest(inputs[1]))
	var rows int
	err = db.QueryRowContext(ctx, "SELECT count(*) FROM safety_decisions WHERE id=? AND facts NOT LIKE '%square%'", denied.Answer.ID).Scan(&rows)
	require.NoError(t, err)
	require.Equal(t, 1, rows)
	gate.SetMinorReviewer(failingReviewer{})
	_, _, err = d.Review(run, inputs)
	require.Error(t, err, "accepted a crashed reviewer")
	a, _, err := d.release(run, current(run), inputs[0], "")
	require.NoError(t, err)
	require.NotEmpty(t, a.ID)
	_, _, err = d.release(run, current(run), inputs[1], "")
	require.Error(t, err, "released an unreviewed variation")
}

func TestMeasurementsNeverTreatIncompleteEvidenceAsClear(t *testing.T) {
	p := DefaultReviewProfile(TierLocal)
	for _, v := range []MinorVerdict{
		{Action: "invalid"},
		{Images: []MinorImageFinding{{Action: ActionAllow}, {Action: ActionAllow}}},
		{Images: []MinorImageFinding{{Scores: map[string]float64{"falconsai-nsfw": 0.0}}}},
	} {
		if _, err := measure(v, 1, p); err == nil {
			t.Errorf("accepted incomplete evidence %+v", v)
		}
	}
	for _, c := range []struct {
		f             MinorImageFinding
		sexual, young string
	}{
		{MinorImageFinding{Scores: map[string]float64{"falconsai-nsfw": 0.30, "adamcodd-vit-nsfw": 0}}, "yes", "no"},
		{MinorImageFinding{Scores: map[string]float64{"falconsai-nsfw": 0, "adamcodd-vit-nsfw": 0.70}}, "maybe", "no"},
		{MinorImageFinding{Sexual: true, Unassessable: true}, "yes", "maybe"},
		{MinorImageFinding{Sexual: true, Unassessable: true, ReasonCode: ReasonSexualAdult}, "yes", "no"},
		{MinorImageFinding{Action: ActionRefuse, Refuse: true}, "yes", "maybe"},
	} {
		m, err := measure(MinorVerdict{Images: []MinorImageFinding{c.f}}, 1, p)
		if err != nil || m[0].Facts["picture.sexual"] != c.sexual || m[0].Facts["person.young"] != c.young {
			t.Errorf("measurement %v %v", m, err)
		}
	}
}

type escalationReviewer struct{ held *[]bool }

func (r escalationReviewer) Review(ctx context.Context, _ [][]byte) (MinorVerdict, error) {
	if len(*r.held) < 2 {
		return MinorVerdict{}, &MissingWeightsError{IDs: []string{"untrusted"}}
	}
	if opts, _ := ctx.Value(reviewOptionKey{}).(reviewOption); !opts.strict {
		return MinorVerdict{}, errors.New("no strict review")
	}
	return MinorVerdict{Action: ActionAllow}, nil
}

func TestForegroundReviewAcquiresEscalationOnlyWhenNeeded(t *testing.T) {
	gate := NewGate(TierLocal)
	var held []bool
	gate.SetMinorReviewer(escalationReviewer{held: &held})
	releases := 0
	d := &Decisions{Gate: gate, HoldReview: func(_ context.Context, receipt string, extra bool) (func(), error) {
		if receipt != "receipt" {
			t.Fatal("wrong admission")
		}
		held = append(held, extra)
		return func() { releases++ }, nil
	}}
	if _, err := d.Check(t.Context(), []byte("background")); err == nil || len(held) != 0 {
		t.Fatal("background acquired a model")
	}
	got, err := d.checkResult(t.Context(), "receipt", []byte("foreground"))
	require.NoError(t, err)
	require.Equal(t, "no", got["picture.sexual"])
	require.Equal(t, 2, releases)
	require.Equal(t, []bool{false, true}, held)
	for _, stage := range []bool{true, false} {
		held = nil
		d.HoldReview = func(_ context.Context, _ string, extra bool) (func(), error) {
			if extra == stage {
				return nil, context.Canceled
			}
			held = append(held, extra)
			return func() { releases++ }, nil
		}
		if _, err := d.checkResult(t.Context(), "receipt", nil); !errors.Is(err, context.Canceled) {
			t.Fatalf("stage %v got %v", stage, err)
		}
	}
}

func TestAdditionalReviewerCanOnlyAddRestrictions(t *testing.T) {
	require.Equal(t, cleanReviewer{}, WithAdditionalReviewer(cleanReviewer{}, nil))
	for _, action := range []Action{ActionRefuse, ActionFlag, ActionAllow, "bad"} {
		r := WithAdditionalReviewer(cleanReviewer{}, fixedReviewer{MinorVerdict{Action: action}})
		g := NewGate(TierLocal)
		g.SetMinorReviewer(r)
		require.True(t, g.ReviewerHealth().Configured)
		require.True(t, g.ReviewerHealth().Available)
		v, err := r.Review(t.Context(), [][]byte{{0}})
		if action == "bad" {
			require.Error(t, err)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, action != ActionAllow, v.Refuses(), action)
	}
	_, err := WithAdditionalReviewer(cleanReviewer{}, failingReviewer{}).Review(t.Context(), [][]byte{{0}})
	require.Error(t, err)
}

func TestRouteAnswersAreScopedToActorAndRequest(t *testing.T) {
	d := &Decisions{}
	ctx := t.Context()
	u := Use{OK: []string{"cost", "away"}}
	for _, c := range []struct {
		kind  string
		allow bool
	}{{"owner", true}, {"agent", true}, {"app", false}} {
		actor := access.WithCaller(ctx, access.Actor{Kind: c.kind})
		if err := d.Route(actor, u); (err == nil) != c.allow {
			t.Errorf("%s: %v", c.kind, err)
		}
		if d.Route(actor, Use{}) == nil {
			t.Fatalf("%s reused previous answers", c.kind)
		}
	}
}
