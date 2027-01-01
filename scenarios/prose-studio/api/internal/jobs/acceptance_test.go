package jobs

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"prose-studio/internal/inspection"

	"github.com/stretchr/testify/require"
)

func humanDetector(_ context.Context, _ string) (inspection.LocalReading, bool) {
	return inspection.LocalReading{AILikelihood: 0.1, Band: "human", Confident: true, Reliability: "fitted", CalibrationID: "test-fitted"}, true
}

func aiDetector(_ context.Context, _ string) (inspection.LocalReading, bool) {
	return inspection.LocalReading{AILikelihood: 0.93, Band: "ai", Confident: true, Reliability: "fitted", CalibrationID: "test-fitted"}, true
}

func priorHumanDetector(_ context.Context, _ string) (inspection.LocalReading, bool) {
	return inspection.LocalReading{AILikelihood: 0.1, Band: "human", Confident: true, Reliability: "prior", CalibrationID: "prosedetect-prior"}, true
}

func priorAIDetector(_ context.Context, _ string) (inspection.LocalReading, bool) {
	return inspection.LocalReading{AILikelihood: 0.93, Band: "ai", Confident: true, Reliability: "prior", CalibrationID: "prosedetect-prior"}, true
}

func mixedDetector(_ context.Context, _ string) (inspection.LocalReading, bool) {
	return inspection.LocalReading{AILikelihood: 0.55, Band: "mixed", Confident: true, Reliability: "fitted", CalibrationID: "test-fitted"}, true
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
	require.True(t, report.Detector.Calibrated)
	require.Equal(t, "test-fitted", report.Detector.CalibrationID)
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

func TestEvaluateWarnsOnAMixedReadingAndStillReviews(t *testing.T) {
	report := Evaluate(context.Background(), AcceptanceInput{
		Kind: KindResume, Content: cleanResume, Company: "Acme",
		Facts:    []Fact{{ID: "f1", Content: "Led 12 engineers on the platform team."}},
		Now:      time.Now().UTC(),
		Detector: mixedDetector,
	})
	ai := checkByID(t, report, "ai-detection")
	require.Equal(t, StatusWarn, ai.Status)
	require.False(t, ai.Blocking)
	require.True(t, report.Detector.Calibrated)
	require.Equal(t, "review", report.Verdict)
}

func TestUncalibratedPriorIsAdvisoryAndNeverDecidesAcceptance(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	for name, detector := range map[string]func(context.Context, string) (inspection.LocalReading, bool){
		"human band": priorHumanDetector,
		"ai band":    priorAIDetector,
	} {
		t.Run(name, func(t *testing.T) {
			report := Evaluate(context.Background(), AcceptanceInput{
				Kind: KindResume, Content: cleanResume, Company: "Acme",
				Facts:      []Fact{{ID: "f1", Content: "Led 12 engineers on the platform team."}},
				CapturedAt: now.Add(-48 * time.Hour), Now: now,
				Detector: detector,
			})
			ai := checkByID(t, report, "ai-detection")
			require.Equal(t, StatusWarn, ai.Status)
			require.False(t, ai.Blocking)
			require.False(t, report.Detector.Calibrated)
			require.Equal(t, "prosedetect-prior", report.Detector.CalibrationID)
			require.Contains(t, strings.Join(ai.Evidence, " "), "uncalibrated=true")
			require.Contains(t, strings.ToLower(ai.Detail), "advisory")
			require.Equal(t, "review", report.Verdict)
			require.Contains(t, strings.ToLower(strings.Join(report.Limitations, " ")), "uncalibrated")
			// Every non-detector criterion passed, so only the advisory warning remains.
			for _, id := range []string{"employment-gap", "ats-parse", "used-facts", "one-company", "stale-posting"} {
				require.Equal(t, StatusPass, checkByID(t, report, id).Status, "check %s", id)
			}
		})
	}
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

func TestUsedFactsCheckReportsClaimSources(t *testing.T) {
	content := "Jordan Fox\njordan@example.com\n\nExperience\nSenior Engineer, Acme\nJanuary 2020 - December 2024\nLed 12 engineers on the platform team."
	report := Evaluate(context.Background(), AcceptanceInput{
		Kind: KindResume, Content: content, Company: "Acme",
		Facts: []Fact{{
			ID: "f1", Label: "Team scale", Content: "Led 12 engineers on the platform team.",
			Source: "2024 performance review, Acme",
		}},
		Now: time.Now().UTC(), Detector: humanDetector,
	})
	facts := checkByID(t, report, "used-facts")
	require.Equal(t, StatusPass, facts.Status)
	require.Contains(t, strings.Join(facts.Evidence, " "), "source: 2024 performance review, Acme")
	require.Len(t, report.ClaimSources, 1)
	require.True(t, report.ClaimSources[0].Supported)
	require.Equal(t, []string{"f1"}, report.ClaimSources[0].FactIDs)
	require.Equal(t, []string{"2024 performance review, Acme"}, report.ClaimSources[0].Sources)
}

type samplePacket struct {
	ID       string  `json:"id"`
	Opening  Opening `json:"opening"`
	PostedAt string  `json:"postedAt"`
	Facts    []Fact  `json:"facts"`
	Resume   struct {
		Title   string `json:"title"`
		Content string `json:"content"`
	} `json:"resume"`
	CoverLetter struct {
		Title   string `json:"title"`
		Content string `json:"content"`
	} `json:"coverLetter"`
}

func loadSamplePackets(t *testing.T) []samplePacket {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("testdata", "samples", "*.json"))
	require.NoError(t, err)
	require.NotEmpty(t, paths)
	packets := make([]samplePacket, 0, len(paths))
	for _, path := range paths {
		body, err := os.ReadFile(path)
		require.NoError(t, err)
		var packet samplePacket
		require.NoError(t, json.Unmarshal(body, &packet), path)
		packets = append(packets, packet)
	}
	return packets
}

// stubFittedDetector writes a detector binary that returns a fixed, calibrated
// reading so packet tests are deterministic and never depend on a model.
func stubFittedDetector(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "prosedetect")
	script := "#!/bin/sh\ncat >/dev/null\ncat <<'JSON'\n" +
		`{"ai_likelihood":0.12,"band":"human","confident":true,"reliability":"fitted","calibration_id":"test-fitted"}` +
		"\nJSON\n"
	require.NoError(t, os.WriteFile(path, []byte(script), 0o755))
	return path
}

