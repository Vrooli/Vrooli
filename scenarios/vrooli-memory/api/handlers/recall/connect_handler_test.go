package recall

import (
	"context"
	"errors"
	"testing"
	"time"

	journal "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/journal"
	learningpb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-memory/v1/learning"

	"vrooli-memory/internal/learning"

	"vrooli-memory/internal/ledgerclient"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/scheduletest"
	routing "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
	sourcev1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/recall"
	sourceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/recall/recall_v1connect"
	scopes "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/scopes"
	scopesc "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/scopes/scopesv1connect"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/shared"
	memoryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-memory/v1/recall"
	"google.golang.org/protobuf/proto"
)

type unavailableRecall struct{}

var recallTestNow = time.Date(2026, 9, 4, 0, 0, 0, 0, time.UTC)

func (unavailableRecall) Recall(context.Context, *connect.Request[sourcev1.RecallRequest]) (*connect.Response[sourcev1.RecallResponse], error) {
	return nil, &ledgerclient.UnavailableError{Operation: "recall", Err: errors.New("source-ledger stopped")}
}

func (unavailableRecall) Wake(context.Context, *connect.Request[sourcev1.WakeRequest]) (*connect.Response[sourcev1.WakeResponse], error) {
	return nil, connect.NewError(connect.CodeUnimplemented, errors.New("unused"))
}

func (unavailableRecall) Zoom(context.Context, *connect.Request[sourcev1.ZoomRequest]) (*connect.Response[sourcev1.ZoomResponse], error) {
	return nil, connect.NewError(connect.CodeUnimplemented, errors.New("unused"))
}

func (unavailableRecall) ListSiblingEvents(context.Context, *connect.Request[sourcev1.ListSiblingEventsRequest]) (*connect.Response[sourcev1.ListSiblingEventsResponse], error) {
	return nil, connect.NewError(connect.CodeUnimplemented, errors.New("unused"))
}

var _ sourceconnect.RecallServiceClient = unavailableRecall{}

func TestRecallReturnsTypedUnavailableWhenSourceLedgerIsDown(t *testing.T) {
	h := NewConnectHandler(unavailableRecall{}, nil, scheduletest.New(recallTestNow))
	_, err := h.Recall(context.Background(), connect.NewRequest(&memoryv1.RecallRequest{Query: "durable memory", Scope: "agent-memory"}))
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
}

type revisionRecall struct{ unavailableRecall }

func (revisionRecall) Recall(_ context.Context, req *connect.Request[sourcev1.RecallRequest]) (*connect.Response[sourcev1.RecallResponse], error) {
	if req.Header().Get(subscriberAuthorization) != "" {
		return nil, connect.NewError(connect.CodeInternal, errors.New("subscriber credential reached ledger"))
	}
	resp := connect.NewResponse(&sourcev1.RecallResponse{Hits: []*sourcev1.RecallHit{{Text: "local evidence", Trust: shared.TrustState_TRUST_STATE_ACCEPTED, CitationNodeIds: []string{"citation"}}}})
	resp.Header().Set(ledgerclient.RevisionHeader, "3.4")
	return resp, nil
}

type revisionPolicy struct {
	scopesc.ScopesServiceClient
	req *connect.Request[scopes.GetPolicyRequest]
	err error
}

func (p *revisionPolicy) GetPolicy(_ context.Context, req *connect.Request[scopes.GetPolicyRequest]) (*connect.Response[scopes.GetPolicyResponse], error) {
	p.req = req
	if p.err != nil {
		return nil, p.err
	}
	resp := connect.NewResponse(&scopes.GetPolicyResponse{})
	resp.Header().Set(ledgerclient.RevisionHeader, "3.4")
	return resp, nil
}

type subscriberFixture struct {
	req        *connect.Request[routing.QueryRequest]
	err        error
	validUntil time.Time
}

func (s *subscriberFixture) Query(_ context.Context, req *connect.Request[routing.QueryRequest]) (*connect.Response[routing.QueryResponse], error) {
	s.req = req
	if s.err != nil {
		return nil, s.err
	}
	resp := connect.NewResponse(&routing.QueryResponse{Ranked: []*routing.SearchHit{{Snippet: "subscriber evidence"}}})
	resp.Header().Set(subscriberValidUntil, s.validUntil.Format(time.RFC3339Nano))
	return resp, nil
}

