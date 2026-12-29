package prose

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type rewriteGateway struct {
	calls              []GatewayRequest
	responses          []string
	editorialCalls     []GatewayRequest
	editorialResponses []string
}

func rewriteEditorialIDs(query string) []string {
	var ids []string
	for _, line := range strings.Split(query, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[s") && strings.HasSuffix(line, "]") {
			ids = append(ids, line[1:len(line)-1])
		}
	}
	return ids
}

func rewriteEditorialAccept(query string) string {
	var verdicts []rewriteEditorialVerdict
	for _, id := range rewriteEditorialIDs(query) {
		verdicts = append(verdicts, rewriteEditorialVerdict{
			ID: id, Accept: true,
			Benefit: "Names the action so readers can scan the step",
			Reason:  "preserves meaning and action relationship",
		})
	}
	raw, _ := json.Marshal(rewriteEditorialResponse{Edits: verdicts})
	return string(raw)
}

func (g *rewriteGateway) Generate(_ context.Context, req GatewayRequest) ([]GatewayCandidate, error) {
	if req.SchemaJSON == instructionalEditorialSchema {
		g.editorialCalls = append(g.editorialCalls, req)
		text := rewriteEditorialAccept(req.Query)
		if len(g.editorialResponses) > 0 {
			index := len(g.editorialCalls) - 1
			if index >= len(g.editorialResponses) {
				index = len(g.editorialResponses) - 1
			}
			text = g.editorialResponses[index]
		}
		return []GatewayCandidate{{Text: text, Model: "rewrite-model", Provider: "local", CostMicros: 1}}, nil
	}
	g.calls = append(g.calls, req)
	index := len(g.calls) - 1
	if index >= len(g.responses) {
		index = len(g.responses) - 1
	}
	return []GatewayCandidate{{Text: g.responses[index], Model: "rewrite-model", Provider: "local", CostMicros: 1}}, nil
}

const rewriteSource = "Open **Settings > Account** and select `Export data`. The export contains 14 records, including https://example.org/export and config/app.json. Never share this file without consent. Your data stays private unless you choose to send it."

const rewriteAccepted = "Go to **Settings > Account** and choose `Export data`. This export includes 14 records, with https://example.org/export and config/app.json. Never share this file without consent. Your data stays private unless you choose to send it."

func rewriteEditsJSON(edits ...rewriteEdit) string {
	raw, _ := json.Marshal(rewriteEditsResponse{Edits: edits})
	return string(raw)
}

func rewriteEditorialJSON(verdicts ...rewriteEditorialVerdict) string {
	raw, _ := json.Marshal(rewriteEditorialResponse{Edits: verdicts})
	return string(raw)
}

