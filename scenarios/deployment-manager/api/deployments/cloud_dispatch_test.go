package deployments

import (
	"context"
	"errors"
	"testing"

	"deployment-manager/releases"
)

// The release worker may call RunDeploy again with a fresh execution
// lease. An approval failure on that call cannot disprove an older send.
func TestCloudDispatchRefusalBeforeIntent(t *testing.T) {
	for _, prior := range []string{"", "intent", "operation_admitted"} {
		t.Run("prior="+prior, func(t *testing.T) {
			ctx := t.Context()
			_, repo := publicationLedger(t)
			orch, journey, req := cloudPublicationFixture(t, repo, "enrolled", "east", true)
			owner := orch.cloudClient.(*publicationOwner)
			if prior != "" {
				err := repo.RecordCloudStep(ctx, releases.CloudStep{OperationID: req.OperationID, RequestKey: "dm-cloud:" + req.OperationID, RequestDigest: "prior", State: prior})
				if err != nil {
					t.Fatal(err)
				}
			}
			req.AuthorizationCheck = func(context.Context) error { return errors.New("approval lapsed") }
			result, err := orch.RunDeploy(ctx, req)
			if err != nil || result == nil || result.Status != "blocked" {
				t.Fatalf("result %+v error %v", result, err)
			}
			assertCloudDispatchRefusal(t, req, result, prior)
			step, err := repo.GetCloudStep(ctx, req.OperationID)
			if err != nil || (step != nil) != (prior != "") {
				t.Fatalf("changed intent %+v, %v", step, err)
			}
			if owner.deploys+owner.checks+len(journey.created) != 0 {
				t.Fatal("owner contacted after approval lapsed")
			}
		})
	}
}

func assertCloudDispatchRefusal(t *testing.T, req releases.DeployRequest, result *releases.DeployResult, prior string) {
	t.Helper()
	refusal := result.CloudDispatchRefusal
	if prior != "" {
		if refusal != nil {
			t.Fatal("claimed a previous attempt was never sent")
		}
		return
	}
	if refusal == nil || result.ReleaseID != req.ReleaseID || refusal.OperationID != req.OperationID || refusal.InstanceID != req.CloudComputeManagerInstanceID || refusal.TargetKey != req.CloudTargetID {
		t.Fatalf("missing typed refusal for the exact enrolled server: %+v", result)
	}
}
