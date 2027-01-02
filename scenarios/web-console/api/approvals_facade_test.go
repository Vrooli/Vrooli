package main

import (
	"context"
	"encoding/json"
	"fmt"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"

	conv "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations"
	convconnect "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/conversations/conversations_v1connect"
)

// fakeHub is a stand-in notification-hub ConversationsService. It records the
// identity headers the facade forwarded and returns canned asks.
type fakeHub struct {
	convconnect.UnimplementedConversationsServiceHandler
	gotAuth     string
	gotAccess   string
	gotAnswer   *conv.AnswerRequest
	gotRevision string
	answerErr   error
	openOnly    bool
}

func (h *fakeHub) ListAsks(_ context.Context, req *connect.Request[conv.ListAsksRequest]) (*connect.Response[conv.ListAsksResponse], error) {
	h.gotAuth = req.Header().Get("Authorization")
	h.gotAccess = req.Header().Get("Cf-Access-Jwt-Assertion")
	h.openOnly = req.Msg.GetOpenOnly()
	return connect.NewResponse(&conv.ListAsksResponse{Asks: []*conv.Ask{{
		Correlation: map[string]string{"project_name": "Archive", "web_console_session_id": "s1", "session_id": "unrelated-private-id"},
		Id:          "ask-1", Title: "Production release", Question: "Promote release?", Source: "deployment-manager",
		SourceEventType: "deployment-manager.release.decision_requested.v1",
		BigPicture:      "Purpose and outcome", TechnicalDetails: "Evidence and limits",
		Reversible: false, State: "pending", Recommended: "promote",
		Options: []*conv.AskOption{{Key: "promote", Label: "Promote"}, {Key: "reject", Label: "Reject"}},
	}}}), nil
}

func (h *fakeHub) GetAsk(_ context.Context, req *connect.Request[conv.GetAskRequest]) (*connect.Response[conv.GetAskResponse], error) {
	return connect.NewResponse(&conv.GetAskResponse{Ask: &conv.Ask{
		Id: req.Msg.GetAskId(), Question: "Grant scope?", Source: "agent-manager",
		BigPicture: "Why this run needs scope", TechnicalDetails: "The exact operation and target",
		SourceEventType: "agent-manager.authorization.decision_requested.v1", State: "answered", Answer: "deny",
	}}), nil
}

func (h *fakeHub) Answer(_ context.Context, req *connect.Request[conv.AnswerRequest]) (*connect.Response[conv.AnswerResponse], error) {
	h.gotAuth = req.Header().Get("Authorization")
	h.gotAccess = req.Header().Get("Cf-Access-Jwt-Assertion")
	h.gotAnswer = req.Msg
	h.gotRevision = req.Header().Get("Hub-Answer-Revision")
	if h.answerErr != nil {
		return nil, h.answerErr
	}
	return connect.NewResponse(&conv.AnswerResponse{AskId: req.Msg.GetAskId(), Answer: req.Msg.GetAnswer(), AnsweredAt: "2026-10-16T00:00:00Z"}), nil
}

func newFakeHubServer(t *testing.T, hub *fakeHub) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	path, handler := convconnect.NewConversationsServiceHandler(hub)
	mux.Handle(path, handler)
	return httptest.NewServer(mux)
}

