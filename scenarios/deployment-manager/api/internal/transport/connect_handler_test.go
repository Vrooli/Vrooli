package transport

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
	"google.golang.org/protobuf/types/known/structpb"
)

func TestRoutesExposeEveryGeneratedOperatorService(t *testing.T) {
	h := &Handler{}
	routes := Routes(h)
	if got, want := len(routes), 5; got != want {
		t.Fatalf("generated service route count = %d, want %d", got, want)
	}
	for _, route := range routes {
		if route.Path == "" || route.Handler == nil {
			t.Fatalf("invalid generated route: %#v", route)
		}
	}
}

func TestTransportMethodsFailClosedWhenOptionalHandlerIsMissing(t *testing.T) {
	h := &Handler{}
	req := connect.NewRequest(structpb.NewStructValue(&structpb.Struct{Fields: map[string]*structpb.Value{
		"profile_id":      structpb.NewStringValue("profile/1"),
		"deployment_id":   structpb.NewStringValue("deployment/1"),
		"scenario":        structpb.NewStringValue("demo"),
		"from":            structpb.NewStringValue("postgres"),
		"to":              structpb.NewStringValue("sqlite"),
		"id":              structpb.NewStringValue("approval/1"),
		"release_id":      structpb.NewStringValue("release/1"),
		"git_commit_hash": structpb.NewStringValue("abc"),
		"name":            structpb.NewStringValue("task"),
	}}))
	tests := []struct {
		name string
		call func(context.Context, *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error)
	}{
		{"report migration", h.ReportMigration},
		{"status migration", h.StatusMigration},
		{"get lpbs config", h.GetLPBSConfig},
		{"save lpbs config", h.SaveLPBSConfig},
		{"list releases", h.ListReleases},
		{"get release", h.GetRelease},
		{"get release dossier", h.GetReleaseDossier},
		{"reverify release", h.ReverifyRelease},
		{"start release", h.StartRelease},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.call(context.Background(), req)
			if connect.CodeOf(err) != connect.CodeUnimplemented {
				t.Fatalf("error code = %s, want unimplemented: %v", connect.CodeOf(err), err)
			}
		})
	}
	_, err := (releasesService{h}).GetOperation(context.Background(), connect.NewRequest(&releasesv1.GetReleaseOperationRequest{OperationId: "operation/1"}))
	if connect.CodeOf(err) != connect.CodeUnimplemented {
		t.Fatalf("missing release operation handler error code = %s, want unimplemented: %v", connect.CodeOf(err), err)
	}
}

func TestTransportMutationsFailClosedWithoutAuthorizationBoundary(t *testing.T) {
	h := &Handler{migrationReport: func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"ok":true}`)) }}
	_, err := h.ReportMigration(context.Background(), connect.NewRequest(structpb.NewNullValue()))
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("unconfigured mutation error code = %s, want unauthenticated: %v", connect.CodeOf(err), err)
	}
}

func TestTransportReadsFailClosedWithoutAuthorizationBoundary(t *testing.T) {
	h := &Handler{lpbsGet: func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"ok":true}`)) }}
	_, err := h.GetLPBSConfig(context.Background(), connect.NewRequest(structpb.NewNullValue()))
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("unconfigured read error code = %s, want unauthenticated: %v", connect.CodeOf(err), err)
	}
}

func TestConfiguredAuthorizationBlocksRoutedMutations(t *testing.T) {
	h := (&Handler{migrationReport: func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"ok":true}`)) }}).WithAuthorization(func(context.Context) error {
		return errors.New("missing verified principal")
	})

	_, err := h.ReportMigration(context.Background(), connect.NewRequest(structpb.NewNullValue()))
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("mutation error code = %s, want unauthenticated", connect.CodeOf(err))
	}
}

func TestConfiguredAuthorizationDistinguishesMissingIdentityFromMissingCapability(t *testing.T) {
	h := (&Handler{migrationReport: func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"ok":true}`)) }}).WithAuthorization(func(ctx context.Context) error {
		if _, ok := identity.PrincipalFromContext(ctx); !ok {
			return errors.New("missing verified principal")
		}
		return errors.New("write capability required")
	})

	verified := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorHuman, Subject: "operator", Verified: true})
	_, err := h.ReportMigration(verified, connect.NewRequest(structpb.NewNullValue()))
	if connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("verified principal error code = %s, want permission denied", connect.CodeOf(err))
	}
}

