package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
	releasesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases/releasesv1connect"
	stagingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/staging"
	"github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/staging/staging_v1connect"
)

func TestTypedStagingReadsPreserveOwnerStandingAndIdentity(t *testing.T) {
	fixture := &stagingDMFixture{}
	_, upstream := releasesconnect.NewReleasesServiceHandler(fixture)
	dm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "Bearer fixture-token" ||
			req.Header.Get("X-Vrooli-Device-Id") != "fixture-device" {
			t.Error("read did not forward the operator's identity")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		upstream.ServeHTTP(w, req)
	}))
	defer dm.Close()
	facade := newDeploymentStagingFacade(func(context.Context) (string, error) { return dm.URL, nil })
	_, handler := staging_v1connect.NewStagingServiceHandler(deploymentStagingRPC{facade: facade})
	server := httptest.NewServer(handler)
	defer server.Close()
	client := staging_v1connect.NewStagingServiceClient(server.Client(), server.URL)

	profile, err := client.GetProfile(t.Context(), connect.NewRequest(&stagingv1.GetProfileRequest{}))
	if err != nil || profile.Msg.GetProfile().GetCapMinorUnits() != 709 || profile.Msg.GetReadiness().GetState() != "blocked" {
		t.Fatalf("unexpected profile response: %v, %v", profile, err)
	}
	listReq := connect.NewRequest(&stagingv1.ListOperationsRequest{})
	listReq.Header().Set("Authorization", "Bearer fixture-token")
	listReq.Header().Set("X-Vrooli-Device-Id", "fixture-device")
	list, err := client.ListOperations(t.Context(), listReq)
	if err != nil || len(list.Msg.GetOperations()) != 1 {
		t.Fatalf("unexpected operations: %v, %v", list, err)
	}
	entry := list.Msg.GetOperations()[0]
	if entry.GetProfileId() != "web-console/staging" || entry.GetResumeAvailable() ||
		entry.GetCloudStep().GetDeploymentId() != "fixture-deployment" || entry.GetCertificate().GetRenewal() != "blocked" {
		t.Fatalf("lost owner standing: %v", entry)
	}
	getReq := connect.NewRequest(&stagingv1.GetOperationRequest{OperationId: "release-op-other"})
	getReq.Header().Set("Authorization", "Bearer fixture-token")
	getReq.Header().Set("X-Vrooli-Device-Id", "fixture-device")
	if _, err := client.GetOperation(t.Context(), getReq); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("out-of-scope operation read returned %v", err)
	}
	if fixture.listCalls != 1 || fixture.resumeCalls != 0 {
		t.Fatalf("typed reads caused unexpected upstream writes: %+v", fixture)
	}
}

func TestTypedStagingActionsPreserveOriginAndResumeBoundary(t *testing.T) {
	for _, tc := range []struct {
		name, step, profile, boundOperation string
		code                                connect.Code
		resumes                             int
	}{
		{name: "eligible", step: "operation_admitted", resumes: 1},
		{name: "past safe boundary", step: "downstream_started"},
		{name: "other deployment profile", step: "operation_admitted", profile: "other/staging", code: connect.CodeNotFound},
		{name: "mismatched operation", step: "operation_admitted", boundOperation: "other-operation", code: connect.CodeNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := &stagingDMFixture{
				resumeStatus: releasesv1.ReleaseOperationStatus_RELEASE_OPERATION_STATUS_FAILED,
				resumeStep:   tc.step, operationProfileID: tc.profile, operationID: tc.boundOperation,
			}
			_, dmHandler := releasesconnect.NewReleasesServiceHandler(upstream)
			dm := httptest.NewServer(dmHandler)
			defer dm.Close()
			_, handler := mountStagingConnect(newDeploymentStagingFacade(func(context.Context) (string, error) { return dm.URL, nil }))
			server := httptest.NewServer(handler)
			defer server.Close()
			client := staging_v1connect.NewStagingServiceClient(server.Client(), server.URL)

			check := connect.NewRequest(&stagingv1.CheckStartRequest{})
			check.Header().Set("Origin", "https://external.example")
			if _, err := client.CheckStart(t.Context(), check); connect.CodeOf(err) != connect.CodePermissionDenied {
				t.Fatalf("cross-origin prerequisite check: %v", err)
			}
			check.Header().Set("Origin", server.URL)
			standing, err := client.CheckStart(t.Context(), check)
			if err != nil || standing.Msg.GetState() != "blocked" || standing.Msg.GetDeploymentManagerCalled() {
				t.Fatalf("prerequisite check unexpectedly tried to start staging: %v, %v", standing, err)
			}
			resume := connect.NewRequest(&stagingv1.ResumeOperationRequest{OperationId: "release-op-fixture-release"})
			resume.Header().Set("Origin", "https://external.example")
			if _, err := client.ResumeOperation(t.Context(), resume); connect.CodeOf(err) != connect.CodePermissionDenied {
				t.Fatalf("cross-origin resume: %v", err)
			}
			if upstream.operationCalls != 0 || upstream.resumeCalls != 0 {
				t.Fatalf("unadmitted requests reached Deployment Manager")
			}

			resume.Header().Set("Origin", server.URL)
			result, err := client.ResumeOperation(t.Context(), resume)
			switch {
			case tc.code != 0:
				if connect.CodeOf(err) != tc.code {
					t.Fatalf("resume error = %v, want %s", err, tc.code)
				}
			case err != nil:
				t.Fatal(err)
			case tc.resumes == 0:
				if result.Msg.GetBlockedReason() == "" || result.Msg.GetOperation().GetResumeAvailable() {
					t.Fatalf("unsafe standing was not reported: %v", result.Msg)
				}
			default:
				if result.Msg.GetBlockedReason() != "" || result.Msg.GetOperation().GetStatus() != "RELEASE_OPERATION_STATUS_RUNNING" {
					t.Fatalf("resumed operation was not confirmed: %v", result.Msg)
				}
			}
			if upstream.operationCalls != 1 || upstream.resumeCalls != tc.resumes {
				t.Fatalf("owner calls: standing=%d resume=%d", upstream.operationCalls, upstream.resumeCalls)
			}
		})
	}
}

