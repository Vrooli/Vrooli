package domains

import (
	"channel-manager/cli/domains/channelmanager"
	_ "github.com/vrooli/vrooli/packages/proto/gen/go/channel-manager/v1/channelmanager"

	"github.com/vrooli/cli-core/cliapp"
)

// CommandGroups aggregates flat command groups from domain packages.
//
// Keep app.go focused on CLI metadata and cli-core wiring. As the scenario
// grows, add domains like domains/tasks or domains/projects and append their
// registrations here. For greenfield scenarios, domain packages are the
// default architecture; do not treat flat command files as the long-term plan.
func CommandGroups(core *cliapp.ScenarioApp) []cliapp.CommandGroup {
	_ = core
	return nil
}

// Release commands share the generated contract with Content Desk and the
// operator interface. Draft and maintenance commands retain the REST client.
func SubcommandGroups(core *cliapp.ScenarioApp, manifest []byte) ([]cliapp.SubcommandGroup, error) {
	release, err := cliapp.LoadProtoGroupFromManifest(core, "vrooli.channel_manager.v1.channelmanager.ChannelManagerService", manifest, "release", cliapp.ProtoBindingOptions{})
	if err != nil {
		return nil, err
	}
	return []cliapp.SubcommandGroup{channelmanager.Register(core), release}, nil
}
