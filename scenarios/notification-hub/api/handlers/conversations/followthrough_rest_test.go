package conversations_test

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations"
)

func TestAnonymousQueueReadinessContainsOnlyCounts(t *testing.T) {
	f := newReaderFixture(t)
	ctx := context.Background()
	open := f.ask(t, "run:valid-run-1", "still-open")
	settled := f.ask(t, "run:valid-run-1", "already-answered")
	_, err := f.client.Answer(ctx, reading("owner", &v1.AnswerRequest{AskId: settled, Answer: "yes"}))
	require.NoError(t, err)
	_, err = f.primary.ExecContext(ctx, `UPDATE asks SET quality_grade='needs_work',quality_report=?,deadline='2000-01-01T00:00:00Z' WHERE id=?`,
		`{"findings":[{"owner":"page","message":"private text"},{"owner":"page"},{"owner":"hub","code":"related_open_decision"}]}`, open)
	require.NoError(t, err)
	read := func() string {
		t.Helper()
		request, err := http.NewRequest(http.MethodGet, f.url+"/api/v1/conversations/queue-readiness", nil)
		require.NoError(t, err)
		request.Header.Set("X-Vrooli-Identity-Subject", "alice")
		resp, err := (&http.Client{Transport: &http.Transport{}}).Do(request)
		require.NoError(t, err)
		defer resp.Body.Close()
		require.Equal(t, http.StatusOK, resp.StatusCode)
		require.Equal(t, "no-store", resp.Header.Get("Cache-Control"))
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		return string(body)
	}
	_, err = f.primary.ExecContext(ctx, `INSERT INTO notification_events (notification_id, state, reason, created_at)
		SELECT notification_id, 'unroutable', 'private route detail', '2000-01-01T00:00:00Z' FROM asks WHERE id=?`, open)
	require.NoError(t, err)
	before := `{"open":1,"ready":0,"needs_work":1,"refused":0,"ungraded":0,"overdue":1,"without_delivery":1,"overdue_without_delivery":1,"unroutable_without_delivery":1,"findings":{"producer":0,"page":1,"hub":1,"related":1}}`
	require.JSONEq(t, before, read())
	_, err = f.primary.ExecContext(ctx, `INSERT INTO receipts (id, notification_id, channel, delivered_at)
		SELECT 'queue-delivery-receipt', notification_id, 'web_push', '2000-01-01T00:00:00Z' FROM asks WHERE id=?`, open)
	require.NoError(t, err)
	require.JSONEq(t, strings.NewReplacer(`"without_delivery":1`, `"without_delivery":0`,
		`"overdue_without_delivery":1`, `"overdue_without_delivery":0`,
		`"unroutable_without_delivery":1`, `"unroutable_without_delivery":0`).Replace(before), read())
	_, err = f.primary.ExecContext(ctx, `DELETE FROM receipts WHERE id='queue-delivery-receipt'`)
	require.NoError(t, err)
	_, err = f.primary.ExecContext(ctx, `UPDATE asks SET deadline='2999-01-01T00:00:00Z' WHERE id=?`, open)
	require.NoError(t, err)
	require.JSONEq(t, strings.NewReplacer(`"overdue":1`, `"overdue":0`,
		`"overdue_without_delivery":1`, `"overdue_without_delivery":0`).Replace(before), read())
}

func TestAnonymousDecisionFamilyListsOnlyOpenReferences(t *testing.T) {
	f := newReaderFixture(t)
	ctx := context.Background()
	group := func(r *v1.AskRequest) {
		family, cause := "release-guard", "Two independent checks must pass before the release."
		r.DecisionFamily, r.DecisionCause = &family, &cause
	}
	first := f.ask(t, "run:valid-run-1", "network-check", group)
	second := f.ask(t, "run:valid-run-2", "storage-check", group)
	settled := f.ask(t, "run:valid-run-1", "earlier-check", group)
	_, err := f.client.Answer(ctx, reading("owner", &v1.AnswerRequest{AskId: settled, Answer: "yes"}))
	require.NoError(t, err)
	request, err := http.NewRequest(http.MethodGet, f.url+"/api/v1/conversations/decision-family?family=release-guard", nil)
	require.NoError(t, err)
	request.Header.Set("X-Vrooli-Identity-Subject", "alice")
	resp, err := (&http.Client{Transport: &http.Transport{}}).Do(request)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.Contains(t, string(body), first)
	require.Contains(t, string(body), second)
	require.NotContains(t, string(body), settled)
	require.NotContains(t, string(body), "network-check")
	require.NotContains(t, string(body), "independent checks")
	different := f.ask(t, "run:valid-run-2", "different-cause", func(r *v1.AskRequest) {
		group(r)
		cause := "A separate release uses the same short key."
		r.DecisionCause = &cause
	})
	detail, err := f.client.GetAsk(ctx, reading("owner", &v1.GetAskRequest{AskId: first}))
	require.NoError(t, err)
	var familyIDs []string
	for _, related := range detail.Msg.GetAsk().GetRelated() {
		if related.GetBasis() == "family" {
			familyIDs = append(familyIDs, related.GetAskId())
		}
	}
	require.Equal(t, []string{second}, familyIDs)
	require.NotContains(t, familyIDs, different)
}

