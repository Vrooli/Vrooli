package prose

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestAudienceRevisionLive repairs authentic previously rejected synthetic
// drafts through the real Studio desk save and revision feedback flow. It is
// opt-in because it calls the local AI Gateway. Set PROSE_REVISION_LIVE=1,
// AI_GATEWAY_URL to a loopback gateway, and PROSE_REVISION_INPUT to an
// audience acceptance receipt from TestAudienceLive. Optional
// PROSE_REVISION_NOTES names a private JSON object mapping case IDs to human
// editorial notes. When set, only those requested rejected cases run, every
// requested case must run, and each note is passed verbatim as user feedback
// alongside the original brief and source. Optional PROSE_REVISION_OUT names a
// private output directory; otherwise a private
// temporary directory receives the JSON receipt with every before/after draft,
// failure reason and preserved original. Technical articles are skipped because
// their length repair is a separate workflow.
func TestAudienceRevisionLive(t *testing.T) {
	if os.Getenv("PROSE_REVISION_LIVE") != "1" {
		t.Skip("optional local revision repair; set PROSE_REVISION_LIVE=1, a loopback AI_GATEWAY_URL and PROSE_REVISION_INPUT")
	}
	gatewayURL := requireLoopbackAudienceGateway(t, strings.TrimSpace(os.Getenv("AI_GATEWAY_URL")))
	inputPath := strings.TrimSpace(os.Getenv("PROSE_REVISION_INPUT"))
	require.NotEmpty(t, inputPath, "PROSE_REVISION_INPUT must name an audience acceptance receipt")
	rawBefore, err := os.ReadFile(inputPath)
	require.NoError(t, err, "read revision input receipt")
	var receipt audienceAcceptanceOutput
	require.NoError(t, json.Unmarshal(rawBefore, &receipt), "decode revision input receipt")
	require.NotEmpty(t, receipt.Cases, "revision input receipt has no cases")
	var editorialNotes revisionEditorialNotes
	if notesPath := strings.TrimSpace(os.Getenv("PROSE_REVISION_NOTES")); notesPath != "" {
		var loadErr error
		editorialNotes, loadErr = loadRevisionEditorialNotes(notesPath)
		require.NoError(t, loadErr, "load PROSE_REVISION_NOTES")
		receipt.Cases, loadErr = selectRevisionCases(receipt.Cases, editorialNotes)
		require.NoError(t, loadErr, "select PROSE_REVISION_NOTES cases")
	}

	allCases := audienceAcceptanceCases()
	require.NoError(t, validateAudienceCases(allCases, audienceRepoRoot(t)))
	byID := audienceCasesByID(allCases)
	out := revisionRepairOutput{
		Version:     1,
		GeneratedAt: time.Now().UTC().Format(time.RFC3339Nano),
		Gateway:     gatewayURL,
		Input:       inputPath,
	}
	for _, co := range receipt.Cases {
		c, ok := byID[co.ID]
		if !ok {
			out.Cases = append(out.Cases, revisionCaseOutput{ID: co.ID, Error: fmt.Sprintf("receipt case %q is not in the acceptance fixtures", co.ID)})
			continue
		}
		if c.Situation == "technical-article" {
			if !co.Accepted {
				out.Summary.SkippedTechnical++
				out.SkippedTechnical = append(out.SkippedTechnical, co.ID)
			}
			continue
		}
		for _, draft := range co.Drafts {
			if draft.Accepted {
				continue
			}
			out.Cases = append(out.Cases, runAudienceRevisionRepair(t, t.Context(), gatewayURL, c, co, draft.Version, draft.Text, draft.RejectionReasons, editorialNotes[co.ID]))
		}
	}
	require.NotEmpty(t, out.Cases, "receipt has no rejected non-technical drafts to revise")
	summarizeRevisionRepairOutput(&out)
	outPath, saveErr := saveRevisionOutput(os.Getenv("PROSE_REVISION_OUT"), out)
	if saveErr != nil {
		t.Errorf("save private revision outputs: %v", saveErr)
	} else {
		t.Logf("private revision outputs written to %s", outPath)
	}
	rawAfter, readErr := os.ReadFile(inputPath)
	require.NoError(t, readErr, "reread revision input receipt")
	require.Equal(t, rawBefore, rawAfter, "the original revision input receipt must stay unchanged")
	if editorialNotes != nil {
		require.NoError(t, verifyRevisionCaseSelection(editorialNotes, out.Cases), "every PROSE_REVISION_NOTES case must run; inspect %s", outPath)
	}
	require.Equal(t, len(out.Cases), out.Summary.Repaired, "inspect %s", outPath)
	for _, co := range out.Cases {
		co := co
		t.Run(fmt.Sprintf("%s-draft-%d", co.ID, co.DraftVersion), func(t *testing.T) {
			require.Empty(t, co.Error, "inspect %s", outPath)
			require.True(t, co.BaselineVerified, "baseline was not verified; inspect %s", outPath)
			require.NotEmpty(t, co.Original.Reasons, "original draft should be rejected; inspect %s", outPath)
			require.NotEmpty(t, co.Attempts, "expected at least one bounded revision; inspect %s", outPath)
			require.LessOrEqual(t, len(co.Attempts), 2, "inspect %s", outPath)
			require.True(t, co.Accepted, "revised draft still rejected: %s; inspect %s", strings.Join(co.FinalReasons, "; "), outPath)
			require.Empty(t, co.FinalReasons, "inspect %s", outPath)
		})
	}
}

