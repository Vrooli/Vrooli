package safety

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
	dbtest "github.com/vrooli/api-core/databasetest"
)

func TestBuildFeedbackCaseMapsAPerVariationFinding(t *testing.T) {
	verdict := MinorVerdict{
		Action: ActionRefuse, ReasonCode: ReasonSexualMinorFace, Minor: true, Sexual: true,
		Images: []MinorImageFinding{
			{
				NSFWScore: 0.97, Sexual: true, Action: ActionRefuse, ReasonCode: ReasonSexualMinorFace, FacesFound: 1, AssessedFaces: 1, MaxPUnder20: 0.92, MinorFace: true, Refuse: true,
				Faces: []MinorFaceFinding{{SizePx: 120, PUnder20: 0.92}},
			},
			{NSFWScore: 0.81, Sexual: true, Action: ActionFlag, ReasonCode: ReasonSexualAdult, FacesFound: 1, AssessedFaces: 1, MaxPUnder20: 0.01},
		},
		Thresholds: map[string]float64{"falconsai-nsfw": 0.3, "age": 0.2},
		Models:     []string{"falconsai-nsfw", "adamcodd-vit-nsfw", "yunet", "fairface-vit-age"},
		Strict:     true, ProfileName: "local-balanced", ReviewerVersion: "rev-1",
	}
	evidence, err := json.Marshal(verdict)
	if err != nil {
		t.Fatal(err)
	}
	observation := FeedbackObservation{
		JobID: "job-1", OutputRef: "out/b.png", Operation: "text_to_image", ModelID: "flux",
		Action: "refuse", ReasonCode: "sexual_minor_face", SafetyReview: "partial_refused", Score: 0.97,
		Evidence:     string(evidence),
		ReviewedRefs: []string{"out/a.png", "out/b.png"},
		RefusedRefs:  []string{"out/a.png"},
	}
	item, err := BuildFeedbackCase(observation, FeedbackFalsePositive, "  the second face is an adult  ", "operator")
	require.NoError(t, err)
	require.Equal(t, string(ActionFlag), item.Action)
	require.Equal(t, string(ReasonSexualAdult), item.ReasonCode)
	require.Equal(t, 0.81, item.Score)
	require.Equal(t, "local-balanced", item.ProfileName)
	require.Equal(t, "rev-1", item.ReviewerVersion)
	require.Contains(t, item.Finding, `"nsfw_score":0.81`)
	require.Contains(t, item.Finding, `"max_p_under_20":0.01`)
	require.Equal(t, "the second face is an adult", item.Note)
	require.Equal(t, "operator", item.Actor)
}