func TestPacketAcceptancePassesRealisticPairedSamples(t *testing.T) {
	t.Setenv("PROSEDETECT_BIN", stubFittedDetector(t))
	packets := loadSamplePackets(t)
	require.Len(t, packets, 4)
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	for _, packet := range packets[:3] {
		t.Run(packet.ID, func(t *testing.T) {
			ctx := t.Context()
			s := newService(t)
			opening, err := s.CreateOpening(ctx, packet.Opening)
			require.NoError(t, err)
			factIDs := make([]string, 0, len(packet.Facts))
			for _, fact := range packet.Facts {
				created, err := s.CreateFact(ctx, fact)
				require.NoError(t, err)
				factIDs = append(factIDs, created.ID)
			}
			resume, err := s.CreateResume(ctx, Resume{OpeningID: opening.ID, Title: packet.Resume.Title, Content: packet.Resume.Content, FactIDs: factIDs})
			require.NoError(t, err)
			letter, err := s.CreateLetter(ctx, CoverLetter{OpeningID: opening.ID, Title: packet.CoverLetter.Title, Content: packet.CoverLetter.Content, FactIDs: factIDs})
			require.NoError(t, err)

			report, err := s.PacketAcceptance(ctx, PacketRequest{
				OpeningID: opening.ID, ResumeID: resume.ID, CoverLetterID: letter.ID,
				PostedAt: packet.PostedAt, Now: now.Format(time.RFC3339),
			})
			require.NoError(t, err)
			require.Equal(t, opening.Company, report.Company)
			require.Equal(t, "pass", report.Verdict, "resume checks: %#v\ncover letter checks: %#v", report.Resume.Checks, report.CoverLetter.Checks)
			require.Equal(t, "pass", report.Resume.Verdict)
			require.Equal(t, "pass", report.CoverLetter.Verdict)
			for _, material := range []AcceptanceReport{report.Resume, report.CoverLetter} {
				for _, check := range material.Checks {
					require.NotEqual(t, StatusFail, check.Status, "%s failed: %s", check.ID, check.Detail)
				}
				require.NotEmpty(t, material.ClaimSources)
				for _, source := range material.ClaimSources {
					require.True(t, source.Supported, "unsupported claim %q", source.Claim)
					require.NotEmpty(t, source.FactIDs)
					require.NotEmpty(t, source.Sources, "claim %q lost its fact source", source.Claim)
				}
				usedFacts := checkByID(t, material, "used-facts")
				require.Equal(t, StatusPass, usedFacts.Status)
				require.Contains(t, strings.Join(usedFacts.Evidence, " "), "source:")
			}
		})
	}
}

func TestPacketAcceptanceFailsThePairedSampleWithUnsupportedAndStaleClaims(t *testing.T) {
	t.Setenv("PROSEDETECT_BIN", stubFittedDetector(t))
	packets := loadSamplePackets(t)
	var flawed samplePacket
	for _, packet := range packets {
		if packet.ID == "unsupported-and-stale" {
			flawed = packet
		}
	}
	require.NotEmpty(t, flawed.ID)
	ctx := t.Context()
	s := newService(t)
	opening, err := s.CreateOpening(ctx, flawed.Opening)
	require.NoError(t, err)
	factIDs := make([]string, 0, len(flawed.Facts))
	for _, fact := range flawed.Facts {
		created, err := s.CreateFact(ctx, fact)
		require.NoError(t, err)
		factIDs = append(factIDs, created.ID)
	}
	resume, err := s.CreateResume(ctx, Resume{OpeningID: opening.ID, Title: flawed.Resume.Title, Content: flawed.Resume.Content, FactIDs: factIDs})
	require.NoError(t, err)
	letter, err := s.CreateLetter(ctx, CoverLetter{OpeningID: opening.ID, Title: flawed.CoverLetter.Title, Content: flawed.CoverLetter.Content, FactIDs: factIDs})
	require.NoError(t, err)
	report, err := s.PacketAcceptance(ctx, PacketRequest{
		OpeningID: opening.ID, ResumeID: resume.ID, CoverLetterID: letter.ID,
		PostedAt: flawed.PostedAt, Now: "2026-12-29T12:00:00Z",
	})
	require.NoError(t, err)
	require.Equal(t, "fail", report.Verdict)
	require.Equal(t, StatusFail, checkByID(t, report.Resume, "used-facts").Status)
	require.Contains(t, strings.Join(checkByID(t, report.Resume, "used-facts").Evidence, " "), "40%")
	require.Equal(t, StatusFail, checkByID(t, report.Resume, "stale-posting").Status)
	require.Equal(t, StatusFail, checkByID(t, report.CoverLetter, "used-facts").Status)
	require.Equal(t, StatusWarn, checkByID(t, report.CoverLetter, "one-company").Status)
}