func TestInstructionalRewriteEditorialWorkflowRetriesAndReviews(t *testing.T) {
	ctx := t.Context()
	s, p := editorialFixture(t, rewriteSource)
	gateway := &rewriteGateway{responses: []string{
		rewriteEditsJSON(
			rewriteEdit{ID: "s1", Text: "Go to @@P1@@ and choose @@P2@@."},
			rewriteEdit{ID: "s2", Text: "This export includes 15 @@P1@@ records, with @@P2@@ and @@P3@@."},
		),
		rewriteEditsJSON(
			rewriteEdit{ID: "s1", Text: "Go to @@P1@@ and choose @@P2@@."},
			rewriteEdit{ID: "s2", Text: "This export includes @@P1@@ records, with @@P2@@ and @@P3@@."},
		),
	}}
	s.service.gateway = gateway
	req, err := s.RequestFeedback(ctx, p.ID, p.Generation, "rewrite-key", Feedback{Message: "Rewrite this instructional passage in a natural voice", Route: RewriteRouteInstructional})
	require.NoError(t, err)
	require.Equal(t, RewriteRouteInstructional, req.Route)
	require.NoError(t, s.next(ctx))
	req, err = s.EditorialRequest(ctx, req.ID)
	require.NoError(t, err)
	require.Equal(t, "available", req.Status, req.Error)
	require.Equal(t, []string{rewriteAccepted}, req.Candidates)
	require.Len(t, gateway.calls, 2)
	first := gateway.calls[0]
	require.Equal(t, "Editable sentences:\n[s1] Open @@P1@@ and select @@P2@@.\n[s2] The export contains @@P1@@ records, including @@P2@@ and @@P3@@.", first.Query)
	require.Equal(t, instructionalRewriteSchema, first.SchemaJSON)
	require.Equal(t, "local_only", first.Locality)
	require.Equal(t, prosePrivacySource, first.PrivacySource)
	require.Contains(t, first.Instruction, "placeholders such as @@P1@@")
	require.Contains(t, first.Instruction, "privacy, consent, permission")
	require.NotContains(t, first.Query, "Never share")
	require.Contains(t, gateway.calls[1].Instruction, "deterministic check")
	require.Contains(t, gateway.calls[1].Instruction, "number, qualification, date or code changed")

	// Generation never overwrites the working piece. Acceptance still goes
	// through the normal comparison token and decision path.
	working, err := s.DeskRead(ctx, "studio_piece", p.ID, nil)
	require.NoError(t, err)
	require.Equal(t, rewriteSource, working.(DeskPiece).Text)
	diff, err := s.CompareProposal(ctx, p.ID, p.Generation, ComparisonInput{RequestID: req.ID})
	require.NoError(t, err)
	require.Equal(t, rewriteAccepted, diff.Preview)
	applied, err := s.DecideProposal(ctx, req.ID, p.Generation, "rewrite-accept", EditorialDecision{Action: "apply", Token: diff.Token})
	require.NoError(t, err)
	require.Equal(t, "applied", applied.Status)
}

func TestInstructionalRewriteHonestlyRejectsMaterialChange(t *testing.T) {
	ctx := t.Context()
	s, p := editorialFixture(t, rewriteSource)
	bad := rewriteEditsJSON(
		rewriteEdit{ID: "s2", Text: "This export includes 15 @@P1@@ records, with @@P2@@ and @@P3@@."},
	)
	gateway := &rewriteGateway{responses: []string{bad, bad}}
	s.service.gateway = gateway
	req, err := s.RequestFeedback(ctx, p.ID, p.Generation, "rewrite-reject", Feedback{Message: "Rewrite in a natural voice", Route: RewriteRouteInstructional})
	require.NoError(t, err)
	require.NoError(t, s.next(ctx))
	req, err = s.EditorialRequest(ctx, req.ID)
	require.NoError(t, err)
	require.Equal(t, "failed", req.Status)
	require.Contains(t, req.Error, "could not be accepted without a material change")
	require.Contains(t, req.Error, "original draft is unchanged")
	require.Empty(t, req.Candidates)
	require.Len(t, gateway.calls, 2)
	working, err := s.DeskRead(ctx, "studio_piece", p.ID, nil)
	require.NoError(t, err)
	require.Equal(t, rewriteSource, working.(DeskPiece).Text)
}

func TestInstructionalRewriteFocusedEditPreservesLayoutAndSkipsProtectedSentences(t *testing.T) {
	ctx := t.Context()
	source := "# Steps\n\n- Open **Settings > Account** and select `Export data`.\n- Keep 3 backups in config/app.json.\n\nNever share this file without consent.\n\n```go\nfmt.Println(\"hi\")\n```"
	s, p := editorialFixture(t, source)
	gateway := &rewriteGateway{responses: []string{
		rewriteEditsJSON(rewriteEdit{ID: "s1", Text: "Go to @@P1@@ and choose @@P2@@."}),
	}}
	s.service.gateway = gateway
	req, err := s.RequestFeedback(ctx, p.ID, p.Generation, "focused-layout", Feedback{Message: "Rewrite in a natural voice", Route: RewriteRouteInstructional})
	require.NoError(t, err)
	require.NoError(t, s.next(ctx))
	req, err = s.EditorialRequest(ctx, req.ID)
	require.NoError(t, err)
	require.Equal(t, "available", req.Status, req.Error)
	want := "# Steps\n\n- Go to **Settings > Account** and choose `Export data`.\n- Keep 3 backups in config/app.json.\n\nNever share this file without consent.\n\n```go\nfmt.Println(\"hi\")\n```"
	require.Equal(t, []string{want}, req.Candidates)
	require.Len(t, gateway.calls, 1)
	require.NotContains(t, gateway.calls[0].Query, "Never share")
	require.NotContains(t, gateway.calls[0].Query, "fmt.Println")
	require.NotContains(t, gateway.calls[0].Query, "# Steps")
	require.Contains(t, gateway.calls[0].Query, "[s1] Open @@P1@@ and select @@P2@@.")
	require.Contains(t, gateway.calls[0].Query, "[s2] Keep @@P1@@ backups in @@P2@@.")
}