func TestApprovalsFacadeListTranslatesConnect(t *testing.T) {
	hub := &fakeHub{}
	server := newFakeHubServer(t, hub)
	defer server.Close()
	facade := newApprovalsFacade(func(context.Context) (string, error) { return server.URL, nil })

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/approvals", nil)
	facade.handleList(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
	}
	if !hub.openOnly {
		t.Fatal("list should default to open_only=true")
	}
	var body struct {
		Approvals []approvalView `json:"approvals"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Approvals) != 1 || body.Approvals[0].Title != "Production release" || body.Approvals[0].ID != "ask-1" || body.Approvals[0].Source != "deployment-manager" {
		t.Fatalf("unexpected approvals: %+v", body.Approvals)
	}
	if body.Approvals[0].ProjectName != "Archive" || body.Approvals[0].WebConsoleSessionID != "s1" || strings.Contains(rec.Body.String(), "unrelated-private-id") {
		t.Fatal("expected only project and console identity")
	}
	if body.Approvals[0].BigPicture != "Purpose and outcome" || body.Approvals[0].TechnicalDetails != "Evidence and limits" {
		t.Fatalf("decision context was not projected: %+v", body.Approvals[0])
	}
}

func TestApprovalsFacadeAnswerForwardsIdentityAndAnswer(t *testing.T) {
	hub := &fakeHub{}
	server := newFakeHubServer(t, hub)
	defer server.Close()
	facade := newApprovalsFacade(func(context.Context) (string, error) { return server.URL, nil })

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/approvals/answer", strings.NewReader(`{"ask_id":"ask-1","answer":"promote","note":"ship it","revision":7}`))
	req.Header.Set("Authorization", "Bearer owner-token")
	req.Header.Set("Cf-Access-Jwt-Assertion", "eyJhbGciOiJSUzI1NiJ9.payload.sig")
	facade.handleAnswer(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
	}
	if hub.gotRevision != "7" {
		t.Fatalf("revision %q", hub.gotRevision)
	}
	if hub.gotAnswer.GetAskId() != "ask-1" || hub.gotAnswer.GetAnswer() != "promote" || hub.gotAnswer.GetNote() != "ship it" {
		t.Fatalf("answer not forwarded: %+v", hub.gotAnswer)
	}
	// Load-bearing: the OUTBOUND Connect call to the hub carried the operator
	// bearer AND the Cloudflare Access assertion, so the hub attributes the
	// answer to the verified human (Phase 7). This is the whole reason the
	// facade speaks Connect server-side instead of the UI talking to the hub.
	if hub.gotAuth != "Bearer owner-token" {
		t.Fatalf("Authorization not forwarded to hub: %q", hub.gotAuth)
	}
	if hub.gotAccess != "eyJhbGciOiJSUzI1NiJ9.payload.sig" {
		t.Fatalf("Cf-Access-Jwt-Assertion not forwarded to hub: %q", hub.gotAccess)
	}
}

func TestApprovalsFacadeChangedDecisionRemainsOpen(t *testing.T) {
	changed := connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("changed"))
	changed.Meta().Set("Hub-Error-Reason", "ask_changed")
	hub := &fakeHub{answerErr: changed}
	server := newFakeHubServer(t, hub)
	defer server.Close()
	facade := newApprovalsFacade(func(context.Context) (string, error) { return server.URL, nil })
	rec := httptest.NewRecorder()
	facade.handleAnswer(rec, httptest.NewRequest(http.MethodPost, "/api/v1/approvals/answer", strings.NewReader(`{"ask_id":"ask-1","answer":"yes","revision":0}`)))
	if hub.gotRevision != "0" || rec.Code != 409 || !strings.Contains(rec.Body.String(), "approval_changed") {
		t.Fatalf("revision %q: %d %s", hub.gotRevision, rec.Code, rec.Body.String())
	}
}

func TestApprovalsFacadeGetByID(t *testing.T) {
	hub := &fakeHub{}
	server := newFakeHubServer(t, hub)
	defer server.Close()
	facade := newApprovalsFacade(func(context.Context) (string, error) { return server.URL, nil })

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/approvals/ask-9", nil)
	req = mux.SetURLVars(req, map[string]string{"id": "ask-9"})
	facade.handleGet(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
	}
	var body struct {
		Approval approvalView `json:"approval"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Approval.ID != "ask-9" || body.Approval.Source != "agent-manager" {
		t.Fatalf("unexpected approval: %+v", body.Approval)
	}
	if body.Approval.BigPicture != "Why this run needs scope" || body.Approval.TechnicalDetails != "The exact operation and target" {
		t.Fatalf("decision context was not projected: %+v", body.Approval)
	}
}

func TestApprovalsFacadeAnswerRejectsEmptyBody(t *testing.T) {
	facade := newApprovalsFacade(func(context.Context) (string, error) { return "http://127.0.0.1:1", nil })
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/approvals/answer", strings.NewReader(`{}`))
	facade.handleAnswer(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty answer, got %d", rec.Code)
	}
}

func TestApprovalsFacadeHubUnresolvedReturns503(t *testing.T) {
	facade := newApprovalsFacade(func(context.Context) (string, error) { return "", errInvalidInt })
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/approvals", nil)
	facade.handleList(rec, req)
	var body struct {
		Code     string `json:"code"`
		Category string `json:"category"`
		Retry    bool   `json:"retry"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error envelope: %v", err)
	}
	if rec.Code != http.StatusServiceUnavailable || body.Code != "notifications_unavailable" || body.Category != "dependency" || !body.Retry {
		t.Fatalf("status=%d envelope=%+v", rec.Code, body)
	}
}

// TestApprovalsInboxDoesNotImportAgentManager is the Go-side decoupling
// assertion. The approvals facade reaches human-approval asks ONLY through
// notification-hub's ConversationsService; it must never import an
// agent-manager client, even though agent-manager raises some of those asks.
// A regression that wired the inbox to agent-manager would import an
// agent-manager Go package somewhere in this module and fail here. (The UI-side
// counterpart is api/__tests__/approvals.decoupling.test.ts.)
func TestApprovalsInboxDoesNotImportAgentManager(t *testing.T) {
	files, err := agentManagerImportFiles(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		t.Errorf("%s imports an agent-manager package — the approvals inbox must facade notification-hub only", file)
	}
}

func TestApprovalsInboxImportGateRejectsSyntheticAgentManagerImport(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "facade.go")
	if err := os.WriteFile(source, []byte("package facade\nimport _ \"agent-manager/internal/handlers\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	files, err := agentManagerImportFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || filepath.Base(files[0]) != "facade.go" {
		t.Fatalf("deliberate Agent Manager import was not rejected by the build gate: %v", files)
	}
}

func agentManagerImportFiles(root string) ([]string, error) {
	forbidden := regexp.MustCompile(`agent-manager`)
	files, err := walkModuleGoFiles(root)
	if err != nil {
		return nil, err
	}
	var violations []string
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		fset := token.NewFileSet()
		parsed, parseErr := parser.ParseFile(fset, file, data, parser.ImportsOnly)
		if parseErr != nil {
			return nil, fmt.Errorf("parse %s: %w", file, parseErr)
		}
		for _, imp := range parsed.Imports {
			path, uqErr := strconv.Unquote(imp.Path.Value)
			if uqErr != nil {
				continue
			}
			if forbidden.MatchString(path) {
				violations = append(violations, file)
			}
		}
	}
	return violations, nil
}

func TestApprovalPacketSummary(t *testing.T) {
	ask := &conv.Ask{RevisionCount: 3, Questions: []*conv.AskQuestion{{}}, Attachments: []*conv.AskAttachment{{Role: conv.AskAttachment_ROLE_EVIDENCE, SourcePath: "/private/file"}}}
	if askToView(ask).HasExplainer {
		t.Fatal("ordinary evidence isn't a document")
	}
	ask.Attachments[0].Role = conv.AskAttachment_ROLE_EXPLAINER
	view := askToView(ask)
	if !view.HasExplainer || view.Revision != 3 || view.QuestionCount != 1 {
		t.Fatalf("lost packet metadata: %+v", view)
	}
	body, err := json.Marshal(view)
	if err != nil || strings.Contains(string(body), "/private") {
		t.Fatalf("unsafe packet summary: %s %v", body, err)
	}
	if !askToView(&conv.Ask{TemplateName: "review"}).HasExplainer {
		t.Fatal("missing kit template")
	}
}

func TestApprovalsUnavailableNeverReplaysAnswer(t *testing.T) {
	facade := newApprovalsFacade(func(context.Context) (string, error) { return "", errInvalidInt })
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/approvals/answer", strings.NewReader(`{"ask_id":"ask-1","answer":"reject"}`))
	facade.handleAnswer(rec, req)
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("X-Web-Console-Retry") != "false" {
		t.Fatalf("unsafe mutation retry: %d %v", rec.Code, rec.Header())
	}
}