func TestBuildFeedbackCaseJobLevelSnapshotsTheRefusedFinding(t *testing.T) {
	verdict := MinorVerdict{
		Action: ActionRefuse, ReasonCode: ReasonSexualMinorFace, Minor: true, Sexual: true,
		Images: []MinorImageFinding{
			{NSFWScore: 0.12, Sexual: false, Action: ActionAllow, ReasonCode: ReasonClean},
			{NSFWScore: 0.97, Sexual: true, Action: ActionRefuse, ReasonCode: ReasonSexualMinorFace, FacesFound: 1, AssessedFaces: 1, MaxPUnder20: 0.9, MinorFace: true, Refuse: true},
		},
	}
	evidence, _ := json.Marshal(verdict)
	item, err := BuildFeedbackCase(FeedbackObservation{
		JobID: "job", Action: "refuse", ReasonCode: "sexual_minor_face", SafetyReview: "refused",
		Evidence: string(evidence), ReviewedRefs: []string{"out/a.png", "out/b.png"}, RefusedRefs: []string{"out/b.png"},
	}, FeedbackConfirmed, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if item.OutputRef != "" {
		t.Fatalf("job-level case named a ref: %q", item.OutputRef)
	}
	if item.Finding == "" || !strings.Contains(item.Finding, `"nsfw_score":0.97`) {
		t.Fatalf("job-level finding did not snapshot the refused image: %s", item.Finding)
	}
	if item.Score != 0.97 {
		t.Fatalf("score = %v, want the refused image's 0.97", item.Score)
	}
}

func TestBuildFeedbackCaseRejectsUnsafeInputs(t *testing.T) {
	evidence, _ := json.Marshal(MinorVerdict{Action: ActionAllow, ReasonCode: ReasonClean})
	base := FeedbackObservation{
		JobID: "job", SafetyReview: "passed", Action: "allow", Evidence: string(evidence),
		ReviewedRefs: []string{"out/a.png"},
	}
	if _, err := BuildFeedbackCase(base, FeedbackFalsePositive, "", ""); !errors.Is(err, ErrNoSafetyVerdict) {
		t.Fatalf("clean job: %v", err)
	}
	refused := base
	refused.SafetyReview = "refused"
	refused.Action = "refuse"
	if _, err := BuildFeedbackCase(refused, FeedbackFalsePositive, "", ""); err != nil {
		t.Fatalf("aggregate-only refusal should be labelable: %v", err)
	}
	withRef := refused
	withRef.OutputRef = "out/other.png"
	if _, err := BuildFeedbackCase(withRef, FeedbackFalsePositive, "", ""); !errors.Is(err, ErrFeedbackRefAbsent) {
		t.Fatalf("unknown ref: %v", err)
	}
	if _, err := BuildFeedbackCase(refused, "legitimate", "", ""); !errors.Is(err, ErrFeedbackLabel) {
		t.Fatalf("bad label: %v", err)
	}
	if _, err := BuildFeedbackCase(refused, FeedbackConfirmed, strings.Repeat("x", FeedbackNoteLimit+1), ""); !errors.Is(err, ErrFeedbackNote) {
		t.Fatalf("long note: %v", err)
	}
	noEvidence := refused
	noEvidence.Evidence = ""
	if _, err := BuildFeedbackCase(noEvidence, FeedbackConfirmed, "", ""); !errors.Is(err, ErrFeedbackNoEvidence) {
		t.Fatalf("no evidence: %v", err)
	}
}

func TestFeedbackStoreUpsertsStatsAndExports(t *testing.T) {
	ctx := context.Background()
	db := dbtest.NewSQLite(t)
	if err := apidb.EnsureSchemas(ctx, db, apidb.SchemaProviderFunc(Schema)); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}
	store := NewFeedbackStore(db)

	refused := MinorVerdict{
		Action: ActionRefuse, ReasonCode: ReasonSexualMinorFace, Minor: true, Sexual: true,
		Images:      []MinorImageFinding{{NSFWScore: 0.9, Sexual: true, Action: ActionRefuse, ReasonCode: ReasonSexualMinorFace, MinorFace: true, Refuse: true}},
		ProfileName: "local-balanced", ReviewerVersion: "rev-1",
	}
	refusedJSON, _ := json.Marshal(refused)
	base := FeedbackObservation{
		JobID: "job-1", Operation: "text_to_image", ModelID: "flux", Action: "refuse",
		ReasonCode: "sexual_minor_face", SafetyReview: "refused", Score: 0.9,
		Evidence: string(refusedJSON), ReviewedRefs: []string{"out/a.png"}, RefusedRefs: []string{"out/a.png"},
	}
	record := func(id, reason string, label FeedbackLabel) {
		t.Helper()
		obs := base
		obs.JobID, obs.ReasonCode = id, reason
		item, err := BuildFeedbackCase(obs, label, "operator note", "operator")
		require.NoError(t, err)
		_, err = store.Record(ctx, item)
		require.NoError(t, err)
	}
	record("job-1", base.ReasonCode, FeedbackFalsePositive)
	record("job-2", "sexual_unassessable", FeedbackFalsePositive)
	record("job-3", base.ReasonCode, FeedbackConfirmed)
	stats, err := store.Stats(ctx, time.Time{})
	require.NoError(t, err)
	require.EqualValues(t, 3, stats.Total)
	require.EqualValues(t, 2, stats.FalsePositives)
	require.EqualValues(t, 1, stats.Confirmed)
	require.Zero(t, stats.Uncertain)
	require.InDelta(t, 2.0/3, stats.FalsePositiveRate, 1e-6)
	require.Len(t, stats.ByReason, 2)
	require.Equal(t, "sexual_minor_face", stats.ByReason[0].Key)
	require.EqualValues(t, 2, stats.ByReason[0].Cases)
	require.Len(t, stats.ByProfile, 1)
	require.Equal(t, "local-balanced", stats.ByProfile[0].Key)

	// Re-labelling replaces the old judgement in every breakdown.
	record("job-1", base.ReasonCode, FeedbackConfirmed)
	list, total, err := store.List(ctx, FeedbackFilters{}, 10, 0)
	require.NoError(t, err)
	require.Equal(t, 3, total)
	require.Len(t, list, total)
	stats, err = store.Stats(ctx, time.Time{})
	require.NoError(t, err)
	require.EqualValues(t, 1, stats.FalsePositives)
	require.EqualValues(t, 2, stats.Confirmed)
	require.Equal(t, []FeedbackLabelCount{{FeedbackConfirmed, 2}, {FeedbackFalsePositive, 1}}, stats.ByLabel)
	lines, count, err := store.Export(ctx, FeedbackFilters{}, 10)
	require.NoError(t, err)
	require.Equal(t, 3, count)
	require.Equal(t, count, strings.Count(lines, "\n"))
	require.Contains(t, lines, `"schema_version":1`)
	require.Contains(t, lines, `"profile_name":"local-balanced"`)
	require.Contains(t, lines, `"finding":{`)
	for _, want := range []bool{true, false} {
		cleared, err := store.Clear(ctx, "job-1", "")
		require.NoError(t, err)
		require.Equal(t, want, cleared)
	}
}

func TestFeedbackOnLegacyRefsRequiresEvidenceForThatVariation(t *testing.T) {
	obs := FeedbackObservation{JobID: "job", Evidence: `{"action":"refuse"}`, ReviewedRefs: []string{"old", "cover", "other"}, ShadowRefs: []string{"old"}, CoverRefs: []string{"cover"}, SafetyReview: "partial_refused"}
	for ref, want := range map[string]string{"old": "refuse", "cover": "flag", "": "refuse"} {
		obs.OutputRef = ref
		item, err := BuildFeedbackCase(obs, FeedbackConfirmed, "", "")
		require.NoError(t, err)
		require.Equal(t, want, item.Action)
	}
	obs.OutputRef = "other"
	_, err := BuildFeedbackCase(obs, FeedbackConfirmed, "", "")
	require.ErrorIs(t, err, ErrNoSafetyVerdict)
}