func TestInstructionalRewriteRejectsCasingAndQualifierLossThenRetries(t *testing.T) {
	ctx := t.Context()
	source := "Click Save to continue. You must keep this option."
	s, p := editorialFixture(t, source)
	gateway := &rewriteGateway{responses: []string{
		rewriteEditsJSON(rewriteEdit{ID: "s1", Text: "Select save to continue."}),
		rewriteEditsJSON(rewriteEdit{ID: "s1", Text: "Select Save to proceed."}),
	}}
	s.service.gateway = gateway
	req, err := s.RequestFeedback(ctx, p.ID, p.Generation, "casing-retry", Feedback{Message: "Rewrite in a natural voice", Route: RewriteRouteInstructional})
	require.NoError(t, err)
	require.NoError(t, s.next(ctx))
	req, err = s.EditorialRequest(ctx, req.ID)
	require.NoError(t, err)
	require.Equal(t, "available", req.Status, req.Error)
	require.Equal(t, []string{"Select Save to proceed. You must keep this option."}, req.Candidates)
	require.Len(t, gateway.calls, 2)
	require.Contains(t, gateway.calls[1].Instruction, "capitalized label or proper name changed")

	// A changed qualifier is rejected rather than accepted as a rewrite.
	candidates := instructionalEditCandidates("You must keep this option.")
	require.Len(t, candidates, 1)
	_, failure := applyInstructionalEdits("You must keep this option.", candidates, []rewriteEdit{{ID: "s1", Text: "You should keep this option."}})
	require.Contains(t, failure, "number, qualification, date or code changed")
}

func TestInstructionalRewriteHonestRejectWhenAllSentencesProtected(t *testing.T) {
	ctx := t.Context()
	source := "Never share this file without consent. Your data stays private."
	s, p := editorialFixture(t, source)
	gateway := &rewriteGateway{responses: []string{rewriteEditsJSON(rewriteEdit{ID: "s1", Text: "Do not share this file."})}}
	s.service.gateway = gateway
	req, err := s.RequestFeedback(ctx, p.ID, p.Generation, "all-protected", Feedback{Message: "Rewrite in a natural voice", Route: RewriteRouteInstructional})
	require.NoError(t, err)
	require.NoError(t, s.next(ctx))
	req, err = s.EditorialRequest(ctx, req.ID)
	require.NoError(t, err)
	require.Equal(t, "failed", req.Status)
	require.Contains(t, req.Error, "no sentence could be safely edited")
	require.Empty(t, gateway.calls)
	require.Empty(t, req.Candidates)
}

func TestInstructionalRewriteAcceptsSingleShortSentence(t *testing.T) {
	ctx := t.Context()
	s, p := editorialFixture(t, "Click Save.")
	gateway := &rewriteGateway{responses: []string{
		rewriteEditsJSON(rewriteEdit{ID: "s1", Text: "Select Save."}),
	}}
	s.service.gateway = gateway
	req, err := s.RequestFeedback(ctx, p.ID, p.Generation, "short", Feedback{Message: "Rewrite in a natural voice", Route: RewriteRouteInstructional})
	require.NoError(t, err)
	require.NoError(t, s.next(ctx))
	req, err = s.EditorialRequest(ctx, req.ID)
	require.NoError(t, err)
	require.Equal(t, "available", req.Status, req.Error)
	require.Equal(t, []string{"Select Save."}, req.Candidates)

	s, p = editorialFixture(t, "Use `Export data`.")
	gateway = &rewriteGateway{responses: []string{
		rewriteEditsJSON(rewriteEdit{ID: "s1", Text: "Choose @@P1@@."}),
	}}
	s.service.gateway = gateway
	req, err = s.RequestFeedback(ctx, p.ID, p.Generation, "short-label", Feedback{Message: "Rewrite in a natural voice", Route: RewriteRouteInstructional})
	require.NoError(t, err)
	require.NoError(t, s.next(ctx))
	req, err = s.EditorialRequest(ctx, req.ID)
	require.NoError(t, err)
	require.Equal(t, "available", req.Status, req.Error)
	require.Equal(t, []string{"Choose `Export data`."}, req.Candidates)
}