// The owner reports what the answer started; the read projection on the ask is
// the only thing the UI needs.
func TestFollowthroughIsReportedByTheOwnerAndProjectedOnTheAsk(t *testing.T) {
	f := newReaderFixture(t)
	askID := f.ask(t, "owner", "ft-1")
	_, err := f.client.Answer(context.Background(), reading("owner", &v1.AnswerRequest{AskId: askID, Answer: "yes"}))
	require.NoError(t, err)

	status, body := postFollowthrough(t, f, "alice", askID, `{"state":"running","owner":"scenario:agent-manager","run_ref":"run-1","bound_seconds":3600,"summary":"Rewriting both floors."}`)
	require.Equal(t, http.StatusOK, status, body)
	require.Contains(t, body, `"state":"running"`)

	read, err := f.client.GetAsk(context.Background(), reading("owner", &v1.GetAskRequest{AskId: askID}))
	require.NoError(t, err)
	require.NotNil(t, read.Msg.GetAsk().GetFollowthrough())
	require.Equal(t, "running", read.Msg.GetAsk().GetFollowthrough().GetState())
	require.Equal(t, int32(3600), read.Msg.GetAsk().GetFollowthrough().GetBoundSeconds())

	// Another owner cannot report on this ask, and the response does not say
	// whether it exists.
	status, _ = postFollowthrough(t, f, "bob", askID, `{"state":"done"}`)
	require.Equal(t, http.StatusNotFound, status)

	status, body = postFollowthrough(t, f, "alice", askID, `{"state":"sideways"}`)
	require.Equal(t, http.StatusBadRequest, status)
	require.Contains(t, body, "queued")
}

func TestFollowthroughAcceptsOnlyTheCreatingProducer(t *testing.T) {
	f := newReaderFixture(t)
	askID := f.ask(t, "bearer:snd-desk", "producer-followthrough")
	const report = `{"state":"done","owner":"claimed-owner","summary":"Published the report."}`
	status, _ := postFollowthrough(t, f, "bearer:snd-desk", askID, report)
	require.Equal(t, http.StatusBadRequest, status)

	ctx := context.Background()
	answer := &v1.AnswerRequest{AskId: askID, Answer: "yes"}
	_, err := f.client.Answer(ctx, reading("bearer:snd-desk", answer))
	require.Error(t, err)
	_, err = f.client.Answer(ctx, reading("owner", answer))
	require.NoError(t, err)

	for _, caller := range []string{"bearer:snd-treasury", "bearer:svc-desk"} {
		status, _ = postFollowthrough(t, f, caller, askID, report)
		require.Equal(t, http.StatusNotFound, status, caller)
	}
	status, body := postFollowthrough(t, f, "bearer:snd-desk", askID, report)
	require.Equal(t, http.StatusOK, status, body)
	read, err := f.client.GetAsk(ctx, reading("owner", &v1.GetAskRequest{AskId: askID}))
	require.NoError(t, err)
	followthrough := read.Msg.GetAsk().GetFollowthrough()
	require.Equal(t, "done", followthrough.GetState())
	require.NotEmpty(t, followthrough.GetOwner())
	require.NotEqual(t, "claimed-owner", followthrough.GetOwner())
}