type revisionDraftSnapshot struct {
	Text    string   `json:"text"`
	Reasons []string `json:"reasons"`
}

type revisionAttemptOutput struct {
	Revision       int      `json:"revision"`
	Feedback       string   `json:"feedback"`
	RequestID      string   `json:"requestId,omitempty"`
	RunID          string   `json:"runId,omitempty"`
	RunStatus      string   `json:"runStatus,omitempty"`
	RunError       string   `json:"runError,omitempty"`
	Status         string   `json:"status"`
	DecisionStatus string   `json:"decisionStatus,omitempty"`
	Error          string   `json:"error,omitempty"`
	BeforeText     string   `json:"beforeText"`
	BeforeReasons  []string `json:"beforeReasons"`
	AfterText      string   `json:"afterText,omitempty"`
	AfterReasons   []string `json:"afterReasons,omitempty"`
	SavedText      string   `json:"savedText,omitempty"`
	Applied        bool     `json:"applied"`
	Accepted       bool     `json:"accepted"`
}

type revisionCaseOutput struct {
	ID               string                  `json:"id"`
	DraftVersion     int                     `json:"draftVersion"`
	Situation        string                  `json:"situation"`
	Brief            string                  `json:"brief"`
	Context          string                  `json:"context"`
	EvidencePaths    []string                `json:"evidencePaths"`
	Evidence         []audienceEvidence      `json:"evidence"`
	Original         revisionDraftSnapshot   `json:"original"`
	BaselineVerified bool                    `json:"baselineVerified"`
	Attempts         []revisionAttemptOutput `json:"attempts,omitempty"`
	FinalText        string                  `json:"finalText,omitempty"`
	FinalReasons     []string                `json:"finalReasons,omitempty"`
	Accepted         bool                    `json:"accepted"`
	Error            string                  `json:"error,omitempty"`
}

type revisionRepairOutput struct {
	Version          int                  `json:"version"`
	GeneratedAt      string               `json:"generatedAt"`
	Gateway          string               `json:"gateway"`
	Input            string               `json:"input"`
	SkippedTechnical []string             `json:"skippedTechnical,omitempty"`
	Cases            []revisionCaseOutput `json:"cases"`
	Summary          struct {
		Cases            int `json:"cases"`
		Repaired         int `json:"repaired"`
		Failed           int `json:"failed"`
		SkippedTechnical int `json:"skippedTechnical"`
	} `json:"summary"`
}