func TestInstructionalRewriteRejectsUnsafeFocusedEdits(t *testing.T) {
	source := "Open **Settings > Account** and select `Export data`. Keep 3 backups."
	candidates := instructionalEditCandidates(source)
	require.Len(t, candidates, 2)
	for _, tc := range []struct {
		name  string
		edits []rewriteEdit
		want  string
	}{
		{"unknown id", []rewriteEdit{{ID: "s9", Text: "Go to @@P1@@ and choose @@P2@@."}}, "unknown or protected sentence id"},
		{"duplicate id", []rewriteEdit{{ID: "s1", Text: "Go to @@P1@@ and choose @@P2@@."}, {ID: "s1", Text: "Proceed to @@P1@@ and choose @@P2@@."}}, "more than once"},
		{"placeholder dropped", []rewriteEdit{{ID: "s1", Text: "Go to Settings and choose Export data."}}, "placeholder changed"},
		{"placeholder reordered", []rewriteEdit{{ID: "s1", Text: "Go to @@P2@@ and choose @@P1@@."}}, "order"},
		{"label added", []rewriteEdit{{ID: "s2", Text: "Keep **3** backups."}}, "placeholder"},
		{"unchanged", []rewriteEdit{{ID: "s2", Text: "Keep @@P1@@ backups."}}, "unchanged"},
		{"newline", []rewriteEdit{{ID: "s2", Text: "Keep @@P1@@\nbackups."}}, "one line"},
		{"changed ending", []rewriteEdit{{ID: "s2", Text: "Retain @@P1@@ backups"}}, "ending punctuation"},
		{"new number", []rewriteEdit{{ID: "s2", Text: "Retain 4 @@P1@@ backups."}}, "number, qualification, date or code changed"},
		{"new privacy wording", []rewriteEdit{{ID: "s2", Text: "Keep @@P1@@ private backups."}}, "privacy"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, failure := applyInstructionalEdits(source, candidates, tc.edits)
			require.NotEmpty(t, failure)
			require.Contains(t, failure, tc.want)
		})
	}
}

func TestInstructionalRewriteRouteValidationAndGeneralIsolation(t *testing.T) {
	ctx := t.Context()
	s, p := editorialFixture(t, rewriteSource)
	phrase := "select `Export data`"
	_, err := s.RequestFeedback(ctx, p.ID, p.Generation, "bad-route", Feedback{Message: "Rewrite", Route: "fiction"})
	require.ErrorContains(t, err, "unknown rewrite route")
	_, err = s.RequestFeedback(ctx, p.ID, p.Generation, "passage-route", Feedback{Message: "Rewrite", Route: RewriteRouteInstructional, Passage: &phrase})
	require.ErrorContains(t, err, "whole piece")
	_, err = s.RequestFeedback(ctx, p.ID, p.Generation, "note-route", Feedback{Message: "Rewrite", Route: RewriteRouteInstructional, SaveOnly: true})
	require.ErrorContains(t, err, "generated proposal")

	// Without the opt-in route the ordinary editorial workflow is untouched.
	general := &storyGateway{}
	s.service.gateway = general
	req, err := s.RequestFeedback(ctx, p.ID, p.Generation, "general", Feedback{Message: "More direct"})
	require.NoError(t, err)
	require.Empty(t, req.Route)
	require.NoError(t, s.next(ctx))
	req, err = s.EditorialRequest(ctx, req.ID)
	require.NoError(t, err)
	require.Equal(t, "available", req.Status, req.Error)
	require.NotEmpty(t, general.calls)
	for _, call := range general.calls {
		require.NotEqual(t, instructionalRewriteSchema, call.SchemaJSON)
		require.NotContains(t, call.Instruction, "privacy, consent, permission")
	}
}