func postFollowthrough(t *testing.T, f *readerFixture, owner, askID, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost,
		f.url+"/api/v1/conversations/asks/"+url.PathEscape(askID)+"/followthrough", strings.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	if token, ok := strings.CutPrefix(owner, "bearer:"); ok {
		req.Header.Set("Authorization", "Bearer "+token)
	} else if owner != "" {
		req.Header.Set("X-Vrooli-Identity-Subject", owner)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func TestClassifyOpenDecisionWithoutProducerIdentity(t *testing.T) {
	f := newReaderFixture(t)
	ctx := context.Background()
	askID := f.ask(t, "run:valid-run-1", "film-review", func(r *v1.AskRequest) {
		r.SubjectKey = "film-review"
		r.Questions = []*v1.AskQuestion{{Id: "score", Type: "text", Prompt: "Score the attachment", Help: "Use a number from 0 to 10."}}
	})
	path := f.url + "/api/v1/conversations/asks/" + url.PathEscape(askID) + "/classification"
	patch := func(body string) int {
		t.Helper()
		req, err := http.NewRequest(http.MethodPatch, path, strings.NewReader(body))
		require.NoError(t, err)
		resp, err := (&http.Client{Transport: &http.Transport{}}).Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		return resp.StatusCode
	}
	require.Equal(t, http.StatusNoContent, patch(`{"decision_kind":"judge","revision":0}`))
	require.Equal(t, http.StatusConflict, patch(`{"decision_kind":"review","revision":0}`))
	path = strings.TrimSuffix(path, "/classification") + "/presentation"
	readRevision := func(status int, body string) {
		t.Helper()
		request, err := http.NewRequest(http.MethodGet, path, nil)
		require.NoError(t, err)
		request.Header.Set("X-Vrooli-Identity-Subject", "alice")
		resp, err := (&http.Client{Transport: &http.Transport{}}).Do(request)
		require.NoError(t, err)
		defer resp.Body.Close()
		require.Equal(t, status, resp.StatusCode)
		if body != "" {
			got, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			require.JSONEq(t, body, string(got))
			require.Equal(t, "no-store", resp.Header.Get("Cache-Control"))
		}
	}
	readRevision(http.StatusOK, `{"revision":1}`)
	referenceURL := f.url + "/api/v1/conversations/presentation-reference?subject_key=film-review"
	referenceRequest, err := http.NewRequest(http.MethodGet, referenceURL, nil)
	require.NoError(t, err)
	referenceRequest.Header.Set("X-Vrooli-Identity-Subject", "alice")
	ref, err := (&http.Client{Transport: &http.Transport{}}).Do(referenceRequest)
	require.NoError(t, err)
	defer ref.Body.Close()
	require.Equal(t, http.StatusOK, ref.StatusCode)
	refBody, err := io.ReadAll(ref.Body)
	require.NoError(t, err)
	require.JSONEq(t, `{"ask_id":"`+askID+`","revision":1}`, string(refBody))
	require.Equal(t, http.StatusBadRequest, patch(`{"answer":"yes","revision":1}`))
	require.Equal(t, http.StatusBadRequest, patch(`{"decision_family":"film-review","revision":1}`))
	require.Equal(t, http.StatusNoContent, patch(`{"big_picture":"  Compare the two complete cuts.  ","decision_family":"film-review","decision_cause":"Choose the base cut.","revision":1}`))
	read, err := f.client.GetAsk(ctx, reading("owner", &v1.GetAskRequest{AskId: askID}))
	require.NoError(t, err)
	require.Equal(t, "judge", read.Msg.GetAsk().GetDecisionKind())
	require.EqualValues(t, 2, read.Msg.GetAsk().GetRevisionCount())
	require.Equal(t, "Compare the two complete cuts.", read.Msg.GetAsk().GetBigPicture())
	require.Equal(t, "film-review", read.Msg.GetAsk().GetDecisionFamily())
	require.Equal(t, "Choose the base cut.", read.Msg.GetAsk().GetDecisionCause())
	require.Equal(t, []string{"decision_family"}, read.Msg.GetAsk().GetRevisions()[0].GetPresentationChanges())
	require.Equal(t, []string{"decision_kind"}, read.Msg.GetAsk().GetRevisions()[1].GetPresentationChanges())
	require.Equal(t, "Continue with film-review?", read.Msg.GetAsk().GetQuestion())
	oldDeadline, err := time.Parse(time.RFC3339Nano, read.Msg.GetAsk().GetDeadline())
	require.NoError(t, err)
	require.Equal(t, http.StatusBadRequest, patch(`{"extend_to":"`+oldDeadline.Add(-time.Minute).Format(time.RFC3339Nano)+`","revision":2}`))
	nextDeadline := oldDeadline.Add(time.Hour)
	require.Equal(t, http.StatusNoContent, patch(`{"extend_to":"`+nextDeadline.Format(time.RFC3339Nano)+`","revision":2}`))
	read, err = f.client.GetAsk(ctx, reading("owner", &v1.GetAskRequest{AskId: askID}))
	require.NoError(t, err)
	require.EqualValues(t, 3, read.Msg.GetAsk().GetRevisionCount())
	previous, err := time.Parse(time.RFC3339Nano, read.Msg.GetAsk().GetRevisions()[0].GetDeadline())
	require.NoError(t, err)
	require.True(t, oldDeadline.Equal(previous))
	current, err := time.Parse(time.RFC3339Nano, read.Msg.GetAsk().GetDeadline())
	require.NoError(t, err)
	require.True(t, nextDeadline.Equal(current))
	originalQuestion, originalOptions := read.Msg.GetAsk().GetQuestion(), read.Msg.GetAsk().GetOptions()
	require.Equal(t, http.StatusBadRequest, patch(`{"question":" ","revision":3}`))
	require.Equal(t, http.StatusNoContent, patch(`{"question":"Use the selected cut as the edit base?","revision":3}`))
	read, err = f.client.GetAsk(ctx, reading("owner", &v1.GetAskRequest{AskId: askID}))
	require.NoError(t, err)
	require.EqualValues(t, 4, read.Msg.GetAsk().GetRevisionCount())
	require.Equal(t, "Use the selected cut as the edit base?", read.Msg.GetAsk().GetQuestion())
	require.Equal(t, originalOptions, read.Msg.GetAsk().GetOptions())
	require.Equal(t, originalQuestion, read.Msg.GetAsk().GetRevisions()[0].GetQuestion())
	require.Equal(t, originalOptions, read.Msg.GetAsk().GetRevisions()[0].GetOptions())
	require.Equal(t, http.StatusBadRequest, patch(`{"option_labels":{"unknown":"Unknown choice"},"revision":4}`))
	require.Equal(t, http.StatusNoContent, patch(`{"option_labels":{"yes":"Use this cut for the next edit"},"revision":4}`))
	read, err = f.client.GetAsk(ctx, reading("owner", &v1.GetAskRequest{AskId: askID}))
	require.NoError(t, err)
	require.EqualValues(t, 5, read.Msg.GetAsk().GetRevisionCount())
	require.Equal(t, "yes", read.Msg.GetAsk().GetOptions()[0].GetKey())
	require.Equal(t, "Use this cut for the next edit", read.Msg.GetAsk().GetOptions()[0].GetLabel())
	require.Equal(t, originalOptions[1:], read.Msg.GetAsk().GetOptions()[1:])
	require.Equal(t, originalOptions, read.Msg.GetAsk().GetRevisions()[0].GetOptions())
	require.Equal(t, http.StatusBadRequest, patch(`{"question_prompts":{"unknown":"Score the cut"},"revision":5}`))
	require.Equal(t, http.StatusNoContent, patch(`{"question_prompts":{"score":"Score the cut"},"revision":5}`))
	read, err = f.client.GetAsk(ctx, reading("owner", &v1.GetAskRequest{AskId: askID}))
	require.NoError(t, err)
	require.EqualValues(t, 6, read.Msg.GetAsk().GetRevisionCount())
	formQuestion := read.Msg.GetAsk().GetQuestions()[0]
	require.Equal(t, "score", formQuestion.GetId())
	require.Equal(t, "text", formQuestion.GetType())
	require.Equal(t, "Score the cut", formQuestion.GetPrompt())
	require.Equal(t, "Use a number from 0 to 10.", formQuestion.GetHelp())
	stale := reading("owner", &v1.AnswerRequest{AskId: askID, Answer: "yes"})
	stale.Header().Set("Hub-Answer-Revision", "5")
	_, err = f.client.Answer(ctx, stale)
	require.Error(t, err)
	require.Contains(t, err.Error(), "changed")
	_, err = f.client.Answer(ctx, reading("owner", &v1.AnswerRequest{AskId: askID, Answer: "yes"}))
	require.NoError(t, err)
	require.Equal(t, http.StatusNotFound, patch(`{"extend_to":"`+nextDeadline.Add(time.Hour).Format(time.RFC3339Nano)+`","revision":6}`))
	readRevision(http.StatusNotFound, "")
}

// The proto projection is the contract the UI reads: a detail carries the
// grade, the report, the suggestions and the follow-through; a list row carries
// the grade alone.
func TestDecisionDetailCarriesReadinessAndRelated(t *testing.T) {
	f := newReaderFixture(t)
	first := f.ask(t, "owner", "proj-1")
	second := f.ask(t, "owner", "proj-2")

	read, err := f.client.GetAsk(context.Background(), reading("owner", &v1.GetAskRequest{AskId: first}))
	require.NoError(t, err)
	ask := read.Msg.GetAsk()
	require.NotEmpty(t, ask.GetQualityGrade())
	require.NotEmpty(t, ask.GetQualityReport())
	require.NotEmpty(t, ask.GetRelated(), "the fixture's two asks share a question")
	require.Equal(t, second, ask.GetRelated()[0].GetAskId())
	require.Equal(t, "lexical", ask.GetRelated()[0].GetBasis())

	page, err := f.client.ListAsks(context.Background(), reading("owner", &v1.ListAsksRequest{OpenOnly: true}))
	require.NoError(t, err)
	require.NotEmpty(t, page.Msg.GetAsks())
	for _, row := range page.Msg.GetAsks() {
		require.NotEmpty(t, row.GetQualityGrade(), "a list row carries the grade")
		require.NotEmpty(t, row.GetQualitySummary(), "a list row carries one plain line")
		require.Empty(t, row.GetQualityReport(), "a list row never carries the whole report")
	}
}
