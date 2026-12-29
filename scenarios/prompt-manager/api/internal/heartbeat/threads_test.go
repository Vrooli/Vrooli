package heartbeat

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/owneridentity"
	"prompt-manager/internal/testsqlite"
	"prompt-manager/internal/threads"
)

type threadVerifier struct{}

func (threadVerifier) Validate(_ context.Context, token string) (owneridentity.Identity, error) {
	return owneridentity.Identity{Subject: token, Scopes: []string{"agent-manager:write"}, ExpiresAt: time.Now().Add(time.Hour)}, nil
}

func TestThreadIndexAndRunAccess(t *testing.T) {
	h, client, send := conversationFixture(t)
	h.runCallerValidator = threadVerifier{}
	db := testsqlite.Open(t)
	if _, err := db.Primary().Exec(threads.Schema()); err != nil {
		t.Fatal(err)
	}
	h.threads = threads.New(db)
	if w := send(conversationBody); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := send(conversationBody); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	client.WithCreateRunResponse(&Run{ID: "run-2", Status: "running"})
	if w := send(strings.Replace(conversationBody, "7acf8d90", "7acf8d91", 1)); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	header := http.Header{"Authorization": {"Bearer fixture-owner"}}
	list := func(header http.Header, team string) []threads.Thread {
		results, err := h.ListConversationThreads(context.Background(), header, "agent-1", team)
		if err != nil {
			t.Fatal(err)
		}
		return results
	}
	results := list(header, "team-1")
	if len(results) != 2 || results[0].RunID != "run-2" || results[1].RunID != "run-1" {
		t.Fatalf("threads: %+v", results)
	}
	other := http.Header{"Authorization": {"Bearer another"}}
	if len(list(other, "team-1")) != 0 || len(list(header, "")) != 0 {
		t.Fatal("crossed owner or team")
	}
	if _, err := h.ListConversationThreads(context.Background(), nil, "agent-1", "team-1"); !errors.Is(err, ErrThreadCaller) {
		t.Fatal(err)
	}
	for _, op := range []http.HandlerFunc{h.GetRun, h.GetRunEvents, h.ContinueRun} {
		w := httptest.NewRecorder()
		r := mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/", nil), map[string]string{"runId": "run-1"})
		r.Header = other
		op(w, r)
		if w.Code != 403 {
			t.Fatalf("foreign run status %d", w.Code)
		}
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(conversationBody))
	r.Header = other
	h.CreateRun(w, r)
	if w.Code != 409 || len(client.createRunCalls) != 3 {
		t.Fatal("request ID taken over", w.Code)
	}
}

func TestLocalConversationPreviewDoesNotGrantHistory(t *testing.T) {
	t.Setenv(owneridentity.CreateRunCallerEnforceEnv, "false")
	h, client, _ := conversationFixture(t)
	client.resolvedProfile = &AgentProfile{ProfileKey: "member.test.profile", RoleRef: "gardener", MaxTurns: 7}
	got, err := h.PreviewConversation(context.Background(), nil, "agent-1", "team-1")
	if err != nil || got.MaxTurns != 7 {
		t.Fatal(got, err)
	}
	if _, err := h.threadOwner(context.Background(), nil); err != ErrThreadCaller {
		t.Fatal("missing proof authorized history", err)
	}
	if len(client.createTaskCalls)+len(client.createRunCalls) != 0 {
		t.Fatal("preview dispatched work")
	}
}

func TestPreviewConversation(t *testing.T) {
	t.Setenv(owneridentity.CreateRunCallerEnforceEnv, "true")
	h, client, _ := conversationFixture(t)
	h.runCallerValidator = threadVerifier{}
	ctx := context.Background()
	header := http.Header{"Authorization": {"Bearer fixture-owner"}}
	if _, err := h.PreviewConversation(ctx, nil, "agent-1", "team-1"); err != ErrThreadCaller {
		t.Fatal(err)
	}
	for _, target := range [][2]string{{"missing", ""}, {"agent-1", "missing"}, {"", ""}} {
		if _, err := h.PreviewConversation(ctx, header, target[0], target[1]); err != ErrThreadMember {
			t.Fatal(target, err)
		}
	}
	if len(client.resolveProfileCalls) != 0 {
		t.Fatal("resolved profile before verifying caller and target")
	}
	client.resolvedProfile = &AgentProfile{ProfileKey: "member.test.profile", RoleRef: "gardener", MaxTurns: 7}
	got, err := h.PreviewConversation(ctx, header, "agent-1", "team-1")
	if err != nil || got != (ConversationPreview{ProfileKey: "member.test.profile", RoleRef: "gardener", MaxTurns: 7}) {
		t.Fatal(got, err)
	}
	if _, err := h.PreviewConversation(ctx, header, "agent-1", ""); err != errConversationProfile {
		t.Fatal("accepted mismatched owner profile", err)
	}
	client.resolvedProfile = nil
	key, err := DefaultProfileKeyForRuntimeMode("")
	if err != nil {
		t.Fatal(err)
	}
	got, err = h.PreviewConversation(ctx, header, "agent-1", "")
	if err != nil || got.ProfileKey != key {
		t.Fatal(got, err)
	}
	client.WithResolveProfileError(errors.New("private upstream details"))
	if _, err := h.PreviewConversation(ctx, header, "agent-1", "team-1"); err != errConversationProfile {
		t.Fatal(err)
	}
	if len(client.createTaskCalls)+len(client.createRunCalls) != 0 {
		t.Fatal("preview dispatched work")
	}
}