func TestValidateInstructionalRewriteProtectedText(t *testing.T) {
	source := "Open **Settings > Account** and select `Export data` in config/app.json.\n\n- Keep 14 records.\n- Say \"exact label\" and use https://example.org/export.\n\n```go\nfmt.Println(\"hi\")\n```\n\nNever share this file without consent."
	valid := "Go to **Settings > Account** and choose `Export data` in config/app.json.\n\n- Retain 14 records.\n- Repeat \"exact label\" and open https://example.org/export.\n\n```go\nfmt.Println(\"hi\")\n```\n\nNever share this file without consent."
	ok, reason := validateInstructionalRewrite(source, valid)
	require.True(t, ok, reason)
	for _, tc := range []struct{ name, output, want string }{
		{"number", strings.Replace(valid, "14", "15", 1), "number"},
		{"privacy", strings.Replace(valid, "Never share this file without consent.", "Do not share this file without consent.", 1), "privacy"},
		{"fence", strings.Replace(valid, `fmt.Println("hi")`, `fmt.Println("bye")`, 1), "fenced code block changed"},
		{"list", strings.Replace(valid, "- Retain", "* Retain", 1), "structure"},
		{"path", strings.Replace(valid, "config/app.json", "config/other.json", 1), "changed"},
		{"quote", strings.Replace(valid, `"exact label"`, `"other label"`, 1), "changed"},
		{"filler", "Here is a comprehensive rewrite: " + valid, "filler"},
		{"unchanged", source, "unchanged"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ok, reason := validateInstructionalRewrite(source, tc.output)
			require.False(t, ok)
			require.Contains(t, strings.ToLower(reason), strings.ToLower(tc.want))
		})
	}
}

func TestInstructionalRewriteRejectsVerbosePassiveFormalAndLabelLoss(t *testing.T) {
	source := "Revise changes the passage in the current piece after you review and accept the change. Place the button beside the panel. Use this step to avoid adding a heading. Run the check."
	candidates := instructionalEditCandidates(source)
	require.Len(t, candidates, 4)
	for _, tc := range []struct {
		name string
		id   string
		text string
		want string
	}{
		{"initial label lost", "s1", "Update the passage in the current piece once you have reviewed and accepted the change.", "initial action or UI label"},
		{"verbose placement", "s2", "Place the button in a position next to the panel.", "longer"},
		{"passive inflation", "s3", "Use this step to prevent a heading from being added.", "longer"},
		{"formal replacement", "s4", "Execute the check.", "wordy or formal"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, failure := applyInstructionalEdits(source, candidates, []rewriteEdit{{ID: tc.id, Text: tc.text}})
			require.NotEmpty(t, failure)
			require.Contains(t, strings.ToLower(failure), strings.ToLower(tc.want))
		})
	}
	// Concrete tightening is accepted.
	tightSource := "To avoid adding a heading, press Enter twice."
	tightCandidates := instructionalEditCandidates(tightSource)
	output, failure := applyInstructionalEdits(tightSource, tightCandidates, []rewriteEdit{{ID: "s1", Text: "Press Enter twice to avoid adding a heading."}})
	require.Empty(t, failure)
	require.Equal(t, "Press Enter twice to avoid adding a heading.", output)
}