func summarizeRevisionRepairOutput(out *revisionRepairOutput) {
	out.Summary.Cases = len(out.Cases)
	for _, co := range out.Cases {
		if co.Accepted && co.Error == "" {
			out.Summary.Repaired++
		} else {
			out.Summary.Failed++
		}
	}
}

func prepareRevisionBaseline(t *testing.T, ctx context.Context, gatewayURL string, out *revisionCaseOutput, c audienceCase, co audienceCaseOutput, original string, expectedReasons []string) (*Service, *Studio, Run, DeskPiece, bool) {
	if !slices.Equal(out.Original.Reasons, expectedReasons) {
		setRevisionCaseError(out, "baseline reasons changed: recorded %v, current %v", expectedReasons, out.Original.Reasons)
		return nil, nil, Run{}, DeskPiece{}, false
	}
	if co.Situation != c.Situation || co.Brief != c.Message || !slices.Equal(co.Evidence, c.Evidence) || !slices.Equal(co.EvidencePaths, out.EvidencePaths) {
		setRevisionCaseError(out, "receipt brief, situation or evidence does not match fixture %s", c.ID)
		return nil, nil, Run{}, DeskPiece{}, false
	}
	service, err := newRevisionTestService(t, gatewayURL)
	if err != nil {
		setRevisionCaseError(out, "create isolated revision service: %v", err)
		return nil, nil, Run{}, DeskPiece{}, false
	}
	studio := NewStudio(service)
	baseRun, err := studio.Submit(ctx, Brief{
		Message:   c.Message,
		Context:   out.Context,
		Situation: c.Situation,
		Draft:     original,
		Count:     1,
		LocalOnly: true,
	}, true)
	if err != nil {
		setRevisionCaseError(out, "save baseline draft run: %v", err)
		return service, studio, Run{}, DeskPiece{}, false
	}
	if baseRun.Status != "done" || len(baseRun.Drafts) != 1 || baseRun.Drafts[0] != original || baseRun.Request.Message != c.Message || baseRun.Request.Context != out.Context || baseRun.Situation == nil || baseRun.Situation.ID != c.Situation {
		setRevisionCaseError(out, "baseline run did not preserve the original draft, brief and context")
		return service, studio, baseRun, DeskPiece{}, false
	}
	value, err := studio.DeskWrite(ctx, DeskMutation{Input: &DeskNewProject{
		Title:  "Revision " + c.ID,
		Pieces: []DeskNewPiece{{Title: c.ID, RunID: baseRun.ID, Version: 1}},
	}})
	if err != nil {
		setRevisionCaseError(out, "save baseline draft to desk: %v", err)
		return service, studio, baseRun, DeskPiece{}, false
	}
	project, ok := value.(DeskProject)
	if !ok || len(project.Pieces) != 1 {
		setRevisionCaseError(out, "unexpected baseline desk project result %T", value)
		return service, studio, baseRun, DeskPiece{}, false
	}
	// Desk writes return outlines, which deliberately omit manuscript text,
	// brief and situation. Read the saved piece before checking those fields.
	saved, err := readRevisionPiece(ctx, studio, project.Pieces[0].ID)
	if err != nil {
		setRevisionCaseError(out, "read saved baseline piece: %v", err)
		return service, studio, baseRun, DeskPiece{}, false
	}
	if saved.Text != original || saved.RunID != baseRun.ID || saved.Brief != c.Message || saved.Situation != c.Situation {
		setRevisionCaseError(out, "saved baseline piece changed the original draft, brief or situation")
		return service, studio, baseRun, saved, false
	}
	if saved.Text != original {
		setRevisionCaseError(out, "saved baseline text changed after roundtrip")
		return service, studio, baseRun, saved, false
	}
	var originalVersions int
	if err = service.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM desk_versions WHERE owner=? AND piece_id=? AND text=?`, deskOwner, saved.ID, original).Scan(&originalVersions); err != nil {
		setRevisionCaseError(out, "count saved baseline versions: %v", err)
		return service, studio, baseRun, saved, false
	}
	if originalVersions < 1 {
		setRevisionCaseError(out, "saved baseline version is missing")
		return service, studio, baseRun, saved, false
	}
	out.BaselineVerified = true
	return service, studio, baseRun, saved, true
}

func runAudienceRevisionRepair(t *testing.T, ctx context.Context, gatewayURL string, c audienceCase, co audienceCaseOutput, version int, original string, expectedReasons []string, editorialNote string) revisionCaseOutput {
	out := revisionCaseOutput{
		ID:            c.ID,
		DraftVersion:  version,
		Situation:     c.Situation,
		Brief:         c.Message,
		Context:       audienceCaseContext(c),
		EvidencePaths: audienceEvidencePaths(c),
		Evidence:      c.Evidence,
		Original: revisionDraftSnapshot{
			Text:    original,
			Reasons: validateAudienceDraft(c, original),
		},
	}
	service, studio, baseRun, saved, ok := prepareRevisionBaseline(t, ctx, gatewayURL, &out, c, co, original, expectedReasons)
	if !ok {
		return out
	}
	current := saved
	for attemptNumber := 1; attemptNumber <= 2; attemptNumber++ {
		if len(validateAudienceDraft(c, current.Text)) == 0 {
			break
		}
		attempt, next, err := runAudienceRevisionAttempt(ctx, studio, c, current, out.Context, attemptNumber, editorialNote)
		out.Attempts = append(out.Attempts, attempt)
		if next.ID != "" {
			current = next
		}
		if err != nil {
			setRevisionCaseError(&out, "%v", err)
			break
		}
		if attempt.Accepted {
			break
		}
	}
	finalPiece, err := readRevisionPiece(ctx, studio, current.ID)
	if err != nil {
		setRevisionCaseError(&out, "read final saved piece: %v", err)
	} else {
		out.FinalText = finalPiece.Text
		out.FinalReasons = validateAudienceDraft(c, finalPiece.Text)
		out.Accepted = len(out.FinalReasons) == 0 && out.Error == ""
	}
	again, err := studio.Run(ctx, baseRun.ID)
	if err != nil {
		setRevisionCaseError(&out, "reread baseline run: %v", err)
	} else if len(again.Drafts) != 1 || again.Drafts[0] != original || again.Request.Message != c.Message || again.Request.Context != out.Context {
		setRevisionCaseError(&out, "baseline run changed after revisions")
	} else if !slices.Equal(validateAudienceDraft(c, again.Drafts[0]), out.Original.Reasons) {
		setRevisionCaseError(&out, "baseline failure reasons changed after revisions")
	}
	var preservedVersions int
	if err = service.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM desk_versions WHERE owner=? AND piece_id=? AND text=? AND label='First draft'`, deskOwner, saved.ID, original).Scan(&preservedVersions); err != nil {
		setRevisionCaseError(&out, "recheck preserved baseline version: %v", err)
	} else if preservedVersions != 1 {
		setRevisionCaseError(&out, "baseline version was not preserved exactly once")
	}
	if out.Error != "" {
		out.Accepted = false
	}
	return out
}