func TestTypedReleaseAdapterUsesCanonicalView(t *testing.T) {
	h := (&Handler{releaseList: func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"releases":[{"id":"r1","profile_id":"p1","git_commit_hash":"abc","release_version":"1.2.3","channel":"stable","status":"published","platforms":[{"platform":"linux-x64","status":"published"}]}]}`))
	}}).WithReadAuthorization(func(context.Context) error { return nil })
	response, err := (releasesService{h}).List(context.Background(), connect.NewRequest(&releasesv1.ListReleasesRequest{ProfileId: "p1", Limit: 10}))
	if err != nil {
		t.Fatal(err)
	}
	if len(response.Msg.Releases) != 1 || response.Msg.Releases[0].ReleaseId != "r1" || response.Msg.Releases[0].Platforms[0].Platform != "linux-x64" {
		t.Fatalf("typed release response = %+v", response.Msg)
	}
}

func TestTypedReleaseDossierAdapterUsesCanonicalView(t *testing.T) {
	h := (&Handler{}).WithReleaseDossierHandler(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"schema_version":1,"generated_at":"2026-09-08T00:00:00Z","release":{"id":"r1","operation_id":"op1","profile_id":"p1","git_commit_hash":"abc","release_version":"1.2.3","channel":"stable","status":"published","verification_evidence":[{"platform":"linux","channel":"stable","expected_version":"1.2.3","observed_version":"1.2.3","sha512_match":true,"match":true,"checked_at":"2026-09-08T00:00:00Z"}]},"health":{"release_id":"r1","status":"healthy","observed_at":"2026-09-08T00:00:00Z","publication_verified":true,"client_updates_healthy":true},"missing_proof":[]}`))
	}).WithReadAuthorization(func(context.Context) error { return nil })
	response, err := (releasesService{h}).Dossier(context.Background(), connect.NewRequest(&releasesv1.GetReleaseDossierRequest{ReleaseId: "r1"}))
	if err != nil {
		t.Fatal(err)
	}
	view := response.Msg.GetDossier().GetRelease()
	if view.GetOperationId() != "op1" || len(view.GetVerificationEvidence()) != 1 {
		t.Fatalf("missing release operation or checks: %+v", view)
	}
	check := view.VerificationEvidence[0]
	if !check.Match || !check.Sha512Match || check.ObservedVersion != "1.2.3" || check.CheckedAt == nil {
		t.Fatalf("missing check evidence: %+v", check)
	}
	if view.GetReleaseId() != "r1" || response.Msg.GetDossier().GetHealth().GetStatus() != "healthy" {
		t.Fatalf("typed dossier response = %+v", response.Msg)
	}
}

