// Package components is the CLI's component-registry surface. Mirrors
// the API's Connect-RPC ComponentsService. Command surface loads from
// cli/manifest.json via cliapp.LoadFromManifest.
package components

import (
	"fmt"

	"github.com/vrooli/cli-core/cliapp"
	componenttestsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/componenttests"
)

const GroupName = "components"

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	h := newHandlers(core)
	bindings := map[string]cliapp.PrimitiveHandler{
		"ComponentAuthoringService.RetireComponent":          cliapp.ProtoMutationOutcome(h.retireCall, h.retireReport, retireOutcome),
		"ComponentsService.ListComponents":                   cliapp.ProtoList(h.listCall, h.listReport),
		"ComponentsService.GetComponent":                     cliapp.ProtoList(h.getCall, h.getReport),
		"ComponentAuthoringService.IngestComponent":          cliapp.ProtoMutation(h.ingestCall, h.ingestReport),
		"ComponentAuthoringService.BeginComponentVersion":    cliapp.ProtoMutation(h.versionBeginCall, h.versionBeginReport),
		"VersionLifecycleService.CleanupDraft":               cliapp.ProtoMutationOutcome(h.discardCall, h.discardReport, discardOutcome),
		"ComponentAuthoringService.CheckComponentVersion":    cliapp.ProtoListOutcome(h.versionCheckCall, h.versionCheckReport, versionCheckOutcome),
		"ComponentAuthoringService.PublishComponentVersion":  cliapp.ProtoMutation(h.versionPublishCall, h.versionPublishReport),
		"ComponentAuthoringService.UpdateComponentContent":   cliapp.ProtoMutation(h.contentSetCall, h.contentSetReport),
		"ComponentAuthoringService.DeleteComponentContent":   cliapp.ProtoMutation(h.contentDeleteCall, h.contentDeleteReport),
		"ComponentAuthoringService.GenerateComponentStories": cliapp.ProtoMutation(h.storyGenerateCall, h.storyGenerateReport),
		"ComponentAuthoringService.UpdateComponentManifest":  cliapp.ProtoMutation(h.manifestUpdateCall, h.manifestUpdateReport),
		"ComponentTestsService.RunComponentTest": cliapp.ProtoMutationOutcome(h.testCall, h.testReport, func(_ cliapp.OperationContext, resp *componenttestsv1.RunComponentTestResponse) error {
			return testOutcome(resp)
		}),
		"index":               {Run: h.index},
		"draft-publish-batch": {Run: h.versionPublishBatch},
		"ComponentTestsService.SweepComponentTests": cliapp.ProtoListOutcome(h.sweepCall, func(_ cliapp.OperationContext, msg *componenttestsv1.SweepComponentTestsResponse) cliapp.ListReport {
			return sweepListReport(msg.GetSweep(), msg.GetJoined())
		}, func(resp *componenttestsv1.SweepComponentTestsResponse) error { return sweepOutcome(resp.GetSweep()) }),
		"ComponentTestsService.GetComponentTestSweep": cliapp.ProtoList(h.sweepStatusCall, func(_ cliapp.OperationContext, msg *componenttestsv1.GetComponentTestSweepResponse) cliapp.ListReport {
			return sweepListReport(msg.GetSweep(), false)
		}),
		"ComponentTestsService.CancelComponentTestSweep": cliapp.ProtoMutation(h.sweepCancelCall, func(_ cliapp.OperationContext, msg *componenttestsv1.CancelComponentTestSweepResponse) cliapp.MutationReport {
			status := msg.GetSweep()
			return cliapp.MutationReport{Result: []string{sweepProgressLine(status)}, NextCommand: sweepHints(status)}
		}),
		// Local binding: the manifest declares this command with
		// binding.kind "local" and no handler name, so the loader keys it by
		// the command name. It must be registered here like any other — a
		// manifest command with no entry in this map is a startup panic, not
		// a missing subcommand.
	}
	group, err := cliapp.LoadFromManifestPrimitives(manifest, GroupName, bindings)
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("components: load from manifest: %w", err)
	}
	return group, nil
}