func TestTypedStagingRecoveryRejectsUnadmittedRequestsBeforeRead(t *testing.T) {
	facade := newDeploymentStagingFacade(func(context.Context) (string, error) {
		t.Error("unadmitted recovery contacted Deployment Manager")
		return "", nil
	})
	_, handler := mountStagingConnect(facade)
	server := httptest.NewServer(handler)
	defer server.Close()
	client := staging_v1connect.NewStagingServiceClient(server.Client(), server.URL)

	get := connect.NewRequest(&stagingv1.GetRecoveryRequest{OperationId: "release-op-fixture-release"})
	if _, err := client.GetRecovery(t.Context(), get); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("recovery status without a human returned %v", err)
	}
	preview := connect.NewRequest(&stagingv1.PreviewRecoveryRequest{OperationId: "release-op-fixture-release", CompatibilityConfirmed: true})
	confirm := connect.NewRequest(&stagingv1.ConfirmRecoveryRequest{OperationId: "release-op-fixture-release", ConfirmedPreviewRef: "preview-fixture", Confirmed: true})
	preview.Header().Set("Origin", "https://external.example")
	confirm.Header().Set("Origin", "https://external.example")
	if _, err := client.PreviewRecovery(t.Context(), preview); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("cross-origin preview returned %v", err)
	}
	if _, err := client.ConfirmRecovery(t.Context(), confirm); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("cross-origin confirmation returned %v", err)
	}
	preview.Header().Set("Origin", server.URL)
	confirm.Header().Set("Origin", server.URL)
	if _, err := client.PreviewRecovery(t.Context(), preview); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("preview without a human returned %v", err)
	}
	if _, err := client.ConfirmRecovery(t.Context(), confirm); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("confirmation without a human returned %v", err)
	}
}

func TestTypedStagingRecoveryReattachesAfterLostStartReply(t *testing.T) {
	dm := &stagingRecoveryDMFixture{operation: stagingRecoveryDMFixtureOperation("web-console/staging", "recovery_decision_required", "")}
	s2c := &stagingRecoveryS2CFixture{previewRef: "preview-current", allowedBearer: "Bearer verified-human", loseStartReply: true}
	facade, _, _ := newStagingRecoveryFixture(t, dm, s2c)
	_, mounted := mountStagingConnect(facade)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		mounted.ServeHTTP(w, stagingRecoveryHuman(req, "operator@example.test", req.Header.Get("Authorization")))
	}))
	defer server.Close()
	client := staging_v1connect.NewStagingServiceClient(server.Client(), server.URL)
	preview := connect.NewRequest(&stagingv1.PreviewRecoveryRequest{OperationId: stagingRecoveryOperationID, CompatibilityConfirmed: true})
	preview.Header().Set("Authorization", "Bearer verified-human")
	review, err := client.PreviewRecovery(t.Context(), preview)
	if err != nil || review.Msg.GetState() != "preview_ready" || review.Msg.GetLastGoodReleaseDigest() != stagingRecoveryLastGood {
		t.Fatalf("preview = %v, %v", review, err)
	}
	confirm := connect.NewRequest(&stagingv1.ConfirmRecoveryRequest{OperationId: stagingRecoveryOperationID, Confirmed: true, ConfirmedPreviewRef: "preview-superseded"})
	confirm.Header().Set("Authorization", "Bearer verified-human")
	stale, err := client.ConfirmRecovery(t.Context(), confirm)
	if err != nil || stale.Msg.GetState() != "stale_preview" || stale.Msg.GetPreviewRef() != review.Msg.GetPreviewRef() || s2c.startCalls != 0 {
		t.Fatalf("stale confirmation = %v, %v, starts = %d", stale, err, s2c.startCalls)
	}
	confirm.Msg.ConfirmedPreviewRef = stale.Msg.GetPreviewRef()
	accepted, err := client.ConfirmRecovery(t.Context(), confirm)
	if err != nil || accepted.Msg.GetState() != "pending" || accepted.Msg.GetRecoveryOperationId() != "s2c-recovery-fixture" {
		t.Fatalf("reconciled confirmation = %v, %v", accepted, err)
	}
	get := connect.NewRequest(&stagingv1.GetRecoveryRequest{OperationId: stagingRecoveryOperationID})
	get.Header().Set("Authorization", "Bearer verified-human")
	standing, err := client.GetRecovery(t.Context(), get)
	if err != nil || standing.Msg.GetRecoveryOperationId() != accepted.Msg.GetRecoveryOperationId() || s2c.startCalls != 1 || s2c.lastStart.GetIdempotencyKey() != stagingRecoveryKey {
		t.Fatalf("durable standing = %v, %v, starts = %d", standing, err, s2c.startCalls)
	}
}