func TestTypedStartReleasePreservesCloudHandoff(t *testing.T) {
	var request map[string]interface{}
	h := (&Handler{releaseStart: func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("read start request: %v", err)
		}
		if err := json.Unmarshal(body, &request); err != nil {
			t.Fatalf("decode start request: %v", err)
		}
		_, _ = w.Write([]byte(`{"operation_id":"op-1","release_id":"rel-1","status":"queued"}`))
	}}).WithAuthorization(func(context.Context) error { return nil })
	response, err := (releasesService{h}).Start(context.Background(), connect.NewRequest(&releasesv1.StartReleaseRequest{
		ProfileId: "p1", GitCommitHash: "commit-1", ReleaseVersion: "1.0.0",
		CloudManifestJson: `{"scenario":{"id":"demo"}}`, CloudDeploymentName: "demo-prod",
		CloudBundlePath: "/tmp/demo.tar.gz", CloudBundleSha256: "sha256:bundle", CloudBundleSizeBytes: 42,
		CloudRunPreflight: true, CloudAcquireCompute: true, CloudAcquireRegion: "nbg1",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if response.Msg.GetOperationId() != "op-1" || request["cloud_deployment_name"] != "demo-prod" || request["cloud_bundle_path"] != "/tmp/demo.tar.gz" || request["cloud_run_preflight"] != true || request["cloud_acquire_compute"] != true || request["cloud_acquire_region"] != "nbg1" {
		t.Fatalf("typed start response/request = %s / %#v", response.Msg, request)
	}
	manifest, ok := request["cloud_manifest"].(map[string]interface{})
	if !ok || manifest["scenario"] == nil {
		t.Fatalf("cloud manifest was not preserved as an object: %#v", request["cloud_manifest"])
	}
}

func TestTypedGetOperationPreservesDurableAmbiguousStanding(t *testing.T) {
	h := (&Handler{releaseOperation: func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"operation_id":"op-1","release_id":"rel-1","profile_id":"p1","status":"ambiguous","active_stage":"reconcile","error":"owner uncertain","cloud_acquire_receipt":{"schema_version":1,"operation_id":"op-1","release_id":"rel-1","profile_id":"p1","acquire_idempotency_key":"dm-acquire:op-1","instance_id":"cm-1","target_manifest_sha256":"sha256:target","source_receipt_fingerprint":"sha256:source","persisted_at":"2026-11-24T12:00:00Z","source_receipt":{"state":"acquired","instance":{"id":"cm-1","tenant":"deployment-manager"},"spend_receipt":{"idempotency_key":"dm-acquire:op-1","instance_id":"cm-1","admission_decision":"approved","quote_state":"approved"}}}}`))
	}}).WithReadAuthorization(func(context.Context) error { return nil })
	response, err := (releasesService{h}).GetOperation(context.Background(), connect.NewRequest(&releasesv1.GetReleaseOperationRequest{OperationId: "op-1"}))
	if err != nil {
		t.Fatal(err)
	}
	operation := response.Msg.GetOperation()
	if operation.GetOperationId() != "op-1" || operation.GetReleaseId() != "rel-1" || operation.GetStatus() != releasesv1.ReleaseOperationStatus_RELEASE_OPERATION_STATUS_AMBIGUOUS || operation.GetActiveStage() != "reconcile" || operation.GetError() != "owner uncertain" {
		t.Fatalf("typed operation response = %+v", operation)
	}
	acquire := operation.GetCloudAcquireReceipt()
	if acquire == nil || acquire.GetOperationId() != "op-1" || acquire.GetSourceReceipt().GetState() != "acquired" || acquire.GetSourceReceipt().GetSpendReceipt().GetIdempotencyKey() != "dm-acquire:op-1" {
		t.Fatalf("typed CM acquisition source response = %+v", acquire)
	}
}

func TestTypedListOperationsByProfileReturnsExactReadbackIDsAndRequiresReadAuth(t *testing.T) {
	var readCalls int
	h := (&Handler{}).
		WithReadAuthorization(func(context.Context) error { readCalls++; return nil }).
		WithReleaseOperationIndexHandler(func(w http.ResponseWriter, r *http.Request) {
			if got := mux.Vars(r)["profile_id"]; got != "profile-a" {
				t.Errorf("profile path variable = %q", got)
			}
			if got := r.URL.Query().Get("page_token"); got != "cursor" {
				t.Errorf("page token = %q", got)
			}
			_, _ = w.Write([]byte(`{"operation_ids":["op-2","op-1"],"next_page_token":"next"}`))
		})
	resp, err := (releasesService{h}).ListOperationsByProfile(context.Background(), connect.NewRequest(&releasesv1.ListReleaseOperationsByProfileRequest{ProfileId: "profile-a", PageSize: 2, PageToken: "cursor"}))
	if err != nil {
		t.Fatal(err)
	}
	if readCalls != 1 || len(resp.Msg.GetOperationIds()) != 2 || resp.Msg.GetOperationIds()[0] != "op-2" || resp.Msg.GetNextPageToken() != "next" {
		t.Fatalf("read calls=%d response=%+v", readCalls, resp.Msg)
	}

	unauthorized := (&Handler{}).WithReleaseOperationIndexHandler(func(http.ResponseWriter, *http.Request) { t.Fatal("index handler called without read authorization") })
	_, err = (releasesService{unauthorized}).ListOperationsByProfile(context.Background(), connect.NewRequest(&releasesv1.ListReleaseOperationsByProfileRequest{ProfileId: "profile-a"}))
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthorized error code = %s, err=%v", connect.CodeOf(err), err)
	}
}

func TestTypedResumeCloudOperationUsesPersistedOperationContract(t *testing.T) {
	var capturedPath string
	h := &Handler{authorize: func(context.Context) error { return nil }}
	h.releaseOperationResume = func(w http.ResponseWriter, r *http.Request) {
		capturedPath = r.URL.Path
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"operation_id":"op-1","release_id":"rel-1","profile_id":"p1","status":"running","active_stage":"reconcile-cloud","cloud_step":{"operation_id":"op-1","fence":9,"request_key":"dm-cloud:op-1","request_digest":"sha256:request","state":"verification_passed","deployment_id":"dep-1","owner_operation_id":"s2c-op-1","verification_receipt":{"healthy":true}}}`))
	}
	response, err := (releasesService{h}).ResumeCloudOperation(context.Background(), connect.NewRequest(&releasesv1.ResumeCloudOperationRequest{OperationId: "op-1"}))
	if err != nil {
		t.Fatal(err)
	}
	step := response.Msg.GetOperation().GetCloudStep()
	if capturedPath != "/api/v1/release-operations/op-1/resume-cloud" || step == nil || step.GetRequestKey() != "dm-cloud:op-1" || step.GetOwnerOperationId() != "s2c-op-1" || step.GetVerificationReceiptJson() != `{"healthy":true}` {
		t.Fatalf("path=%q cloud_step=%+v", capturedPath, step)
	}
}

