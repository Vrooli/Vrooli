package channelmanager

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/browserdeclaration"

	assetstudio "channel-manager/integrations/assetstudio"
	contentdesk "channel-manager/integrations/contentdesk"
	core "channel-manager/internal/channelmanager"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	channelmanagerv1 "github.com/vrooli/vrooli/packages/proto/gen/go/channel-manager/v1/channelmanager"
	channelmanagerconnect "github.com/vrooli/vrooli/packages/proto/gen/go/channel-manager/v1/channelmanager/channelmanager_v1connect"
	_ "modernc.org/sqlite"
)

func testFormats() []core.Format {
	return []core.Format{{Kind: "test", MIMETypes: []string{"application/test"}, MaxBytes: 1, MaxDurationSecs: 1, MinWidth: 1, MinHeight: 1, MaxWidth: 1, MaxHeight: 1}}
}

type deliveryStub struct {
	release contentdesk.ReleaseOutcome
	metric  contentdesk.MetricSample
	err     error
}

type browserStub struct {
	id  string
	err error
}

type assetResolverStub struct {
	reference assetstudio.Reference
	err       error
	calls     []string
}

func (s *assetResolverStub) ResolveReleasedAsset(_ context.Context, assetID string) (assetstudio.Reference, error) {
	s.calls = append(s.calls, assetID)
	return s.reference, s.err
}

func (b browserStub) Dispatch(context.Context, string, string, string) (string, []string, error) {
	return b.id, nil, b.err
}

type inspectingBrowserStub struct {
	browserStub
	review core.BrowserExecution
	err    error
}

func (b inspectingBrowserStub) Inspect(_ context.Context, executionID string) (core.BrowserExecution, error) {
	if b.review.ExecutionID == "" {
		b.review.ExecutionID = executionID
	}
	return b.review, b.err
}

func (d *deliveryStub) DeliverRelease(_ context.Context, outcome contentdesk.ReleaseOutcome) error {
	d.release = outcome
	return d.err
}

func (d *deliveryStub) DeliverMetric(_ context.Context, sample contentdesk.MetricSample) error {
	d.metric = sample
	return d.err
}

// [REQ:CHANMGR-P0-013] [REQ:CHANMGR-P0-014] Content Desk's typed seam
// returns fail-closed eligibility and a replay-safe release receipt.
func TestEligibilityAndReleaseOverConnect(t *testing.T) {
	h := privateInstallation(t)
	request := h.draft("linkedin", h.activate("linkedin", ""))
	result, err := h.client.GetEligibility(t.Context(), connect.NewRequest(&channelmanagerv1.GetEligibilityRequest{IdentityId: "publisher", Lane: "launch", Destination: "other-org"}))
	require.NoError(t, err)
	require.Equal(t, "publisher_mismatch", result.Msg.Reason)
	_, err = h.client.SubmitRelease(t.Context(), connect.NewRequest(request))
	require.Error(t, err)
	request.DraftRevisionId = ""
	_, err = h.client.SubmitReleaseV2(t.Context(), connect.NewRequest(request))
	require.Error(t, err)
	request.DraftRevisionId = "rev-1"
	first, err := h.client.SubmitReleaseV2(t.Context(), connect.NewRequest(request))
	require.NoError(t, err)
	require.Equal(t, h.now.Now(), h.state().Releases[request.IdempotencyKey].CreatedAt)
	again, err := h.client.SubmitReleaseV2(t.Context(), connect.NewRequest(request))
	require.NoError(t, err)
	require.Equal(t, first.Msg.Receipt.Id, again.Msg.Receipt.Id)
	request.DraftRevisionId = "changed"
	_, err = h.client.SubmitReleaseV2(t.Context(), connect.NewRequest(request))
	require.Error(t, err)
}

// [REQ:CHANMGR-P1-003] A byte replacement without an ID change cannot pass.
func TestSubmitReleaseFailsClosedWhenAssetVerificationCannotBeProven(t *testing.T) {
	h := privateInstallation(t)
	request := h.frame()
	original := h.assets.reference
	h.assets.reference.ContentSHA256 = strings.Repeat("1", 64)
	_, err := h.client.SubmitReleaseV2(t.Context(), connect.NewRequest(request))
	require.Error(t, err)
	require.Empty(t, h.state().Releases)
	h.assets.reference = original
	response, err := h.client.SubmitReleaseV2(t.Context(), connect.NewRequest(request))
	require.NoError(t, err)
	require.NotEmpty(t, response.Msg.Receipt.ActionId)
	require.Len(t, h.assets.calls, 2)
}

