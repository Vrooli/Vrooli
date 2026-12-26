package studio

import (
	"testing"
)

func TestUnifiedReviewsFoldDecisionsIntoVersions(t *testing.T) {
	t.Log("[REQ:WS-P1-006]")
	st, ctx := newTestStudio(t)
	dir := t.TempDir()
	writeFixture(t, dir, "index.html", `<!doctype html><html><body><h1>Review stream</h1></body></html>`)
	w, err := st.CreateWork(ctx, CreateWorkInput{Title: "Review Fixture", Target: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	v1, err := st.AddVersion(ctx, AddVersionInput{WorkID: w.ID, Path: dir, Label: "v1", Notes: "first"})
	if err != nil {
		t.Fatal(err)
	}
	v2, err := st.AddVersion(ctx, AddVersionInput{WorkID: w.ID, Path: dir, Label: "v2", Notes: "second"})
	if err != nil {
		t.Fatal(err)
	}
	reviews, summary, err := st.Reviews(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(reviews) != 2 || summary.InReview != 2 || summary.NeedsAnswer != 0 || summary.Decided != 0 {
		t.Fatalf("unexpected initial reviews: %+v summary=%+v", reviews, summary)
	}
	for _, r := range reviews {
		if r.State != "in_review" || r.DecisionID != "" {
			t.Fatalf("expected in-review version without ask, got %+v", r)
		}
	}
	d, err := st.CreateDecision(ctx, DecisionInput{WorkID: w.ID, VersionLabel: "v2", Template: "ux-redesign", Question: "Keep v2?", Recommendation: "Use v2"})
	if err != nil {
		t.Fatal(err)
	}
	reviews, summary, err = st.Reviews(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(reviews) != 2 || summary.NeedsAnswer != 1 || summary.InReview != 1 || summary.Decided != 0 {
		t.Fatalf("decision did not fold into stream: %+v summary=%+v", reviews, summary)
	}
	if reviews[0].ID != v2.ID || reviews[0].State != "needs_answer" || reviews[0].DecisionID != d.ID || reviews[0].Question != "Keep v2?" {
		t.Fatalf("decision review should lead the stream: %+v", reviews[0])
	}
	if reviews[1].ID != v1.ID || reviews[1].State != "in_review" {
		t.Fatalf("passive review should stay in stream: %+v", reviews[1])
	}
	if _, err := st.AnswerDecision(ctx, d.ID, "approve"); err != nil {
		t.Fatal(err)
	}
	reviews, summary, err = st.Reviews(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if summary.NeedsAnswer != 0 || summary.Decided != 1 || summary.InReview != 1 {
		t.Fatalf("answered ask summary wrong: %+v", summary)
	}
	var answered *ReviewItem
	for i := range reviews {
		if reviews[i].ID == v2.ID {
			answered = &reviews[i]
		}
	}
	if answered == nil || answered.State != "answered" || answered.Decision == nil || answered.Decision.Status != "answered" || answered.Verdict != "Approve" {
		t.Fatalf("answered review wrong: %+v", answered)
	}
	// Overview carries the same unified stream alongside the existing keys.
	over, err := st.Overview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	rs, ok := over["reviews"].([]ReviewItem)
	if !ok || len(rs) != 2 {
		t.Fatalf("overview reviews missing or wrong type: %#v", over["reviews"])
	}
	sum, ok := over["reviewSummary"].(ReviewSummary)
	if !ok || sum.NeedsAnswer != 0 || sum.Decided != 1 || sum.All != 2 {
		t.Fatalf("overview review summary wrong: %#v", over["reviewSummary"])
	}
}

func TestAnswerDecisionWithReviewEntry(t *testing.T) {
	t.Log("[REQ:WS-P0-007]")
	st, ctx := newTestStudio(t)
	dir := t.TempDir()
	writeFixture(t, dir, "index.html", `<!doctype html><html><body><h1>Decision entry</h1></body></html>`)
	w, err := st.CreateWork(ctx, CreateWorkInput{Title: "Decision Entry Fixture", Target: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	v, err := st.AddVersion(ctx, AddVersionInput{WorkID: w.ID, Path: dir, Label: "v1", Notes: "first"})
	if err != nil {
		t.Fatal(err)
	}
	d, err := st.CreateDecision(ctx, DecisionInput{WorkID: w.ID, VersionLabel: "v1", Template: "ux-redesign", Question: "Keep v1?", Recommendation: "Use v1"})
	if err != nil {
		t.Fatal(err)
	}
	markup := map[string]any{"id": "m1", "type": "pin", "x": 0.4, "y": 0.5, "note": "tighten", "color": "#ff5757"}
	if _, err := st.answerDecision(ctx, d.ID, "promising", answerMeta{
		Body: "Direction is right; tighten the hero.", Summary: "Direction is right; tighten the hero.",
		Ratings:     map[string]int{"clarity": 8, "craft": 7},
		Markups:     []map[string]any{markup},
		Attachments: []map[string]any{{"id": "att1", "kind": "link", "name": "ref", "url": "https://example.com"}},
	}); err != nil {
		t.Fatal(err)
	}
	got, _, err := st.GetVersionByID(ctx, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "reviewed" || got.Feedback.Verdict != "Promising" {
		t.Fatalf("answer write-back wrong: status=%s verdict=%s", got.Status, got.Feedback.Verdict)
	}
	if got.Feedback.Scores["clarity"] != 8 || got.Feedback.Scores["craft"] != 7 {
		t.Fatalf("ratings not folded into feedback: %+v", got.Feedback.Scores)
	}
	if len(got.Feedback.Markups) != 1 || len(got.Feedback.Attachments) != 1 {
		t.Fatalf("markups/attachments not written: markups=%d atts=%d", len(got.Feedback.Markups), len(got.Feedback.Attachments))
	}
	if len(got.Feedback.Entries) != 1 {
		t.Fatalf("expected one feedback entry, got %d", len(got.Feedback.Entries))
	}
	e := got.Feedback.Entries[0]
	if e.Author != "You" || e.Body != "Direction is right; tighten the hero." || e.Verdict != "Promising" || e.Ratings["clarity"] != 8 || len(e.Markups) != 1 || len(e.Attachments) != 1 {
		t.Fatalf("decision answer entry wrong: %+v", e)
	}
	updated, err := st.GetDecision(ctx, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != "answered" || updated.Answer != "promising" || updated.AnswerSummary == "" {
		t.Fatalf("decision record wrong: %+v", updated)
	}
	reviews, summary, err := st.Reviews(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if summary.NeedsAnswer != 0 || summary.Decided != 1 || len(reviews) != 1 || reviews[0].State != "answered" {
		t.Fatalf("unified review state wrong: %+v %+v", reviews, summary)
	}
}