func runAudienceRevisionAttempt(ctx context.Context, studio *Studio, c audienceCase, piece DeskPiece, baseContext string, revision int, editorialNote string) (revisionAttemptOutput, DeskPiece, error) {
	beforeReasons := validateAudienceDraft(c, piece.Text)
	attempt := revisionAttemptOutput{
		Revision:      revision,
		BeforeText:    piece.Text,
		BeforeReasons: beforeReasons,
	}
	feedback := revisionEditorialFeedback(c, beforeReasons, editorialNote)
	attempt.Feedback = feedback
	runCtx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	req, err := studio.RequestFeedback(runCtx, piece.ID, piece.Generation, fmt.Sprintf("revision-%d", revision), Feedback{Message: feedback, Count: 1})
	if err != nil {
		attempt.Status, attempt.Error = "request_failed", err.Error()
		return attempt, piece, fmt.Errorf("revision %d request failed: %w", revision, err)
	}
	attempt.RequestID, attempt.RunID, attempt.Status = req.ID, req.RunID, req.Status
	revRun, err := studio.Run(runCtx, req.RunID)
	if err != nil {
		attempt.Status, attempt.Error = "run_read_failed", err.Error()
		return attempt, piece, fmt.Errorf("revision %d run read failed: %w", revision, err)
	}
	attempt.RunStatus = revRun.Status
	if revRun.Request.RevisionOf != piece.RunID || revRun.Request.Version != piece.Version || revRun.Request.Draft != piece.Text || revRun.Request.Context != baseContext || revRun.Request.Situation != c.Situation || revRun.OriginalBrief != c.Message {
		attempt.Status, attempt.Error = "revision_input_mismatch", "the revision did not inherit the baseline brief, context, situation and draft"
		return attempt, piece, fmt.Errorf("revision %d input mismatch", revision)
	}
	if err = studio.next(runCtx); err != nil {
		attempt.Status, attempt.Error = "runner_failed", err.Error()
		return attempt, piece, fmt.Errorf("revision %d runner failed: %w", revision, err)
	}
	var queued int
	if err = studio.service.db.QueryRowContext(runCtx, `SELECT COUNT(*) FROM studio_runs WHERE status='queued'`).Scan(&queued); err != nil {
		attempt.Status, attempt.Error = "queue_check_failed", err.Error()
		return attempt, piece, fmt.Errorf("revision %d queue check failed: %w", revision, err)
	}
	if queued != 0 {
		attempt.Status, attempt.Error = "runner_queue_pending", fmt.Sprintf("%d queued writing runs remain after the worker consumed the revision", queued)
		return attempt, piece, fmt.Errorf("revision %d queue was not consumed before reading", revision)
	}
	if revRun, runErr := studio.Run(runCtx, req.RunID); runErr != nil {
		attempt.Status, attempt.Error = "run_read_failed", runErr.Error()
		return attempt, piece, fmt.Errorf("revision %d run read after runner failed: %w", revision, runErr)
	} else if revRun.Status == "queued" || revRun.Status == "running" {
		attempt.Status, attempt.Error = "runner_queue_pending", "the revision run still has status "+revRun.Status
		return attempt, piece, fmt.Errorf("revision %d queue was not consumed before reading", revision)
	}
	req, err = studio.EditorialRequest(runCtx, req.ID)
	if err != nil {
		attempt.Status, attempt.Error = "feedback_read_failed", err.Error()
		return attempt, piece, fmt.Errorf("revision %d feedback read failed: %w", revision, err)
	}
	attempt.Status, attempt.Error = req.Status, req.Error
	if revRun, runErr := studio.Run(runCtx, req.RunID); runErr == nil {
		attempt.RunStatus, attempt.RunError = revRun.Status, revRun.Error
	}
	if req.Status != "available" || len(req.Candidates) == 0 {
		return attempt, piece, fmt.Errorf("revision %d returned no proposal: status=%s error=%s", revision, req.Status, req.Error)
	}
	candidate := req.Candidates[0]
	attempt.AfterText = candidate
	attempt.AfterReasons = validateAudienceDraft(c, candidate)
	attempt.Accepted = len(attempt.AfterReasons) == 0
	if candidate == piece.Text {
		attempt.Status, attempt.SavedText = "unchanged", piece.Text
		return attempt, piece, nil
	}
	comparison, err := studio.CompareProposal(runCtx, piece.ID, piece.Generation, ComparisonInput{RequestID: req.ID})
	if err != nil {
		attempt.Error = err.Error()
		return attempt, piece, fmt.Errorf("revision %d compare failed: %w", revision, err)
	}
	decided, err := studio.DecideProposal(runCtx, req.ID, piece.Generation, fmt.Sprintf("apply-%d", revision), EditorialDecision{
		Action:          "apply",
		Token:           comparison.Token,
		ComparisonInput: ComparisonInput{RequestID: req.ID},
	})
	if err != nil {
		attempt.Error = err.Error()
		return attempt, piece, fmt.Errorf("revision %d apply failed: %w", revision, err)
	}
	attempt.DecisionStatus, attempt.Status = decided.Status, decided.Status
	saved, err := readRevisionPiece(runCtx, studio, piece.ID)
	if err != nil {
		attempt.Error = err.Error()
		return attempt, piece, fmt.Errorf("revision %d saved draft read failed: %w", revision, err)
	}
	if saved.Text != candidate {
		attempt.Error = "the saved text does not match the revised draft"
		return attempt, piece, fmt.Errorf("revision %d saved text mismatch", revision)
	}
	attempt.Applied, attempt.SavedText = true, saved.Text
	return attempt, saved, nil
}