func TestTypedResumeCloudVerificationUsesReadOnlyVerificationRoute(t *testing.T) {
	h := &Handler{authorize: func(context.Context) error { return nil }}
	var capturedPath string
	h.releaseOperationVerificationResume = func(w http.ResponseWriter, r *http.Request) {
		capturedPath = r.URL.Path
		_, _ = w.Write([]byte(`{"operation_id":"op-verify","release_id":"rel-verify","profile_id":"p1","status":"failed","cloud_step":{"operation_id":"op-verify","request_key":"dm-cloud:op-verify","request_digest":"sha256:req","state":"verification_passed","verification_key":"dm-cloud-verification:op-verify","verification_request_digest":"sha256:verify","verification_state":"passed"}}`))
	}
	response, err := (releasesService{h}).ResumeCloudVerification(context.Background(), connect.NewRequest(&releasesv1.ResumeCloudVerificationRequest{OperationId: "op-verify"}))
	if err != nil {
		t.Fatal(err)
	}
	step := response.Msg.GetOperation().GetCloudStep()
	if capturedPath != "/api/v1/release-operations/op-verify/resume-cloud-verification" || step == nil || step.GetVerificationKey() != "dm-cloud-verification:op-verify" || step.GetVerificationState() != "passed" {
		t.Fatalf("path=%q cloud_step=%+v", capturedPath, step)
	}
}

func TestTypedRequestCloudTeardownUsesHumanMutationRouteAndReturnsPendingReceipt(t *testing.T) {
	h := &Handler{authorize: func(context.Context) error { return nil }}
	var capturedPath string
	h.releaseOperationTeardown = func(w http.ResponseWriter, r *http.Request) {
		capturedPath = r.URL.Path
		_, _ = w.Write([]byte(`{"operation_id":"release-op-rel-1","release_id":"rel-1","profile_id":"p1","status":"complete","cloud_teardown_receipt":{"schema_version":1,"operation_id":"release-op-rel-1","release_id":"rel-1","profile_id":"p1","teardown_idempotency_key":"dm-release:release-op-rel-1","acquisition_receipt_sha256":"sha256:source","compute_manager_instance_id":"cm-1","provider":"hetzner","provider_instance_id":"server-1","stored_target_sha256":"sha256:target","state":"pending","reason":"release intent persisted","persisted_at":"2026-11-24T12:00:00Z"}}`))
	}
	response, err := (releasesService{h}).RequestCloudTeardown(context.Background(), connect.NewRequest(&releasesv1.RequestCloudTeardownRequest{OperationId: "release-op-rel-1"}))
	if err != nil {
		t.Fatal(err)
	}
	receipt := response.Msg.GetOperation().GetCloudTeardownReceipt()
	if capturedPath != "/api/v1/release-operations/release-op-rel-1/request-cloud-teardown" || receipt == nil || receipt.GetState() != releasesv1.CloudTeardownState_CLOUD_TEARDOWN_STATE_PENDING || receipt.GetTeardownIdempotencyKey() != "dm-release:release-op-rel-1" {
		t.Fatalf("path=%q typed receipt=%+v", capturedPath, receipt)
	}
	unauthorized := &Handler{releaseOperationTeardown: h.releaseOperationTeardown}
	if _, err := (releasesService{unauthorized}).RequestCloudTeardown(context.Background(), connect.NewRequest(&releasesv1.RequestCloudTeardownRequest{OperationId: "release-op-rel-1"})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("teardown mutation without auth returned %v", err)
	}
}

