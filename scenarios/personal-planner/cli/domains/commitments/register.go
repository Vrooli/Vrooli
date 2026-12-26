package commitments

import (
	"fmt"

	"github.com/vrooli/cli-core/cliapp"
	commitmentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/commitments"

	"personal-planner/cli/internal/protobind"
)

// Commands whose request is exactly their flags use cli-core's
// descriptor-driven bindings, keeping manifest flags and proto fields coupled.
var (
	generatedMethods = []string{"GetCommitmentWorkLinks", "ReplaceCommitmentWorkLinks", "LinkCommitment", "ResolveUpstreamChange", "ListCommitmentsForWork"}
	readMethods      = map[string]bool{"GetCommitmentWorkLinks": true, "ListCommitmentsForWork": true}
)

const GroupName = "commitments"

func Register(app *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	h := newHandlers(app)
	bindings := map[string]cliapp.PrimitiveHandler{
		"CommitmentsService.ListCommitments":         cliapp.ProtoList(h.listCall, h.listReport),
		"CommitmentsService.ListCommitmentRevisions": cliapp.ProtoList(h.revisionsCall, h.revisionsReport),
		"CommitmentsService.CreateCommitment":        cliapp.ProtoMutation(h.createCall, h.createReport),
		"CommitmentsService.UpdateCommitmentState":   cliapp.ProtoMutation(h.stateCall, h.stateReport),
		"CommitmentsService.ReviseCommitment":        cliapp.ProtoMutation(h.reviseCall, h.reviseReport),
	}
	service := commitmentsv1.File_personal_planner_v1_commitments_commitments_proto.Services().ByName("CommitmentsService").FullName()
	if err := protobind.Bind(app, service, bindings, generatedMethods, readMethods); err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("commitments: %w", err)
	}
	group, err := cliapp.LoadFromManifestPrimitives(manifest, GroupName, bindings)
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("commitments: load from manifest: %w", err)
	}
	return group, nil
}
