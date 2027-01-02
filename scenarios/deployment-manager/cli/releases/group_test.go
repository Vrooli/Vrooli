package releases

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/vrooli/cli-core/cliutil"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
	service "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases/releasesv1connect"
	validation "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func runRelease(t *testing.T, client service.ReleasesServiceClient, args []string) error {
	return runGroup(t, nil, client, args)
}
func runGroup(t *testing.T, api *cliutil.APIClient, client service.ReleasesServiceClient, args []string) error {
	t.Helper()
	if client == nil {
		client = service.NewReleasesServiceClient(http.DefaultClient, "http://unused.invalid")
	}

	data, err := os.ReadFile("../manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	group, err := NewWithOperationClient(api, client).Group(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, cmd := range group.Subcommands {
		if cmd.Name != args[0] {
			continue
		}
		ctx, err := cliapp.NewTestRunContextFromArgs(cmd.Args, args[1:], nil, os.Stdout, os.Stderr)
		if err != nil {
			return err
		}
		return cmd.RunCtx(ctx)
	}
	return fmt.Errorf("command %s missing", args[0])
}

type releaseChecks struct {
	service.UnimplementedReleasesServiceHandler
}

func (releaseChecks) ListOperationsByProfile(_ context.Context, r *connect.Request[pb.ListReleaseOperationsByProfileRequest]) (*connect.Response[pb.ListReleaseOperationsByProfileResponse], error) {
	if r.Msg.ProfileId != "profile" || r.Msg.PageSize != 5 || r.Msg.PageToken != "next" {
		return nil, fmt.Errorf("bad page %v", r.Msg)
	}
	return connect.NewResponse(&pb.ListReleaseOperationsByProfileResponse{OperationIds: []string{"op1"}, NextPageToken: "next2"}), nil
}
func (releaseChecks) StartCandidateQualification(_ context.Context, r *connect.Request[pb.StartCandidateQualificationRequest]) (*connect.Response[pb.StartCandidateQualificationResponse], error) {
	if r.Msg.CandidateId != "candidate" || r.Msg.CandidateIntentId != "intent" {
		return nil, fmt.Errorf("bad candidate %v", r.Msg)
	}
	return connect.NewResponse(&pb.StartCandidateQualificationResponse{Receipt: &validation.ValidationReceipt{ReceiptId: "receipt"}}), nil
}
func (releaseChecks) GetCandidateQualification(_ context.Context, r *connect.Request[pb.GetCandidateQualificationRequest]) (*connect.Response[pb.GetCandidateQualificationResponse], error) {
	return connect.NewResponse(&pb.GetCandidateQualificationResponse{Receipt: &validation.ValidationReceipt{ReceiptId: r.Msg.ReceiptId}}), nil
}
func (releaseChecks) WaitCandidateQualification(_ context.Context, r *connect.Request[pb.WaitCandidateQualificationRequest]) (*connect.Response[pb.WaitCandidateQualificationResponse], error) {
	if r.Msg.ReceiptId != "receipt" || r.Msg.WaitId != "wait" || r.Msg.Timeout.AsDuration() != 5*time.Second || r.Msg.AfterRevision != 8 {
		return nil, fmt.Errorf("wrong wait %v", r.Msg)
	}
	return connect.NewResponse(&pb.WaitCandidateQualificationResponse{Receipt: &validation.ValidationReceipt{ReceiptId: r.Msg.ReceiptId}, TimedOut: true}), nil
}
func observedCloud(kind, id string) (*connect.Response[pb.GetReleaseOperationResponse], error) {
	return connect.NewResponse(&pb.GetReleaseOperationResponse{Operation: &pb.ReleaseOperation{OperationId: id, ActiveStage: kind}}), nil
}
func (releaseChecks) ResumeCloudOperation(_ context.Context, r *connect.Request[pb.ResumeCloudOperationRequest]) (*connect.Response[pb.GetReleaseOperationResponse], error) {
	return observedCloud("resume", r.Msg.OperationId)
}
func (releaseChecks) CheckStagingOrder(_ context.Context, r *connect.Request[pb.CheckStagingOrderRequest]) (*connect.Response[pb.GetReleaseOperationResponse], error) {
	return observedCloud("order-checked", r.Msg.OperationId)
}
func (releaseChecks) ObserveCloudHealth(_ context.Context, r *connect.Request[pb.ObserveCloudHealthRequest]) (*connect.Response[pb.ObserveCloudHealthResponse], error) {
	observation := &pb.ObserveCloudHealthResponse{OperationId: "op1", ProfileId: "profile", ReleaseId: "r1", DeploymentId: "east", ObservedAt: timestamppb.New(time.Unix(1800000000, 0)), ReasonCode: "target_not_ready", Details: "The service is unavailable."}
	if r.Msg.OperationId == "missing-time" {
		observation.OperationId = r.Msg.OperationId
		observation.ObservedAt = nil
	}
	return connect.NewResponse(observation), nil
}

