package readiness

import (
	"context"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	readinessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/readiness"
	readinessconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/readiness/readinessv1connect"
	"google.golang.org/protobuf/proto"
)

type scopeInput struct{ cliapp.OperationContext }

func (scopeInput) Positional(key string) string {
	return map[string]string{"scenario": "web-console", "profile_id": "web-console/staging", "candidate_commit": "commit", "artifact_digest": "archive", "channel": "staging"}[key]
}
func (scopeInput) Positionals(key string) []string {
	if key == "targets" {
		return []string{"linux", "cloud"}
	}
	return nil
}
func (scopeInput) Flag(key string) string {
	return map[string]string{"candidate-id": "signed", "destination-revision-id": "target-v2", "authorization-epoch": "7"}[key]
}

type scopeClient struct {
	readinessconnect.ReadinessServiceClient
	identity *readinessv1.ReviewIdentity
}

func (c *scopeClient) GetReviewScope(_ context.Context, req *connect.Request[readinessv1.GetReviewScopeRequest]) (*connect.Response[readinessv1.GetReviewScopeResponse], error) {
	c.identity = req.Msg.Identity
	return connect.NewResponse(&readinessv1.GetReviewScopeResponse{Facts: map[string]string{"z": "true", "a": "false"}, Declarations: map[string]string{"commercial_release": "true"}}), nil
}

func TestScopeReadsExactCandidateAndSeparatesDeclarations(t *testing.T) {
	c := &scopeClient{}
	response, err := (&connectHandlers{client: c}).scope(scopeInput{})
	if err != nil {
		t.Fatal(err)
	}
	want := &readinessv1.ReviewIdentity{Scenario: "web-console", ProfileId: "web-console/staging", CandidateCommit: "commit", ArtifactDigest: "archive", Channel: "staging", Targets: []string{"linux", "cloud"}, CandidateId: "signed", DestinationRevisionId: "target-v2", AuthorizationEpoch: 7, PolicyVersion: 2}
	if !proto.Equal(want, c.identity) {
		t.Fatalf("scope sent for %v", c.identity)
	}
	report := scopeReport(nil, response)
	if report.ResultCount != 3 || !slices.Equal(report.Results, []string{"Build fact · a=false", "Build fact · z=true", "Previous declaration · commercial_release=true"}) {
		t.Fatalf("ambiguous scope %v", report.Results)
	}
}

func TestMutationOpensTheSameReviewWithPositionalKey(t *testing.T) {
	key := "rr-" + strings.Repeat("a", 64)
	report := reviewMutationReport(nil, &readinessv1.ReviewResponse{ReviewKey: key})
	if !slices.Equal(report.NextCommand, []string{"deployment-manager readiness-reviews get " + key}) {
		t.Fatalf("invalid next command %v", report.NextCommand)
	}
	for _, invalid := range []string{"", key + " --profile-id other"} {
		if got := reviewMutationReport(nil, &readinessv1.ReviewResponse{ReviewKey: invalid}); len(got.NextCommand) > 0 {
			t.Fatalf("invalid review key became a command %v", got.NextCommand)
		}
	}
}