func TestInstructionalRewriteSalvagesSafeSentenceAndRetriesWithFeedback(t *testing.T) {
	source := "Open **Settings > Account** and select `Export data`. Keep 3 backups."
	candidates := instructionalEditCandidates(source)
	partial := rewriteEditsJSON(
		rewriteEdit{ID: "s1", Text: "Go to @@P1@@ and choose @@P2@@."},
		rewriteEdit{ID: "s2", Text: "Retain 4 @@P1@@ backups."},
	)
	output, rejections, failure := applyInstructionalEditsDetailed(source, candidates, []rewriteEdit{
		{ID: "s1", Text: "Go to @@P1@@ and choose @@P2@@."},
		{ID: "s2", Text: "Retain 4 @@P1@@ backups."},
	})
	require.Empty(t, failure)
	require.Len(t, rejections, 1)
	require.Equal(t, "s2", rejections[0].ID)
	require.Equal(t, "Go to **Settings > Account** and choose `Export data`. Keep 3 backups.", output)

	ctx := t.Context()
	s, p := editorialFixture(t, source)
	gateway := &rewriteGateway{responses: []string{partial, partial}}
	s.service.gateway = gateway
	req, err := s.RequestFeedback(ctx, p.ID, p.Generation, "salvage", Feedback{Message: "Rewrite in a natural voice", Route: RewriteRouteInstructional})
	require.NoError(t, err)
	require.NoError(t, s.next(ctx))
	req, err = s.EditorialRequest(ctx, req.ID)
	require.NoError(t, err)
	require.Equal(t, "available", req.Status, req.Error)
	require.Equal(t, []string{"Go to **Settings > Account** and choose `Export data`. Keep 3 backups."}, req.Candidates)
	require.Len(t, gateway.calls, 2)
	require.Contains(t, gateway.calls[1].Instruction, "[s2]")
	require.Contains(t, gateway.calls[1].Instruction, "number, qualification, date or code changed")
}

func TestInstructionalRewriteRejectsQualifierAndSubjectActionSlips(t *testing.T) {
	for _, tc := range []struct {
		name   string
		source string
		edit   string
		want   string
	}{
		{
			name:   "dropped quantifier",
			source: "It also flags some English claims that infer equivalence from a lack of statistical significance.",
			edit:   "It flags English claims that infer equivalence from a lack of statistical significance.",
			want:   "number, qualification, date or code changed",
		},
		{
			name:   "weakened quantifier",
			source: "It also flags some English claims that infer equivalence from a lack of statistical significance.",
			edit:   "It also flags many English claims that infer equivalence from a lack of statistical significance.",
			want:   "number, qualification, date or code changed",
		},
		{
			name:   "changed gerund subject and action",
			source: "Attaching a public excerpt assigns the next available number.",
			edit:   "Assigning a public excerpt adds the next available number.",
			want:   "grammatical subject or action relationship changed",
		},
		{
			name:   "label subject turned into imperative",
			source: "Revise changes the passage in the current piece after you review and accept the change.",
			edit:   "Revise the passage in the current piece after you review and accept the change.",
			want:   "grammatical subject or action relationship changed",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidates := instructionalEditCandidates(tc.source)
			require.Len(t, candidates, 1)
			_, failure := applyInstructionalEdits(tc.source, candidates, []rewriteEdit{{ID: "s1", Text: tc.edit}})
			require.Contains(t, failure, tc.want)
		})
	}

	// The same declarative relationship can still be edited without changing
	// its subject or action.
	source := "Revise changes the passage in the current piece after you review and accept the change."
	candidates := instructionalEditCandidates(source)
	output, failure := applyInstructionalEdits(source, candidates, []rewriteEdit{{ID: "s1", Text: "Revise changes the passage in the current piece after you review and accept it."}})
	require.Empty(t, failure)
	require.Equal(t, "Revise changes the passage in the current piece after you review and accept it.", output)
}

