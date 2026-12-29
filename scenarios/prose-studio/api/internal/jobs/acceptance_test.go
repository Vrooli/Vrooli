package jobs

import (
	"context"
	"strings"
	"testing"
	"time"

	"prose-studio/internal/inspection"

	"github.com/stretchr/testify/require"
)

func humanDetector(_ context.Context, _ string) (inspection.LocalReading, bool) {
	return inspection.LocalReading{AILikelihood: 0.1, Band: "human", Confident: true, Reliability: "prior"}, true
}

func aiDetector(_ context.Context, _ string) (inspection.LocalReading, bool) {
	return inspection.LocalReading{AILikelihood: 0.93, Band: "ai", Confident: true, Reliability: "prior"}, true
}

func unavailableDetector(_ context.Context, _ string) (inspection.LocalReading, bool) {
	return inspection.LocalReading{}, false
}

func checkByID(t *testing.T, report AcceptanceReport, id string) Check {
	t.Helper()
	for _, c := range report.Checks {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("check %q missing from %#v", id, report.Checks)
	return Check{}
}

const cleanResume = "Jordan Fox\njordan.fox@example.com\n\nExperience\nSenior Engineer, Acme\nJanuary 2020 - December 2024\nLed 12 engineers on the platform team.\n\nSkills\nGo, React, SQL"

func TestEvaluateRunsEveryCheckWithLocalDetectorScore(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	report := Evaluate(context.Background(), AcceptanceInput{
		Kind:       KindResume,
		Content:    cleanResume,
		Company:    "Acme",
		Facts:      []Fact{{ID: "f1", Label: "Scale", Content: "Led 12 engineers on the platform team."}},
		CapturedAt: now.Add(-48 * time.Hour),
		Now:        now,
		Detector:   humanDetector,
	})

	require.Equal(t, "pass", report.Verdict)
	require.True(t, report.Detector.Available)
	require.InDelta(t, 0.1, report.Detector.AILikelihood, 0.0001)
	for _, id := range []string{"ai-detection", "employment-gap", "ats-parse", "used-facts", "one-company", "stale-posting"} {
		require.Equal(t, StatusPass, checkByID(t, report, id).Status, "check %s", id)
	}
	ai := checkByID(t, report, "ai-detection")
	require.NotNil(t, ai.Score)
	require.InDelta(t, 0.1, *ai.Score, 0.0001)
	require.Contains(t, ai.Evidence[0], "band=human")
}

func TestEvaluateFailsTheWholeMaterialOnAMachineReading(t *testing.T) {
	report := Evaluate(context.Background(), AcceptanceInput{
		Kind: KindResume, Content: cleanResume, Company: "Acme",
		Facts:    []Fact{{ID: "f1", Content: "Led 12 engineers on the platform team."}},
		Now:      time.Now().UTC(),
		Detector: aiDetector,
	})
	ai := checkByID(t, report, "ai-detection")
	require.Equal(t, StatusFail, ai.Status)
	require.True(t, ai.Blocking)
	require.Equal(t, "fail", report.Verdict)
}

func TestEvaluateAbstainsWhenTheDetectorIsUnavailable(t *testing.T) {
	report := Evaluate(context.Background(), AcceptanceInput{
		Kind: KindResume, Content: cleanResume, Company: "Acme",
		Facts:    []Fact{{ID: "f1", Content: "Led 12 engineers on the platform team."}},
		Now:      time.Now().UTC(),
		Detector: unavailableDetector,
	})
	ai := checkByID(t, report, "ai-detection")
	require.Equal(t, StatusSkipped, ai.Status)
	require.False(t, report.Detector.Available)
}

func TestEmploymentGapIsFlaggedForReview(t *testing.T) {
	content := "Ada Vance\nada@example.com\n\nExperience\nEngineer, Acme\nJanuary 2015 - December 2017\nEngineer, Globex\nSeptember 2018 - December 2020"
	report := Evaluate(context.Background(), AcceptanceInput{
		Kind: KindResume, Content: content, Company: "Acme",
		OtherCompanies: []string{"Globex"},
		Now:            time.Now().UTC(),
		Detector:       humanDetector,
	})
	gap := checkByID(t, report, "employment-gap")
	require.Equal(t, StatusWarn, gap.Status, "gap detail: %s", gap.Detail)
	require.NotEmpty(t, gap.Evidence)
	// Globex is named as a past employer and is also in the "other companies" list,
	// so the one-company check flags it as a foreign reference.
	require.Equal(t, StatusFail, checkByID(t, report, "one-company").Status)
}

func TestOneCompanyCheckRejectsAWrongEmployerAndMissingTarget(t *testing.T) {
	letter := "Dear Globex team,\n\nI am excited to join Globex. " + strings.Repeat("I bring relevant experience and would welcome a conversation. ", 8)
	report := Evaluate(context.Background(), AcceptanceInput{
		Kind: KindCoverLetter, Content: letter, Company: "Acme",
		OtherCompanies: []string{"Globex"},
		Now:            time.Now().UTC(),
		Detector:       humanDetector,
	})
	one := checkByID(t, report, "one-company")
	require.Equal(t, StatusFail, one.Status)
	require.True(t, one.Blocking)
	require.Contains(t, strings.Join(one.Evidence, " "), "Globex")
}

func TestAtsCheckFailsOnUnresolvedPlaceholdersInALetter(t *testing.T) {
	letter := "Dear [Company] team,\n\nI am interested in the role because [describe one result using a fact from your evidence bank].\n\nRegards,\n[Your name]"
	report := Evaluate(context.Background(), AcceptanceInput{
		Kind: KindCoverLetter, Content: letter, Company: "Acme",
		Now:      time.Now().UTC(),
		Detector: humanDetector,
	})
	ats := checkByID(t, report, "ats-parse")
	require.Equal(t, StatusFail, ats.Status)
	require.True(t, ats.Blocking)
	require.NotEmpty(t, ats.Evidence)
}

func TestStalePostingFilterUsesTheCaptureDate(t *testing.T) {
	now := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	fresh := Evaluate(context.Background(), AcceptanceInput{
		Kind: KindResume, Content: cleanResume,
		Facts:      []Fact{{ID: "f1", Content: "Led 12 engineers on the platform team."}},
		CapturedAt: now.Add(-3 * 24 * time.Hour), Now: now, Detector: humanDetector,
	})
	require.Equal(t, StatusPass, checkByID(t, fresh, "stale-posting").Status)

	stale := Evaluate(context.Background(), AcceptanceInput{
		Kind: KindResume, Content: cleanResume,
		Facts:      []Fact{{ID: "f1", Content: "Led 12 engineers on the platform team."}},
		CapturedAt: now.Add(-10 * 24 * time.Hour), Now: now, Detector: humanDetector,
	})
	check := checkByID(t, stale, "stale-posting")
	require.Equal(t, StatusFail, check.Status)
	require.True(t, check.Blocking)
	require.Contains(t, check.Evidence[0], "10 days ago")
}

func TestStalePostingPrefersAnExplicitPostedDate(t *testing.T) {
	now := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	report := Evaluate(context.Background(), AcceptanceInput{
		Kind: KindResume, Content: cleanResume,
		Facts:    []Fact{{ID: "f1", Content: "Led 12 engineers on the platform team."}},
		PostedAt: now.Add(-20 * 24 * time.Hour), CapturedAt: now.Add(-1 * 24 * time.Hour),
		Now: now, Detector: humanDetector,
	})
	require.Equal(t, StatusFail, checkByID(t, report, "stale-posting").Status)
}

func TestAtsCheckFlagsAMalformedResume(t *testing.T) {
	report := Evaluate(context.Background(), AcceptanceInput{
		Kind: KindResume, Content: "Experience\n2020 - 2024\nBuilt things with Go",
		Now: time.Now().UTC(), Detector: humanDetector,
	})
	ats := checkByID(t, report, "ats-parse")
	require.Equal(t, StatusFail, ats.Status)
	require.Contains(t, strings.Join(ats.Evidence, " "), "no name line")
	require.Contains(t, strings.Join(ats.Evidence, " "), "no email address")
}

func TestUsedFactsCheckFailsOnAnUnsupportedFigure(t *testing.T) {
	report := Evaluate(context.Background(), AcceptanceInput{
		Kind: KindResume, Content: "Jordan Fox\njordan@example.com\nExperience\nEngineer\n2020 - 2024\nIncreased revenue by 50%.",
		Now: time.Now().UTC(), Detector: humanDetector,
	})
	facts := checkByID(t, report, "used-facts")
	require.Equal(t, StatusFail, facts.Status)
	require.Contains(t, strings.Join(facts.Evidence, " "), "50%")
}

func TestServiceAcceptanceLoadsSavedMaterialAndDetectorAbstainsWithoutBinary(t *testing.T) {
	t.Setenv("PROSEDETECT_BIN", "")
	t.Setenv("PATH", t.TempDir())
	ctx := t.Context()
	s := newService(t)
	opening, err := s.CreateOpening(ctx, Opening{Company: "Acme", Title: "Engineer", Description: "Go and React"})
	require.NoError(t, err)
	fact, err := s.CreateFact(ctx, Fact{Label: "Scale", Content: "Led 12 engineers on the platform team."})
	require.NoError(t, err)
	resume, err := s.CreateResume(ctx, Resume{OpeningID: opening.ID, Title: "Acme resume", Content: cleanResume, FactIDs: []string{fact.ID}})
	require.NoError(t, err)

	report, err := s.Acceptance(ctx, AcceptanceRequest{
		Kind: KindResume, ID: resume.ID,
		Now: "2026-12-29T12:00:00Z",
	})
	require.NoError(t, err)
	require.Equal(t, resume.ID, report.MaterialID)
	require.Equal(t, "Acme", report.Company)
	require.Equal(t, StatusSkipped, checkByID(t, report, "ai-detection").Status)
	require.Equal(t, StatusPass, checkByID(t, report, "used-facts").Status)
	require.Equal(t, StatusPass, checkByID(t, report, "ats-parse").Status)
}

func TestServiceAcceptanceRejectsAnUnknownKind(t *testing.T) {
	_, err := newService(t).Acceptance(context.Background(), AcceptanceRequest{Kind: "blog", Content: "x"})
	require.ErrorIs(t, err, ErrInvalid)
}