func revisionEditorialFeedback(c audienceCase, reasons []string, editorialNote string) string {
	var b strings.Builder
	if editorialNote == "" {
		b.WriteString("Revise the draft to fix every failed requirement below. Use only the original brief and the supplied source. Keep what already works, stay in the same medium and format, and do not invent facts, users, metrics, offers, links or claims.\n\nOriginal brief:\n")
	} else {
		b.WriteString("Revise the draft to fix every failed requirement below. Use the original brief, the supplied source and the user feedback below. Keep what already works, stay in the same medium and format, and do not invent facts, users, metrics, offers, links or claims.\n\nOriginal brief:\n")
	}
	b.WriteString(c.Message)
	if editorialNote != "" {
		b.WriteString("\n\nUser feedback (verbatim):\n")
		b.WriteString(editorialNote)
	}
	b.WriteString("\n\nSupplied source:\n")
	b.WriteString(audienceCaseContext(c))
	b.WriteString("\n\nFailed requirements:\n")
	for _, reason := range reasons {
		b.WriteString("- ")
		b.WriteString(actionableRevisionFeedback(reason))
		b.WriteByte('\n')
	}
	b.WriteString("\nReturn one complete revised draft.")
	return b.String()
}

func actionableRevisionFeedback(reason string) string {
	switch {
	case strings.HasPrefix(reason, "missing requirement: "):
		return "Add explicit content that satisfies the missing requirement: " + strings.TrimPrefix(reason, "missing requirement: ") + "."
	case strings.HasPrefix(reason, "too long: "):
		return "Shorten the draft to meet this limit: " + strings.TrimPrefix(reason, "too long: ") + "."
	case strings.HasPrefix(reason, "too short: "):
		return "Expand with relevant brief or source detail to meet this minimum: " + strings.TrimPrefix(reason, "too short: ") + "."
	case strings.HasPrefix(reason, "forbidden "):
		return "Remove this forbidden element and keep the draft free of it: " + strings.TrimPrefix(reason, "forbidden ") + "."
	case reason == "empty draft":
		return "Write the complete draft."
	default:
		return "Fix this failed check: " + reason + "."
	}
}