func TestInstructionalRewriteSemanticEditorialCheckRejectsRetriesAndIsolatesQuery(t *testing.T) {
	ctx := t.Context()
	source := "Open **Settings > Account** and select `Export data`. Never share this file without consent."
	s, p := editorialFixture(t, source)
	edit := rewriteEditsJSON(rewriteEdit{ID: "s1", Text: "Go to @@P1@@ and choose @@P2@@."})
	gateway := &rewriteGateway{
		responses: []string{edit, edit},
		editorialResponses: []string{
			rewriteEditorialJSON(rewriteEditorialVerdict{ID: "s1", Accept: false, Reason: "Changes which action selects the protected item and drops the original instruction."}),
			rewriteEditorialJSON(rewriteEditorialVerdict{ID: "s1", Accept: true, Benefit: "Names the action so readers can scan the step", Reason: "preserves the original action"}),
		},
	}
	s.service.gateway = gateway
	req, err := s.RequestFeedback(ctx, p.ID, p.Generation, "semantic-retry", Feedback{Message: "Rewrite in a natural voice", Route: RewriteRouteInstructional})
	require.NoError(t, err)
	require.NoError(t, s.next(ctx))
	req, err = s.EditorialRequest(ctx, req.ID)
	require.NoError(t, err)
	require.Equal(t, "available", req.Status, req.Error)
	require.Equal(t, []string{"Go to **Settings > Account** and choose `Export data`. Never share this file without consent."}, req.Candidates)
	require.Len(t, gateway.calls, 2)
	require.Len(t, gateway.editorialCalls, 2)
	require.Contains(t, gateway.calls[1].Instruction, "Changes which action selects the protected item")

	review := gateway.editorialCalls[0]
	require.Equal(t, instructionalEditorialSchema, review.SchemaJSON)
	require.Contains(t, review.Instruction, "When in doubt, reject")
	require.Contains(t, review.Instruction, "specific")
	require.Contains(t, review.Query, "[s1]")
	require.Contains(t, review.Query, "Original: Open @@P1@@ and select @@P2@@.")
	require.Contains(t, review.Query, "Edited: Go to @@P1@@ and choose @@P2@@.")
	require.NotContains(t, review.Query, "Never share")
	require.NotContains(t, review.Query, "Settings > Account")
	require.NotContains(t, review.Query, "Export data")
	for _, call := range []GatewayRequest{gateway.calls[0], review} {
		require.Equal(t, "local_only", call.Locality)
		require.Equal(t, "write.default", call.Role)
		require.Equal(t, prosePrivacyClass, call.PrivacyClass)
		require.Equal(t, prosePrivacySource, call.PrivacySource)
	}
}

func TestInstructionalRewriteSemanticEditorialCheckRequiresSpecificBenefit(t *testing.T) {
	ctx := t.Context()
	source := "Open **Settings > Account** and select `Export data`."
	s, p := editorialFixture(t, source)
	edit := rewriteEditsJSON(rewriteEdit{ID: "s1", Text: "Go to @@P1@@ and choose @@P2@@."})
	gateway := &rewriteGateway{
		responses:          []string{edit},
		editorialResponses: []string{rewriteEditorialJSON(rewriteEditorialVerdict{ID: "s1", Accept: true, Benefit: "Clearer and more natural", Reason: "reads better"})},
	}
	s.service.gateway = gateway
	req, err := s.RequestFeedback(ctx, p.ID, p.Generation, "generic-benefit", Feedback{Message: "Rewrite in a natural voice", Route: RewriteRouteInstructional})
	require.NoError(t, err)
	require.NoError(t, s.next(ctx))
	req, err = s.EditorialRequest(ctx, req.ID)
	require.NoError(t, err)
	require.Equal(t, "failed", req.Status)
	require.Contains(t, req.Error, "semantic editorial check found no specific benefit to the reader")
	require.Empty(t, req.Candidates)
	require.Len(t, gateway.calls, 2)
	require.Len(t, gateway.editorialCalls, 2)
	working, err := s.DeskRead(ctx, "studio_piece", p.ID, nil)
	require.NoError(t, err)
	require.Equal(t, source, working.(DeskPiece).Text)
}

func TestInstructionalRewriteAllowsQualifiedSentenceSplit(t *testing.T) {
	source := "Open the panel; keep the file. Review every item before saving."
	split := "Open the panel. Keep the file. Review every item before saving."
	ok, reason := validateInstructionalRewrite(source, split)
	require.True(t, ok, reason)
	candidates := instructionalEditCandidates(source)
	output, failure := applyInstructionalEdits(source, candidates, []rewriteEdit{{ID: "s1", Text: "Open the panel. Keep the file."}})
	require.Empty(t, failure)
	require.Equal(t, split, output)

	// Punctuation-only rewriting that does not split is still rejected.
	_, failure = applyInstructionalEdits(source, candidates, []rewriteEdit{{ID: "s1", Text: "Open the panel, keep the file."}})
	require.Contains(t, failure, "unchanged")
}