func TestConversationReviewedProfileDrift(t *testing.T) {
	h, client, send := conversationFixture(t)
	h.runCallerValidator = threadVerifier{}
	db := testsqlite.Open(t)
	if _, err := db.Primary().Exec(threads.Schema()); err != nil {
		t.Fatal(err)
	}
	h.threads = threads.New(db)
	body := strings.Replace(conversationBody, `"message":`, `"reviewed_profile_key":"previous","message":`, 1)
	if w := send(body); w.Code != http.StatusConflict {
		t.Fatal(w.Code, w.Body.String())
	}
	var count int
	if err := db.Primary().QueryRow("SELECT count(*) FROM conversation_threads").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count+len(client.createTaskCalls)+len(client.createRunCalls) != 0 {
		t.Fatal("stale review wrote conversation state")
	}
	if w := send(strings.Replace(body, "previous", "member.test.profile", 1)); w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestConversationReviewedProfileSnapshotDrift(t *testing.T) {
	_, client, send := conversationFixture(t)
	client.resolvedProfile = &AgentProfile{ProfileKey: "member.test.profile", RoleRef: "gardener", MaxTurns: 7, Revision: "rev-1"}
	snapshot := `{"profileKey":"member.test.profile","roleRef":"gardener","maxTurns":7}`
	encoded, _ := json.Marshal(snapshot)
	body := strings.Replace(conversationBody, `"message":`, `"reviewed_profile_snapshot":`+string(encoded)+`,"message":`, 1)
	client.resolvedProfile.MaxTurns = 8
	if w := send(body); w.Code != http.StatusConflict {
		t.Fatal(w.Code, w.Body.String())
	}
	client.resolvedProfile.MaxTurns = 7
	client.resolvedProfile.RoleRef = "other"
	if w := send(body); w.Code != http.StatusConflict {
		t.Fatal(w.Code, w.Body.String())
	}
	if len(client.createTaskCalls)+len(client.createRunCalls) != 0 {
		t.Fatal("stale review dispatched or wrote a task")
	}
	client.resolvedProfile.RoleRef = "gardener"
	if w := send(body); w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String())
	}
}

// A reviewed revision is carried to owner admission, which checks it atomically
// with run creation even if the profile changes after this preview read.
func TestConversationForwardsReviewedProfileRevision(t *testing.T) {
	_, client, send := conversationFixture(t)
	client.resolvedProfile = &AgentProfile{ProfileKey: "member.test.profile", RoleRef: "gardener", MaxTurns: 7, Revision: "rev-1"}
	snapshot := `{"profileKey":"member.test.profile","roleRef":"gardener","maxTurns":7,"profileRevision":"rev-1"}`
	encoded, _ := json.Marshal(snapshot)
	body := strings.Replace(conversationBody, `"message":`, `"reviewed_profile_snapshot":`+string(encoded)+`,"message":`, 1)
	client.resolvedProfile.Revision = "rev-2"
	if w := send(body); w.Code != http.StatusConflict {
		t.Fatal(w.Code, w.Body.String())
	}
	if len(client.createTaskCalls)+len(client.createRunCalls) != 0 {
		t.Fatal("stale revision wrote conversation state")
	}
	client.resolvedProfile.Revision = "rev-1"
	client.WithCreateRunError(&AgentManagerHTTPError{Code: "failed_precondition", StatusCode: http.StatusConflict, Message: "profile changed"})
	if w := send(body); w.Code != http.StatusConflict {
		t.Fatal(w.Code, w.Body.String())
	}
	client.WithCreateRunError(nil)
	client.createRunCalls = nil
	if w := send(body); w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body.String())
	}
	if len(client.createRunCalls) != 1 || client.createRunCalls[0].ExpectedProfileRevision != "rev-1" {
		t.Fatalf("reviewed revision not forwarded: %+v", client.createRunCalls)
	}
}
