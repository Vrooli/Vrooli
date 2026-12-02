package repo

import (
	"context"
	"regexp"
	"testing"

	"connectrpc.com/connect"
	"git-control-tower/cli/internal/previewconfirmation"
	"github.com/vrooli/cli-core/cliapp"
	humancontrol "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/human_control"
	humanconnect "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/human_control/human_control_v1connect"
)

type previewClient struct {
	canMutate bool
	prepared  int
	confirmed int
}

func (c *previewClient) GetAuthorityStatus(context.Context, *connect.Request[humancontrol.GetAuthorityStatusRequest]) (*connect.Response[humancontrol.AuthorityStatus], error) {
	return connect.NewResponse(&humancontrol.AuthorityStatus{CanMutate: c.canMutate}), nil
}
func (c *previewClient) PrepareMutation(context.Context, *connect.Request[humancontrol.PrepareMutationRequest]) (*connect.Response[humancontrol.MutationPreview], error) {
	c.prepared++
	return connect.NewResponse(&humancontrol.MutationPreview{RepositoryId: "7", Operation: "repo.stage", ExpectedRevision: "rev", SubjectDigest: "test"}), nil
}
func (c *previewClient) ConfirmMutation(context.Context, *connect.Request[humancontrol.ConfirmMutationRequest]) (*connect.Response[humancontrol.MutationIntent], error) {
	c.confirmed++
	return connect.NewResponse(&humancontrol.MutationIntent{IntentId: "fixture-intent"}), nil
}

func TestAcknowledgementCannotReplaceHumanAuthority(t *testing.T) {
	client := &previewClient{canMutate: true}
	original := humanControlClientFactory
	t.Cleanup(func() { humanControlClientFactory = original })
	humanControlClientFactory = func(*cliapp.ScenarioApp) humanconnect.HumanControlServiceClient { return client }
	args := []string{"fixture.txt"}
	_, err := confirmRepoMutation(nil, "repo.stage", previewconfirmation.Parse(args))
	if err == nil || client.confirmed != 0 {
		t.Fatal("preview must not issue intent")
	}
	flag := regexp.MustCompile(`--confirm-preview=[a-f0-9]{64}`).FindString(err.Error())
	if flag == "" {
		t.Fatal("missing acknowledgement", err)
	}
	confirmed := previewconfirmation.Parse(append(args, flag))
	client.canMutate = false
	if _, err = confirmRepoMutation(nil, "repo.stage", confirmed); err == nil || client.prepared != 1 || client.confirmed != 0 {
		t.Fatal("non-human caller advanced past authority check")
	}
	client.canMutate = true
	intent, err := confirmRepoMutation(nil, "repo.stage", confirmed)
	if err != nil || intent.intentID != "fixture-intent" || client.confirmed != 1 {
		t.Fatalf("reviewed human intent: %+v %v", intent, err)
	}
}