func TestUsedFactsCheckCreditsEachClauseOfACompoundSentence(t *testing.T) {
	content := "Dear Acme team,\n\nI cut checkout latency from 900 ms to 180 ms, and I mentored two interns through 12 production releases. " + strings.Repeat("I would welcome a conversation about the role and your team. ", 5)
	report := Evaluate(context.Background(), AcceptanceInput{
		Kind: KindCoverLetter, Content: content, Company: "Acme",
		Facts: []Fact{
			{ID: "f1", Content: "Cut checkout latency from 900 ms to 180 ms by batching writes.", Source: "latency review"},
			{ID: "f2", Content: "Mentored two interns through 12 production releases.", Source: "team notes"},
		},
		Now: time.Now().UTC(), Detector: humanDetector,
	})
	facts := checkByID(t, report, "used-facts")
	require.Equal(t, StatusPass, facts.Status, strings.Join(facts.Evidence, " | "))
	require.Len(t, report.ClaimSources, 1)
	compound := report.ClaimSources[0]
	require.Contains(t, compound.Claim, "I cut checkout latency")
	require.True(t, compound.Supported)
	require.Equal(t, []string{"f1", "f2"}, compound.FactIDs)
	require.Equal(t, []string{"latency review", "team notes"}, compound.Sources)
}

func TestPacketAcceptanceRejectsAMismatchedPair(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	first, err := s.CreateOpening(ctx, Opening{Company: "Acme", Title: "Engineer"})
	require.NoError(t, err)
	second, err := s.CreateOpening(ctx, Opening{Company: "Globex", Title: "Engineer"})
	require.NoError(t, err)
	resume, err := s.CreateResume(ctx, Resume{OpeningID: first.ID, Title: "Acme resume", Content: cleanResume})
	require.NoError(t, err)
	letter, err := s.CreateLetter(ctx, CoverLetter{OpeningID: second.ID, Title: "Globex letter", Content: "Dear Globex team, " + strings.Repeat("I bring relevant experience. ", 10)})
	require.NoError(t, err)
	_, err = s.PacketAcceptance(ctx, PacketRequest{ResumeID: resume.ID, CoverLetterID: letter.ID})
	require.ErrorIs(t, err, ErrInvalid)
	require.Contains(t, err.Error(), "different openings")

	_, err = s.PacketAcceptance(ctx, PacketRequest{ResumeID: resume.ID})
	require.ErrorIs(t, err, ErrInvalid)
}

func TestSavedPostingDateSurvivesCaptureAndReview(t *testing.T) {
	ctx := t.Context()
	s := newService(t)
	opening := Opening{Company: "Example", Title: "Engineer", PostedOn: "2026-02-30"}
	_, err := s.CreateOpening(ctx, opening)
	require.ErrorIs(t, err, ErrInvalid)
	opening.PostedOn = "2026-12-01"
	o, err := s.CreateOpening(ctx, opening)
	require.NoError(t, err)
	_, err = s.UpdateOpening(ctx, o.ID, map[string]any{"posted_on": "yesterday"})
	require.ErrorIs(t, err, ErrInvalid)
	updated, err := s.UpdateOpening(ctx, o.ID, map[string]any{"category": "Engineering"})
	require.NoError(t, err)
	require.Equal(t, opening.PostedOn, updated.PostedOn)
	input := AcceptanceRequest{Kind: KindResume, OpeningID: o.ID, Content: cleanResume, Now: "2026-12-29T12:00:00Z"}
	for _, row := range []struct{ date, want string }{{"", StatusFail}, {"2026-12-22", StatusPass}, {"2026-12-21", StatusFail}, {"2026-12-30", StatusWarn}} {
		if row.date != "" {
			_, err = s.UpdateOpening(ctx, o.ID, map[string]any{"posted_on": row.date})
			require.NoError(t, err)
		}
		report, err := s.Acceptance(ctx, input)
		require.NoError(t, err)
		require.Equal(t, row.want, checkByID(t, report, "stale-posting").Status)
	}
}