func TestRecallSubscriberIsOptInAndRechecksOriginalGrant(t *testing.T) {
	h := NewConnectHandler(revisionRecall{}, nil, scheduletest.New(recallTestNow))
	policy, provider := &revisionPolicy{}, &subscriberFixture{validUntil: recallTestNow.Add(time.Minute)}
	h.policy, h.subscriber = policy, provider
	req := connect.NewRequest(&memoryv1.RecallRequest{Query: "weather", Category: "private-category", Scope: "private-team", Limit: 4})
	req.Header().Set("Authorization", "Bearer ledger-caller")
	req.Header().Set(subscriberAuthorization, "Bearer subscriber-caller")
	resp, err := h.Recall(t.Context(), req)
	require.NoError(t, err)
	require.Nil(t, resp.Msg.GetSubscriberIntelligence())
	require.Nil(t, provider.req)
	require.Equal(t, shared.TrustState_TRUST_STATE_ACCEPTED, resp.Msg.GetHits()[0].GetTrust())
	require.Equal(t, []string{"citation"}, resp.Msg.GetHits()[0].GetCitationNodeIds())
	req.Msg.IncludeSubscriberIntelligence = true
	resp, err = h.Recall(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, "subscriber evidence", resp.Msg.GetSubscriberIntelligence().GetRanked()[0].GetSnippet())
	require.Len(t, resp.Msg.GetHits(), 1)
	require.True(t, proto.Equal(&routing.QueryRequest{Query: "weather", Types: []string{subscriberProvider}, Limit: 4}, provider.req.Msg))
	require.Equal(t, "Bearer subscriber-caller", provider.req.Header().Get("Authorization"))
	require.Equal(t, "private-team", policy.req.Msg.GetScope())
	require.Equal(t, "Bearer ledger-caller", policy.req.Header().Get("Authorization"))
	require.Empty(t, policy.req.Header().Get(subscriberAuthorization))
	require.Equal(t, sourceconnect.RecallServiceRecallProcedure, policy.req.Header().Get(ledgerclient.ExpectedOperationHeader))
	require.Equal(t, "3.4", policy.req.Header().Get(ledgerclient.ExpectedRevisionHeader))
	provider.validUntil = recallTestNow
	resp, err = h.Recall(t.Context(), req)
	require.NoError(t, err)
	require.Len(t, resp.Msg.GetHits(), 1)
	require.Nil(t, resp.Msg.GetSubscriberIntelligence())
	require.Equal(t, "entitlement_expired", resp.Msg.GetDegradations()[0].GetReason())

	provider.err = connect.NewError(connect.CodeUnavailable, errors.New("fixture outage"))
	resp, err = h.Recall(t.Context(), req)
	require.NoError(t, err)
	require.Len(t, resp.Msg.GetHits(), 1)
	require.Nil(t, resp.Msg.GetSubscriberIntelligence())
	require.Equal(t, "provider_unavailable", resp.Msg.GetDegradations()[0].GetReason())

	policy.err = connect.NewError(connect.CodeAborted, errors.New("fixture policy changed"))
	resp, err = h.Recall(t.Context(), req)
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	require.Nil(t, resp)
}

// [REQ:LV-12] Later-run negative feedback changes the evidence on recalled advice.
func TestRecallLearningEvidenceAppliesLaterFeedback(t *testing.T) {
	stamp := recallTestNow.Add(-time.Minute).Format(time.RFC3339Nano)
	attempt := &learningpb.Attempt{AttemptId: "attempt-1", TaskId: "task-1", Operation: "demo.run", ContextKey: "ctx", StartedAt: stamp, FinishedAt: stamp, TaskStartedAt: stamp, AttemptNumber: 1, Outcome: "verified_success", EvidenceRefs: []string{"observed:ok"}, RecallStatus: "matched", Provenance: "agent", Trigger: "task", Approach: "test", Advice: []*learningpb.AdviceUse{{EntryId: "note-1", Decision: "applied", DecisionChange: "selected:one", Verdict: "supported", EvidenceRefs: []string{"observed:ok"}}}}
	body, err := learning.Encode(attempt)
	if err != nil {
		t.Fatal(err)
	}
	observation, err := learning.EncodeObservation(&learningpb.Observation{ObservationId: "feedback-1", AttemptId: "attempt-1", Disposition: "contradicted", EvidenceRefs: []string{"later:failed"}, MethodRevision: "learn.feedback", Provenance: "agent", ObservedAt: stamp}, recallTestNow)
	if err != nil {
		t.Fatal(err)
	}
	hits := []*memoryv1.RecallHit{{EntryId: "note-1"}}
	applyLearningEvidence(hits, []*journal.Entry{{Body: body}, {Body: body}, {Body: observation}}, true, recallTestNow)
	if hits[0].Supported != 0 || hits[0].Contradicted != 1 || !hits[0].GetEvidenceReliable() {
		t.Fatalf("wrong evidence: %+v", hits[0])
	}
	applyLearningEvidence(hits, []*journal.Entry{{Body: body}}, false, recallTestNow)
	if hits[0].GetEvidenceReliable() {
		t.Fatal("partial evidence must remain unreliable")
	}
}

func TestRecallNoteInheritsOriginEvidenceAndRootContext(t *testing.T) {
	stamp := recallTestNow.Format(time.RFC3339Nano)
	root := &learningpb.Attempt{AttemptId: "root", TaskId: "task", Operation: "demo.run", ContextKey: "stable", StartedAt: stamp, FinishedAt: stamp, TaskStartedAt: stamp, AttemptNumber: 1, Outcome: "verified_success", EvidenceRefs: []string{"checked:root"}, RecallStatus: "no_match", Provenance: "agent", Trigger: "task", Approach: "test"}
	child := *root
	child.AttemptId, child.ParentAttemptId, child.ContextKey, child.StepName = "child", proto.String("root"), "step-context", proto.String("choice")
	child.Outcome, child.FailureFingerprint = "failed", "fixture:failed"
	rootBody, err := learning.Encode(root)
	require.NoError(t, err)
	childBody, err := learning.Encode(&child)
	require.NoError(t, err)
	noteBody, err := learning.EncodeObservation(&learningpb.Observation{ObservationId: "note", AttemptId: "child", Disposition: "unknown", Correction: `preference/v1 {"option_id":"bad"}`, EvidenceRefs: []string{"observed:note"}, MethodRevision: "learn.preference", Provenance: "agent", ObservedAt: stamp}, recallTestNow)
	require.NoError(t, err)
	hits := []*memoryv1.RecallHit{{EntryId: "note"}}
	applyLearningEvidence(hits, []*journal.Entry{{Body: rootBody}, {Body: childBody}, {Id: "note", Body: noteBody}}, true, recallTestNow)
	require.Equal(t, int32(1), hits[0].Contradicted)
	require.Zero(t, hits[0].Supported)
	require.Equal(t, "stable", hits[0].ContextKey)
	require.Equal(t, "demo.run", hits[0].Operation)
	require.True(t, hits[0].GetEvidenceReliable())
}