func TestTypedReconcileUsesDedicatedReleaseHandler(t *testing.T) {
	h := (&Handler{releaseReconcile: func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("deep"); got != "true" {
			t.Errorf("deep query = %q, want true", got)
		}
		_, _ = w.Write([]byte(`{"release":{"id":"rel-1","profile_id":"p1","git_commit_hash":"abc","release_version":"1.0.0","channel":"stable","status":"ambiguous"}}`))
	}}).WithAuthorization(func(context.Context) error { return nil })
	response, err := (releasesService{h}).Reconcile(context.Background(), connect.NewRequest(&releasesv1.ReconcileReleaseRequest{ReleaseId: "rel-1", Deep: true}))
	if err != nil {
		t.Fatal(err)
	}
	if response.Msg.GetRelease().GetReleaseId() != "rel-1" || response.Msg.GetRelease().GetStatus() != "ambiguous" {
		t.Fatalf("typed reconcile response = %+v", response.Msg)
	}
}

func TestTypedRecoverPreservesOwnerReceipt(t *testing.T) {
	h := (&Handler{releaseRecover: func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			PreviewRef string           `json:"preview_ref"`
			Revision   int64            `json:"expected_predecessor_revision"`
			IDs        map[string]int64 `json:"repair_artifact_ids"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.PreviewRef != "preview-1" || body.Revision != 9007199254740993 || body.IDs["linux"] != 9007199254740995 {
			t.Fatalf("recovery body = %v, err = %v", body, err)
		}
		_, _ = w.Write([]byte(`{"release_id":"rel-1","dry_run":false,"receipt":{"receipt_id":"receipt-1","release_id":"rel-1","candidate_id":"candidate-1","destination_revision_id":"destination-1","deployment_id":"deployment-1","action":"rollback","outcome":"rolled_back","health":"healthy","external_receipt":"owner-1","preview_ref":"preview-1","observed_at":"2026-09-09T00:00:00Z"}}`))
	}}).WithAuthorization(func(context.Context) error { return nil })
	response, err := (releasesService{h}).Recover(context.Background(), connect.NewRequest(&releasesv1.RecoverReleaseRequest{ReleaseId: "rel-1", ReviewKey: "review-1", CandidateId: "candidate-1", DestinationRevisionId: "destination-1", Action: "rollback", Confirmation: "rollback rel-1", PreviewRef: "preview-1", ExpectedPredecessorRevision: 9007199254740993, RepairArtifactIds: map[string]int64{"linux": 9007199254740995}}))
	if err != nil {
		t.Fatal(err)
	}
	if response.Msg.GetReleaseId() != "rel-1" || response.Msg.GetReceipt().GetExternalReceipt() != "owner-1" || response.Msg.GetReceipt().GetOutcome() != "rolled_back" || response.Msg.GetReceipt().GetPreviewRef() != "preview-1" {
		t.Fatalf("typed recovery response = %+v", response.Msg)
	}
}

func TestInvokeTranslatesHTTPResponsesAndRequestShape(t *testing.T) {
	var gotMethod, gotPath, gotQuery, gotContentType string
	fn := func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotQuery, gotContentType = r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Content-Type")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"count":2}`))
	}
	h := (&Handler{lpbsGet: fn}).WithAuthorization(func(context.Context) error { return nil }).WithReadAuthorization(func(context.Context) error { return nil })
	value := structpb.NewStructValue(&structpb.Struct{Fields: map[string]*structpb.Value{"profile_id": structpb.NewStringValue("demo")}})
	response, err := h.GetLPBSConfig(context.Background(), connect.NewRequest(value))
	if err != nil {
		t.Fatal(err)
	}
	if gotMethod != http.MethodGet || gotPath != "/api/v1/profiles/demo/lpbs-config" || gotContentType != "" {
		t.Fatalf("request = %s %s content-type=%q", gotMethod, gotPath, gotContentType)
	}
	if response.Msg.GetStructValue().Fields["ok"].GetBoolValue() != true || gotQuery != "" {
		t.Fatalf("response/query = %v/%q", response.Msg, gotQuery)
	}

	response, err = h.invoke(context.Background(), http.MethodPost, "/path", value, fn, nil, nil)
	if err != nil || response == nil {
		t.Fatalf("payload invoke error = %v", err)
	}
	if gotMethod != http.MethodPost || gotContentType != "application/json" {
		t.Fatalf("payload request = %s content-type=%q", gotMethod, gotContentType)
	}
}