func TestInstructionalRewriteReviewFirstNoChangeIsActionable(t *testing.T) {
	ctx := t.Context()
	source := "Click Save."
	s, p := editorialFixture(t, source)
	reviewedNoChange := `{"review":[{"id":"s1","obstacle":""}],"edits":[]}`
	gateway := &rewriteGateway{responses: []string{reviewedNoChange, reviewedNoChange}}
	s.service.gateway = gateway
	req, err := s.RequestFeedback(ctx, p.ID, p.Generation, "review-no-change", Feedback{Message: "Rewrite in a natural voice", Route: RewriteRouteInstructional})
	require.NoError(t, err)
	require.NoError(t, s.next(ctx))
	req, err = s.EditorialRequest(ctx, req.ID)
	require.NoError(t, err)
	require.Equal(t, "failed", req.Status)
	require.Contains(t, req.Error, "no change was proposed")
	require.Contains(t, req.Error, "original draft is unchanged")
	require.Empty(t, req.Candidates)
	require.Len(t, gateway.calls, 1, "clear prose should not be retried for a forced edit")
	working, err := s.DeskRead(ctx, "studio_piece", p.ID, nil)
	require.NoError(t, err)
	require.Equal(t, source, working.(DeskPiece).Text)
}

func TestInstructionalRewriteReviewObstacleWithoutEditRetries(t *testing.T) {
	ctx := t.Context()
	source := "Open the panel and keep the file."
	s, p := editorialFixture(t, source)
	obstacleOnly := `{"review":[{"id":"s1","obstacle":"too many clauses"}],"edits":[]}`
	gateway := &rewriteGateway{responses: []string{obstacleOnly, obstacleOnly}}
	s.service.gateway = gateway
	req, err := s.RequestFeedback(ctx, p.ID, p.Generation, "review-obstacle", Feedback{Message: "Rewrite in a natural voice", Route: RewriteRouteInstructional})
	require.NoError(t, err)
	require.NoError(t, s.next(ctx))
	req, err = s.EditorialRequest(ctx, req.ID)
	require.NoError(t, err)
	require.Equal(t, "failed", req.Status)
	require.Contains(t, req.Error, "named reader obstacles")
	require.Len(t, gateway.calls, 2)
	require.NotEmpty(t, gateway.calls[1].Instruction)
}

func TestInstructionalRewriteEditorialQueryCarriesObstacleAndSplitBenefit(t *testing.T) {
	ctx := t.Context()
	source := "Open the panel and keep the file."
	s, p := editorialFixture(t, source)
	edit := rewriteEditsJSON(rewriteEdit{ID: "s1", Obstacle: "long clause", Text: "Open the panel. Keep the file."})
	gateway := &rewriteGateway{
		responses:          []string{edit},
		editorialResponses: []string{rewriteEditorialJSON(rewriteEditorialVerdict{ID: "s1", Accept: true, Benefit: "Splits two independent instructions so each step is easy to scan"})},
	}
	s.service.gateway = gateway
	req, err := s.RequestFeedback(ctx, p.ID, p.Generation, "obstacle-query", Feedback{Message: "Rewrite in a natural voice", Route: RewriteRouteInstructional})
	require.NoError(t, err)
	require.NoError(t, s.next(ctx))
	req, err = s.EditorialRequest(ctx, req.ID)
	require.NoError(t, err)
	require.Equal(t, "available", req.Status, req.Error)
	require.Contains(t, gateway.editorialCalls[0].Query, "Obstacle: long clause")
}

func TestInstructionalRewritePrivacyTermInsideProtectedCodeDoesNotBlockEdit(t *testing.T) {
	source := "Run `private_tool.py` now."
	candidates := instructionalEditCandidates(source)
	require.Len(t, candidates, 1)
	require.Equal(t, "Run @@P1@@ now.", candidates[0].Masked)
	require.Len(t, instructionalEditCandidates("Never share this file without consent."), 0)
}