func setRevisionCaseError(out *revisionCaseOutput, format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	if out.Error == "" {
		out.Error = message
		return
	}
	out.Error += "; " + message
}

// TestAudienceRevisionBaselineSetupSmoke verifies the real manual save path
// for every previously rejected non-technical audience baseline without
// starting a worker or calling the AI Gateway. Set
// PROSE_REVISION_SETUP_SMOKE=1 and PROSE_REVISION_INPUT to a saved audience
// acceptance receipt from TestAudienceLive.
func TestAudienceRevisionBaselineSetupSmoke(t *testing.T) {
	if os.Getenv("PROSE_REVISION_SETUP_SMOKE") != "1" {
		t.Skip("optional no-GPU revision baseline setup smoke; set PROSE_REVISION_SETUP_SMOKE=1 and PROSE_REVISION_INPUT")
	}
	inputPath := strings.TrimSpace(os.Getenv("PROSE_REVISION_INPUT"))
	require.NotEmpty(t, inputPath, "PROSE_REVISION_INPUT must name an audience acceptance receipt")
	rawBefore, err := os.ReadFile(inputPath)
	require.NoError(t, err, "read revision input receipt")
	var receipt audienceAcceptanceOutput
	require.NoError(t, json.Unmarshal(rawBefore, &receipt), "decode revision input receipt")
	allCases := audienceAcceptanceCases()
	require.NoError(t, validateAudienceCases(allCases, audienceRepoRoot(t)))
	byID := audienceCasesByID(allCases)
	checked := 0
	for _, co := range receipt.Cases {
		c, ok := byID[co.ID]
		require.True(t, ok, "receipt case %q is not in the acceptance fixtures", co.ID)
		if c.Situation == "technical-article" {
			continue
		}
		for _, draft := range co.Drafts {
			if draft.Accepted {
				continue
			}
			out := revisionCaseOutput{
				ID:            c.ID,
				DraftVersion:  draft.Version,
				Situation:     c.Situation,
				Brief:         c.Message,
				Context:       audienceCaseContext(c),
				EvidencePaths: audienceEvidencePaths(c),
				Evidence:      c.Evidence,
				Original: revisionDraftSnapshot{
					Text:    draft.Text,
					Reasons: validateAudienceDraft(c, draft.Text),
				},
			}
			service, _, _, saved, ok := prepareRevisionBaseline(t, t.Context(), "", &out, c, co, draft.Text, draft.RejectionReasons)
			require.True(t, ok, "%s draft %d baseline setup failed: %s", co.ID, draft.Version, out.Error)
			require.Empty(t, out.Error)
			require.True(t, out.BaselineVerified)
			require.Equal(t, draft.Text, saved.Text)
			require.Equal(t, draft.Text, out.Original.Text)
			require.Equal(t, draft.RejectionReasons, out.Original.Reasons)
			var queued int
			require.NoError(t, service.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM studio_runs WHERE status='queued'`).Scan(&queued))
			require.Zero(t, queued, "manual baseline setup must not leave queued service worker jobs")
			checked++
		}
	}
	require.Equal(t, 5, checked, "expected all five rejected non-technical audience baselines")
	rawAfter, err := os.ReadFile(inputPath)
	require.NoError(t, err)
	require.Equal(t, rawBefore, rawAfter, "the original revision input receipt must stay unchanged")
	t.Logf("verified %d manual baseline saves without starting a worker or calling the gateway", checked)
}

func newRevisionTestService(t *testing.T, gatewayURL string) (*Service, error) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:prose-revision-"+deskID()+"?mode=memory&cache=shared")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err = EnsureSchema(db); err != nil {
		return nil, err
	}
	return NewWithGateway(db, HTTPGateway{BaseURL: gatewayURL}), nil
}

func readRevisionPiece(ctx context.Context, studio *Studio, id string) (DeskPiece, error) {
	value, err := studio.DeskRead(ctx, "studio_piece", id, nil)
	if err != nil {
		return DeskPiece{}, err
	}
	piece, ok := value.(DeskPiece)
	if !ok {
		return DeskPiece{}, fmt.Errorf("unexpected studio_piece result %T", value)
	}
	return piece, nil
}

func saveRevisionOutput(outDir string, out revisionRepairOutput) (string, error) {
	if strings.TrimSpace(outDir) == "" {
		dir, err := os.MkdirTemp("", "prose-studio-revision-")
		if err != nil {
			return "", err
		}
		outDir = dir
	}
	if err := os.MkdirAll(outDir, 0o700); err != nil {
		return "", err
	}
	_ = os.Chmod(outDir, 0o700)
	name := "audience-revision-" + out.GeneratedAt
	name = strings.NewReplacer(":", "-", ".", "-").Replace(name)
	path := filepath.Join(outDir, name+".json")
	raw, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return "", err
	}
	raw = append(raw, '\n')
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return "", err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return "", err
	}
	return path, nil
}