func (releaseChecks) ResumeCloudVerification(_ context.Context, r *connect.Request[pb.ResumeCloudVerificationRequest]) (*connect.Response[pb.GetReleaseOperationResponse], error) {
	return observedCloud("verify", r.Msg.OperationId)
}
func (releaseChecks) ReconcileCloudRecoveryOperation(_ context.Context, r *connect.Request[pb.ReconcileCloudRecoveryOperationRequest]) (*connect.Response[pb.GetReleaseOperationResponse], error) {
	return observedCloud("reconcile", r.Msg.OperationId)
}
func (releaseChecks) RequestCloudLeaseRenewal(_ context.Context, r *connect.Request[pb.RequestCloudLeaseRenewalRequest]) (*connect.Response[pb.GetReleaseOperationResponse], error) {
	return observedCloud("renew", r.Msg.OperationId)
}
func (releaseChecks) CloseUnapprovedCloudRelease(_ context.Context, r *connect.Request[pb.CloseUnapprovedCloudReleaseRequest]) (*connect.Response[pb.GetReleaseOperationResponse], error) {
	return observedCloud("closed", r.Msg.OperationId)
}

func (releaseChecks) RequestCloudTeardown(_ context.Context, r *connect.Request[pb.RequestCloudTeardownRequest]) (*connect.Response[pb.GetReleaseOperationResponse], error) {
	if r.Msg.Intent != pb.CloudTeardownIntent_CLOUD_TEARDOWN_INTENT_UNSPECIFIED {
		return observedCloud(r.Msg.Intent.String(), r.Msg.OperationId)
	}
	return observedCloud("teardown", r.Msg.OperationId)
}

func TestTypedReleaseCommands(t *testing.T) {
	_, handler := service.NewReleasesServiceHandler(releaseChecks{})
	server := httptest.NewServer(handler)
	defer server.Close()
	client := service.NewReleasesServiceClient(server.Client(), server.URL)
	for _, tc := range []struct{ args, want string }{
		{"operations profile --page-size 5 --page-token next", "next2"},
		{"qualify candidate intent", "receipt"},
		{"qualification receipt", "receipt"},
		{"wait-qualification receipt wait --timeout 5s --after-revision 8", "Wait timed out"},
		{"resume-cloud op1", "resume"},
		{"check-staging-order op1", "order-checked"},
		{"resume-cloud-verification op1", "verify"},
		{"observe-cloud-health op1", "target_not_ready"},
		{"reconcile-cloud-recovery op1", "reconcile"},
		{"request-cloud-lease-renewal op1", "renew"},
		{"close-unapproved-cloud-release op1 --confirm op1", "closed"},
		{"request-cloud-teardown op1 --confirm op1", "teardown"},
		{"request-cloud-teardown op1 --intent retry --confirm op1", "TEARDOWN_INTENT_RETRY"},
		{"request-cloud-teardown op1 --intent check --confirm op1", "TEARDOWN_INTENT_CHECK"},
		{"request-cloud-teardown op1 --intent import-retirement --confirm op1", "TEARDOWN_INTENT_IMPORT_RETIREMENT"},
		{"request-cloud-teardown op1 --intent cancel-reservation --confirm op1", "TEARDOWN_INTENT_CANCEL_RESERVATION"},
	} {
		t.Run(strings.Fields(tc.args)[0], func(t *testing.T) {
			args := strings.Fields(tc.args)
			output := captureOutput(t, func() {
				if err := runRelease(t, client, args); err != nil {
					t.Fatal(err)
				}
			})
			if !strings.Contains(output, tc.want) || (strings.Contains(tc.args, "op1") && !strings.Contains(output, "op1")) {
				t.Fatal(output)
			}
			raw := captureOutput(t, func() {
				if err := runRelease(t, client, append(args, "--json")); err != nil {
					t.Fatal(err)
				}
			})
			if !json.Valid([]byte(raw)) {
				t.Fatal(raw)
			}
		})
	}
	for _, args := range []string{"observe-cloud-health other-operation", "observe-cloud-health missing-time", "operations profile --page-size 101", "wait-qualification receipt wait --timeout 0s", "wait-qualification receipt wait --after-revision -1", "close-unapproved-cloud-release op1", "close-unapproved-cloud-release op1 --confirm op2", "request-cloud-teardown op1 --intent retry", "request-cloud-teardown op1 --intent retry --confirm op2", "request-cloud-teardown op1 --intent cancel --confirm op1", "request-cloud-teardown op1 --intent cancel-reservation", "request-cloud-teardown op1", "request-cloud-teardown op1 --confirm op2"} {
		if err := runRelease(t, client, strings.Fields(args)); err == nil {
			t.Errorf("accepted %s", args)
		}
	}
}