func TestInvokeMapsHTTPAndDecodeFailures(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   connect.Code
	}{
		{"bad request", http.StatusBadRequest, `{"error":"bad"}`, connect.CodeInvalidArgument},
		{"not found", http.StatusNotFound, `{"error":"missing"}`, connect.CodeNotFound},
		{"conflict", http.StatusConflict, `{"error":"duplicate"}`, connect.CodeAlreadyExists},
		{"unauthorized", http.StatusUnauthorized, `{"error":"auth"}`, connect.CodeUnauthenticated},
		{"forbidden", http.StatusForbidden, `{"error":"forbidden"}`, connect.CodePermissionDenied},
		{"verification blocked", http.StatusPreconditionFailed, `{"error":"check service health"}`, connect.CodeFailedPrecondition},
		{"owner unavailable", http.StatusServiceUnavailable, `{"error":"service unavailable"}`, connect.CodeUnavailable},
		{"server error", http.StatusInternalServerError, `{"error":"broken"}`, connect.CodeInternal},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := (&Handler{lpbsGet: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}}).WithReadAuthorization(func(context.Context) error { return nil })
			_, err := h.GetLPBSConfig(context.Background(), connect.NewRequest(structpb.NewNullValue()))
			if connect.CodeOf(err) != tc.want {
				t.Fatalf("error code = %s, want %s: %v", connect.CodeOf(err), tc.want, err)
			}
		})
	}

	h := (&Handler{lpbsGet: func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("not-json")) }}).WithReadAuthorization(func(context.Context) error { return nil })
	_, err := h.GetLPBSConfig(context.Background(), connect.NewRequest(structpb.NewNullValue()))
	if connect.CodeOf(err) != connect.CodeInternal {
		t.Fatalf("decode error code = %s, want internal", connect.CodeOf(err))
	}
}

func TestFieldAndStatusHelpers(t *testing.T) {
	value := structpb.NewStructValue(&structpb.Struct{Fields: map[string]*structpb.Value{"name": structpb.NewStringValue("value")}})
	if got := stringField(value, "name"); got != "value" {
		t.Fatalf("stringField = %q", got)
	}
	if got := stringFieldDefault(value, "missing", "fallback"); got != "fallback" {
		t.Fatalf("stringFieldDefault = %q", got)
	}
	if got := stringFieldDefault(nil, "missing", "fallback"); got != "fallback" {
		t.Fatalf("nil stringFieldDefault = %q", got)
	}
	for status, want := range map[int]connect.Code{
		http.StatusBadRequest:   connect.CodeInvalidArgument,
		http.StatusNotFound:     connect.CodeNotFound,
		http.StatusConflict:     connect.CodeAlreadyExists,
		http.StatusUnauthorized: connect.CodeUnauthenticated,
		http.StatusForbidden:    connect.CodePermissionDenied,
		http.StatusOK:           connect.CodeInternal,
	} {
		if got := codeForStatus(status); got != want {
			t.Errorf("codeForStatus(%d) = %s, want %s", status, got, want)
		}
	}
}

func TestTypedCloseUnapprovedCloudReleaseReturnsDecisionAndOwnerProof(t *testing.T) {
	h := &Handler{authorize: func(context.Context) error { return nil }}
	var path string
	h.WithReleaseOperationClosureHandler(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_, _ = w.Write([]byte(`{"operation_id":"release-op-r1","release_id":"r1","profile_id":"p1","status":"failed","cloud_step":{"state":"recovery_decision_required","publication_closure":{"closed_by":"operator","original_evidence_digest":"old","current_evidence_digest":"fresh","observed_bundle_sha256":"owner-bundle","observed_healthy":true}}}`))
	})
	result, err := (releasesService{h}).CloseUnapprovedCloudRelease(context.Background(), connect.NewRequest(&releasesv1.CloseUnapprovedCloudReleaseRequest{OperationId: "release-op-r1"}))
	if err != nil {
		t.Fatal(err)
	}
	proof := result.Msg.GetOperation().GetCloudStep().GetPublicationClosure()
	if path != "/api/v1/release-operations/release-op-r1/close-unapproved-cloud" || proof.GetClosedBy() != "operator" || proof.GetObservedBundleSha256() != "owner-bundle" || !proof.GetObservedHealthy() || proof.GetCurrentEvidenceDigest() != "fresh" || proof.GetOriginalEvidenceDigest() != "old" {
		t.Fatalf("closure at %q: %+v", path, proof)
	}
}