// [REQ:CHANMGR-P0-001] [REQ:CHANMGR-P0-015] [REQ:CHANMGR-P0-016] The
// operator transport creates an identity, exposes queued work, accepts manual
// completion evidence, and persists the resulting overview state.
func TestManualWorkflowOverHTTP(t *testing.T) {
	service, err := core.New([]core.Platform{{ID: "x", DailyCeiling: 3, ActionKinds: []string{"engage", "publish"}, Formats: testFormats()}}, []core.Program{{ID: "warm", PlatformID: "x", Preconditions: []string{"region"}, Phases: []core.Phase{{ID: "p", Allowed: []string{"engage"}}}, Provenance: core.Provenance{SourceKind: "operator", Confidence: "speculative", CapturedAt: "today", RevisitTrigger: "five runs", Sources: []string{"manual"}}}})
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:handler?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(core.Schema()); err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	Module(service, core.NewStore(db)).Mount(router)
	call := func(method, path string, body any) *httptest.ResponseRecorder {
		b, _ := json.Marshal(body)
		r := httptest.NewRequest(method, path, bytes.NewReader(b))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	identity := map[string]any{"id": "x-1", "platform_id": "x", "purpose": "brand", "environment_ref": "device", "credential_ref": "authority://channel/x"}
	if got := call(http.MethodPost, "/api/v1/channel-manager/identities", identity).Code; got != http.StatusCreated {
		t.Fatalf("create=%d", got)
	}
	if got := call(http.MethodPost, "/api/v1/channel-manager/identities/x-1/start", map[string]string{"program_id": "warm"}).Code; got != http.StatusConflict {
		t.Fatalf("start=%d", got)
	}
	action := call(http.MethodPost, "/api/v1/channel-manager/actions", map[string]any{"identity_id": "x-1", "kind": "engage", "seed": 4})
	if action.Code != http.StatusCreated {
		t.Fatalf("enqueue=%d: %s", action.Code, action.Body.String())
	}
	var result core.Action
	_ = json.Unmarshal(action.Body.Bytes(), &result)
	if got := call(http.MethodPost, "/api/v1/channel-manager/actions/"+result.ID+"/complete", map[string]string{"evidence": "https://proof"}).Code; got != http.StatusOK {
		t.Fatalf("complete=%d", got)
	}
	observation := call(http.MethodPost, "/api/v1/channel-manager/identities/x-1/observations", map[string]any{"metric": "reach", "value": 120})
	if observation.Code != http.StatusCreated {
		t.Fatalf("observation=%d: %s", observation.Code, observation.Body.String())
	}
	overview := call(http.MethodGet, "/api/v1/channel-manager/overview", nil)
	if overview.Code != http.StatusOK || !strings.Contains(overview.Body.String(), "x-1") {
		t.Fatalf("overview=%d %s", overview.Code, overview.Body.String())
	}
}

func TestIdentityMetadataUpdateAndRetirementOverHTTP(t *testing.T) {
	service, err := core.New([]core.Platform{{ID: "x", DailyCeiling: 2, ActionKinds: []string{"engage"}, Formats: testFormats()}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = service.CreateIdentity(core.Identity{ID: "identity", PlatformID: "x", Purpose: "brand", EnvironmentRef: "env", CredentialRef: "authority://identity", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:identity-lifecycle?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(core.Schema()); err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	router.Use(browserOperatorFixture)
	Module(service, core.NewStore(db)).Mount(router)
	call := func(method, path string, body any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		request := httptest.NewRequest(method, path, bytes.NewReader(raw))
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		return response
	}
	update := call(http.MethodPut, "/api/v1/channel-manager/identities/identity", map[string]any{"handle": "@brand", "display_label": "Brand account", "purpose": "brand", "environment_ref": "env", "lifecycle": "active"})
	require.NoError(t, core.NewStore(db).Load(t.Context(), service))
	if update.Code != http.StatusOK || service.Identities["identity"].DisplayLabel != "Brand account" || service.Identities["identity"].CredentialRef != "authority://identity" {
		t.Fatalf("update=%d identity=%+v", update.Code, service.Identities["identity"])
	}
	retire := call(http.MethodPost, "/api/v1/channel-manager/identities/identity/retire", map[string]any{})
	require.NoError(t, core.NewStore(db).Load(t.Context(), service))
	if retire.Code != http.StatusOK || service.Identities["identity"].Status != "retired" {
		t.Fatalf("retire=%d identity=%+v", retire.Code, service.Identities["identity"])
	}
}

func TestConnectOverviewDoesNotExposeCredentialReference(t *testing.T) {
	service, err := core.New([]core.Platform{{ID: "x", DailyCeiling: 2, ActionKinds: []string{"engage"}, Formats: testFormats()}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = service.CreateIdentity(core.Identity{ID: "identity", PlatformID: "x", Purpose: "brand", EnvironmentRef: "env", CredentialRef: "authority://private/path", Status: "active", DisplayLabel: "Safe label"}); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:identity-overview?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(core.Schema()); err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	Module(service, core.NewStore(db)).Mount(router)
	server := httptest.NewServer(router)
	defer server.Close()
	response, err := channelmanagerconnect.NewChannelManagerServiceClient(http.DefaultClient, server.URL).GetOverview(t.Context(), connect.NewRequest(&channelmanagerv1.GetOverviewRequest{}))
	if err != nil || len(response.Msg.Identities) != 1 {
		t.Fatalf("overview=%v err=%v", response, err)
	}
	if got := response.Msg.Identities[0]; got.CredentialRef != "" || got.DisplayLabel != "Safe label" {
		t.Fatalf("identity=%+v", got)
	}
}

func TestGetManualHandoffRecordsIsDraftScopedAndOmitsAccountState(t *testing.T) {
	service, err := core.New([]core.Platform{{ID: "x", DailyCeiling: 10, ActionKinds: []string{"publish"}, Formats: testFormats()}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = service.CreateIdentity(core.Identity{ID: "identity-private", PlatformID: "x", Purpose: "personal", EnvironmentRef: "env-private", CredentialRef: "credential-private", LaneGrants: []string{"main"}, Status: "active"}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	receipt, err := service.Release("identity-private", "main", "draft-mp1", "release-mp1", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.CompleteRelease(receipt.ActionID, "post-mp1", "https://example.test/mp1", "not_requested", "", now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err = service.RecordMetric(receipt.ID, "sample-mp1", "impressions", 0, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	other, err := service.Release("identity-private", "main", "draft-unrelated", "release-unrelated", now.Add(2*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.CompleteRelease(other.ActionID, "post-other", "https://example.test/other", "not_requested", "", now.Add(2*time.Hour+time.Minute)); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:manual-handoff-scoped?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(core.Schema()); err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	Module(service, core.NewStore(db)).Mount(router)
	server := httptest.NewServer(router)
	defer server.Close()
	client := channelmanagerconnect.NewChannelManagerServiceClient(http.DefaultClient, server.URL)
	response, err := client.GetManualHandoffRecords(t.Context(), connect.NewRequest(&channelmanagerv1.GetManualHandoffRecordsRequest{DraftIds: []string{"draft-mp1"}}))
	if err != nil || len(response.Msg.Releases) != 1 || response.Msg.Releases[0].DraftId != "draft-mp1" || len(response.Msg.MetricSamples) != 1 || response.Msg.MetricSamples[0].Value != 0 {
		t.Fatalf("scoped response=%v err=%v", response, err)
	}
	encoded, err := json.Marshal(response.Msg)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "identity-private") || strings.Contains(string(encoded), "credential-private") || strings.Contains(string(encoded), "draft-unrelated") {
		t.Fatalf("scoped response leaked account or unrelated draft state: %s", encoded)
	}
	if _, err = client.GetManualHandoffRecords(t.Context(), connect.NewRequest(&channelmanagerv1.GetManualHandoffRecordsRequest{})); err == nil {
		t.Fatal("empty scope must not return global account records")
	}
}

func TestRESTOverviewDoesNotExposeCredentialReference(t *testing.T) {
	service, err := core.New([]core.Platform{{ID: "x", DailyCeiling: 2, ActionKinds: []string{"engage"}, Formats: testFormats()}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = service.CreateIdentity(core.Identity{ID: "identity", PlatformID: "x", Purpose: "brand", EnvironmentRef: "env", CredentialRef: "authority://private/path", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:identity-rest-overview?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(core.Schema()); err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	Module(service, core.NewStore(db)).Mount(router)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/channel-manager/overview", nil))
	if response.Code != http.StatusOK || strings.Contains(response.Body.String(), "authority://private/path") {
		t.Fatalf("overview=%d %s", response.Code, response.Body.String())
	}
}

// [REQ:CHANMGR-P0-013] [REQ:CHANMGR-P0-014] Eligibility never fails open and
// release retries return the original record rather than creating another one.
func TestLegacyHTTPAdmissionCannotCreateOrCompletePublication(t *testing.T) {
	service, err := core.New([]core.Platform{{ID: "x", DailyCeiling: 3, ActionKinds: []string{"publish"}, Formats: testFormats()}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = service.CreateIdentity(core.Identity{ID: "active", PlatformID: "x", Purpose: "brand", EnvironmentRef: "env", LaneGrants: []string{"main"}, Status: "active"}); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:release?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(core.Schema()); err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	Module(service, core.NewStore(db)).Mount(router)
	call := func(method, path string, body any) *httptest.ResponseRecorder {
		b, _ := json.Marshal(body)
		r := httptest.NewRequest(method, path, bytes.NewReader(b))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	unknown := call(http.MethodGet, "/api/v1/channel-manager/identities/missing/eligibility?lane=main", nil)
	if unknown.Code != http.StatusOK || !strings.Contains(unknown.Body.String(), "unknown") {
		t.Fatalf("unknown eligibility=%s", unknown.Body.String())
	}
	first := call(http.MethodPost, "/api/v1/channel-manager/releases", map[string]string{"identity_id": "active", "lane": "main", "draft_id": "draft-1", "idempotency_key": "release-1"})
	require.Equal(t, http.StatusNotFound, first.Code)
	require.Equal(t, http.StatusConflict, call(http.MethodPost, "/api/v1/channel-manager/actions", map[string]string{"identity_id": "active", "kind": "publish"}).Code)
	require.Equal(t, http.StatusNotFound, call(http.MethodPost, "/api/v1/channel-manager/actions/act-1/complete-release", map[string]string{}).Code)
	require.Empty(t, service.Releases)
}

// [REQ:CHANMGR-P1-009] The operator transport returns a descriptor-derived
// preview and reports an invisible required disclosure as blocking.
func TestReleasePreviewOverHTTP(t *testing.T) {
	service, err := core.New([]core.Platform{{ID: "x", DailyCeiling: 1, CaptionLimit: 3, ActionKinds: []string{"publish"}, DisclosureRequired: true, Formats: testFormats()}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:preview?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(core.Schema()); err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	Module(service, core.NewStore(db)).Mount(router)
	body, _ := json.Marshal(map[string]any{"platform_id": "x", "caption": "hello", "format_kind": "test", "media_width": 1, "media_height": 1, "disclosure_visible": false})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/channel-manager/releases/preview", bytes.NewReader(body))
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "required disclosure") || !strings.Contains(w.Body.String(), "hel") {
		t.Fatalf("preview=%d %s", w.Code, w.Body.String())
	}
}

// [REQ:CHANMGR-P1-001] The generated operator contract persists one opaque
// profile reference, then dispatches only a durable due action to Device Control.
func browserOperatorFixture(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := identity.WithPrincipal(r.Context(), identity.Principal{Kind: identity.ActorHuman, Subject: "operator", Verified: true, Source: identity.SourceScenarioAuthenticator})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func TestBrowserAuthorityRequiredOnBothTransports(t *testing.T) {
	h := &api{}
	for _, p := range []identity.Principal{
		{},
		{Kind: identity.ActorAgent, Subject: "agent", Verified: true},
		{Kind: identity.ActorHuman, Subject: "human", Source: identity.SourceUIFailOpen, Verified: true},
		{Kind: identity.ActorHuman, Subject: "human", Source: identity.SourceScenarioAuthenticator, Verified: true, ExpiresAt: time.Now().Add(-time.Hour)},
	} {
		ctx := identity.WithPrincipal(t.Context(), p)
		if _, err := h.AssignAutomation(ctx, connect.NewRequest(&channelmanagerv1.AssignAutomationRequest{})); connect.CodeOf(err) != connect.CodePermissionDenied {
			t.Fatalf("assignment: %v", err)
		}
		if _, err := h.DispatchBrowserAction(ctx, connect.NewRequest(&channelmanagerv1.DispatchBrowserActionRequest{})); connect.CodeOf(err) != connect.CodePermissionDenied {
			t.Fatalf("dispatch: %v", err)
		}
		if _, err := h.GetBrowserExecutionReview(ctx, connect.NewRequest(&channelmanagerv1.GetBrowserExecutionReviewRequest{})); connect.CodeOf(err) != connect.CodePermissionDenied {
			t.Fatalf("review: %v", err)
		}
		for _, handle := range []http.HandlerFunc{h.assignAutomation, h.dispatchBrowser, h.createIdentity, h.updateIdentity} {
			req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/", strings.NewReader(`{"automation_mode":"operator-gated"}`))
			res := httptest.NewRecorder()
			handle(res, req)
			if res.Code != http.StatusForbidden {
				t.Fatalf("unguarded endpoint returned %d", res.Code)
			}
		}
	}
}

func TestBrowserAutomationOverConnect(t *testing.T) {
	service, err := core.New([]core.Platform{{ID: "x", DailyCeiling: 3, ActionKinds: []string{"engage"}, Formats: testFormats()}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	service.SetBrowserProfileDeclarations(map[string]browserdeclaration.Profile{"operator-account": {Key: "operator-account", WorkflowRef: "declared-workflow"}})
	if err = service.CreateIdentity(core.Identity{ID: "active", PlatformID: "x", Purpose: "brand", EnvironmentRef: "env", LaneGrants: []string{"main"}, Status: "active", D009AcceptanceRef: "D-009/synthetic", AutomationMode: "operator-gated"}); err != nil {
		t.Fatal(err)
	}
	action, err := service.Enqueue("active", "engage", time.Now().UTC(), 1, "browser-action")
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:browser-connect?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(core.Schema()); err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	moduleWithDependencies(service, core.NewStore(db), nil, browserStub{id: "browser-execution-1"}).Mount(router)
	server := httptest.NewServer(browserOperatorFixture(router))
	defer server.Close()
	client := channelmanagerconnect.NewChannelManagerServiceClient(http.DefaultClient, server.URL)
	if _, err = client.AssignAutomation(t.Context(), connect.NewRequest(&channelmanagerv1.AssignAutomationRequest{IdentityId: "active", ConsumerProfileKey: "operator-account", SessionProfileRef: "profile-active", WorkflowRef: "workflow-active@1", EnabledActionKinds: []string{"engage"}, OperatorNote: "synthetic acceptance"})); err != nil {
		t.Fatal(err)
	}
	dispatch, err := client.DispatchBrowserAction(t.Context(), connect.NewRequest(&channelmanagerv1.DispatchBrowserActionRequest{ActionId: action.ID}))
	if err != nil || dispatch.Msg.ExecutionId != "browser-execution-1" {
		t.Fatalf("dispatch=%v err=%v", dispatch, err)
	}
}

// [REQ:CHANMGR-P1-001] browser review uses the generic execution/evidence
// boundary and cannot promote browser completion into platform completion.
func TestBrowserExecutionReviewOverHTTP(t *testing.T) {
	service, err := core.New([]core.Platform{{ID: "x", DailyCeiling: 3, ActionKinds: []string{"engage"}, Formats: testFormats()}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	service.SetBrowserProfileDeclarations(map[string]browserdeclaration.Profile{"operator-account": {Key: "operator-account", WorkflowRef: "declared-workflow"}})
	if err = service.CreateIdentity(core.Identity{ID: "active", PlatformID: "x", Purpose: "brand", EnvironmentRef: "env", Status: "active", D009AcceptanceRef: "D-009/synthetic", AutomationMode: "operator-gated"}); err != nil {
		t.Fatal(err)
	}
	if err = service.AssignAutomation("active", "operator-account", "profile-active", "workflow-active@1", []string{"engage"}, "synthetic acceptance"); err != nil {
		t.Fatal(err)
	}
	action, err := service.Enqueue("active", "engage", time.Now().UTC(), 1, "browser-review")
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:browser-review?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(core.Schema()); err != nil {
		t.Fatal(err)
	}
	browser := inspectingBrowserStub{browserStub: browserStub{id: "browser-execution-review"}, review: core.BrowserExecution{Status: "execution_status_completed", ArtifactRefs: []string{"artifact-safe"}}}
	router := mux.NewRouter()
	moduleWithDependencies(service, core.NewStore(db), nil, browser).Mount(router)
	if _, err = service.BeginBrowser(action.ID); err != nil {
		t.Fatal(err)
	}
	if err = service.RecordBrowserExecution(action.ID, browser.id, nil); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(browserOperatorFixture(router))
	defer server.Close()
	client := channelmanagerconnect.NewChannelManagerServiceClient(http.DefaultClient, server.URL)
	review, err := client.GetBrowserExecutionReview(t.Context(), connect.NewRequest(&channelmanagerv1.GetBrowserExecutionReviewRequest{ActionId: action.ID}))
	if err != nil || review.Msg.GetStatus() != "execution_status_completed" || len(review.Msg.GetArtifactRefs()) != 1 {
		t.Fatalf("review=%v err=%v", review, err)
	}
	if action.Status == core.Succeeded {
		t.Fatal("browser review must not mark a platform action complete")
	}
}

// [REQ:CHANMGR-P1-007]
func TestDeliveryAcknowledgesDurableReleaseAndMetric(t *testing.T) {
	service, err := core.New([]core.Platform{{ID: "x", DailyCeiling: 3, ActionKinds: []string{"publish"}, Formats: testFormats()}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = service.CreateIdentity(core.Identity{ID: "active", PlatformID: "x", Purpose: "brand", EnvironmentRef: "env", LaneGrants: []string{"main"}, Status: "active"}); err != nil {
		t.Fatal(err)
	}
	receipt, err := service.Release("active", "main", "draft-delivery", "delivery-key", time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.CompleteRelease(receipt.ActionID, "post-delivery", "https://example.test/post-delivery", "succeeded", "", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if _, err = service.RecordMetric(receipt.ID, "sample-delivery", "impressions", 12, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:delivery?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(core.Schema()); err != nil {
		t.Fatal(err)
	}
	deliverer := &deliveryStub{}
	router := mux.NewRouter()
	moduleWithDeliverer(service, core.NewStore(db), deliverer).Mount(router)
	server := httptest.NewServer(router)
	defer server.Close()
	client := channelmanagerconnect.NewChannelManagerServiceClient(http.DefaultClient, server.URL)
	if _, err = client.DeliverReleaseOutcome(t.Context(), connect.NewRequest(&channelmanagerv1.DeliverReleaseOutcomeRequest{ReleaseId: receipt.ID})); err != nil {
		t.Fatal(err)
	}
	if _, err = client.DeliverMetricSample(t.Context(), connect.NewRequest(&channelmanagerv1.DeliverMetricSampleRequest{SampleId: "sample-delivery"})); err != nil {
		t.Fatal(err)
	}
	if deliverer.release.ReceiptID != receipt.ID || deliverer.metric.ID != "sample-delivery" {
		t.Fatalf("deliveries=%#v/%#v", deliverer.release, deliverer.metric)
	}
	require.NoError(t, core.NewStore(db).Load(t.Context(), service))
	receipt = service.Releases["delivery-key"]
	if receipt.DeliveryStatus != "delivered" || service.MetricSamples["sample-delivery"].DeliveryStatus != "acknowledged" {
		t.Fatalf("delivery state=%#v/%#v", receipt, service.MetricSamples["sample-delivery"])
	}
}

// [REQ:CHANMGR-P1-007] The operator metric path records a sample only for a
// completed release, attempts delivery, keeps a failed delivery pending and
// visible, retries idempotently on replay, and stores a measured zero as zero
// rather than as missing data.
func TestRecordMetricRequiresCompletedReleaseAndRetriesIdempotently(t *testing.T) {
	service, err := core.New([]core.Platform{{ID: "x", DailyCeiling: 3, ActionKinds: []string{"publish"}, Formats: testFormats()}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = service.CreateIdentity(core.Identity{ID: "active", PlatformID: "x", Purpose: "brand", EnvironmentRef: "env", LaneGrants: []string{"main"}, Status: "active"}); err != nil {
		t.Fatal(err)
	}
	receipt, err := service.Release("active", "main", "draft-metric-record", "metric-record-key", time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:metric-record?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(core.Schema()); err != nil {
		t.Fatal(err)
	}
	deliverer := &deliveryStub{err: errors.New("content desk unavailable")}
	router := mux.NewRouter()
	moduleWithDeliverer(service, core.NewStore(db), deliverer).Mount(router)
	call := func(body any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/channel-manager/releases/"+receipt.ID+"/metrics", bytes.NewReader(raw)))
		return response
	}
	if got := call(map[string]any{"sample_id": "sample-zero", "metric": "impressions", "value": 0}).Code; got != http.StatusBadRequest {
		t.Fatalf("metric before completion must be refused, got %d", got)
	}
	if len(service.MetricSamples) != 0 {
		t.Fatalf("refused metric must not be retained: %#v", service.MetricSamples)
	}
	if _, err = service.CompleteRelease(receipt.ActionID, "post-1", "https://example.test/post-1", "succeeded", "", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	pending := call(map[string]any{"sample_id": "sample-zero", "metric": "impressions", "value": 0})
	if pending.Code != http.StatusCreated {
		t.Fatalf("record=%d: %s", pending.Code, pending.Body.String())
	}
	require.NoError(t, core.NewStore(db).Load(t.Context(), service))
	if sample := service.MetricSamples["sample-zero"]; sample == nil || sample.DeliveryStatus != "pending" || sample.Value != 0 {
		t.Fatalf("pending metric=%#v", sample)
	}
	deliverer.err = nil
	replayed := call(map[string]any{"sample_id": "sample-zero", "metric": "impressions", "value": 0})
	if replayed.Code != http.StatusCreated {
		t.Fatalf("replay=%d: %s", replayed.Code, replayed.Body.String())
	}
	require.NoError(t, core.NewStore(db).Load(t.Context(), service))
	if len(service.MetricSamples) != 1 {
		t.Fatalf("replay must not duplicate the sample: %#v", service.MetricSamples)
	}
	if status := service.MetricSamples["sample-zero"].DeliveryStatus; status != "acknowledged" {
		t.Fatalf("delivery status after retry=%q", status)
	}
	if deliverer.metric.ID != "sample-zero" || deliverer.metric.Value != 0 || deliverer.metric.DraftID != "draft-metric-record" {
		t.Fatalf("delivered metric=%#v", deliverer.metric)
	}
}

type disconnectedBrowser struct{ cancel context.CancelFunc }

func (b disconnectedBrowser) Dispatch(context.Context, string, string, string) (string, []string, error) {
	b.cancel()
	return "", nil, context.Canceled
}
func TestBrowserDispatchPersistsHoldAfterDisconnect(t *testing.T) {
	config := []core.Platform{{ID: "x", DailyCeiling: 3, ActionKinds: []string{"engage"}, Formats: testFormats()}}
	svc, err := core.New(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	svc.SetBrowserProfileDeclarations(map[string]browserdeclaration.Profile{"operator-account": {Key: "operator-account", WorkflowRef: "approved-workflow"}})
	if err := svc.CreateIdentity(core.Identity{ID: "active", PlatformID: "x", Purpose: "brand", EnvironmentRef: "env", LaneGrants: []string{"main"}, Status: "active", D009AcceptanceRef: "D-009/synthetic", AutomationMode: "operator-gated"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.AssignAutomation("active", "operator-account", "profile", "workflow@1", []string{"engage"}, "approved"); err != nil {
		t.Fatal(err)
	}
	action, err := svc.Enqueue("active", "engage", time.Now().UTC(), 1, "queued")
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(core.Schema()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	h := api{service: svc, store: core.NewStore(db), browser: disconnectedBrowser{cancel}}
	if _, err = h.dispatchAndRecord(ctx, action.ID); err == nil {
		t.Fatal("disconnected browser was treated as confirmed")
	}
	after, err := core.New(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.store.Load(t.Context(), after); err != nil {
		t.Fatal(err)
	}
	loaded := after.Actions[action.ID]
	if loaded == nil || loaded.Status != core.Executing || loaded.FailureClass != "reconciliation_required" || loaded.ExecutionID != "" {
		t.Fatalf("hold lost after disconnect: %+v", loaded)
	}
}
