package domains

import (
	"deployment-manager/cli/domains/approvals"
	"deployment-manager/cli/domains/deployments"
	"deployment-manager/cli/domains/evidence"
	"deployment-manager/cli/domains/profiles"
	"deployment-manager/cli/domains/readiness"
	"deployment-manager/cli/domains/releases"
	"deployment-manager/cli/domains/secrets"
	sourcebuilddomain "deployment-manager/cli/domains/sourcebuild"

	"github.com/vrooli/cli-core/cliapp"
)

func CommandGroups(app *cliapp.ScenarioApp, raw []byte) []cliapp.CommandGroup {
	m, err := cliapp.ParseManifest(raw)
	if err != nil {
		panic(err)
	}
	api := streetAPI{app}
	business := bindStreet(m, "business", handlers{"money": api.money})
	return []cliapp.CommandGroup{
		{Title: "Business", Commands: business.Subcommands},
		profiles.Register(app),
		deployments.Register(app),
		approvals.Register(app),
		sourcebuilddomain.Register(app),
	}
}

func SubcommandGroups(app *cliapp.ScenarioApp, manifest []byte) []cliapp.SubcommandGroup {
	evidenceGroup, err := evidence.Register(app, manifest)
	if err != nil {
		panic(err)
	}
	profilesGroup, err := profiles.RegisterConnect(app, manifest)
	if err != nil {
		panic(err)
	}
	readinessGroup, err := readiness.RegisterConnect(app, manifest)
	if err != nil {
		panic(err)
	}
	waiverGroup, err := readiness.RegisterWaivers(app, manifest)
	if err != nil {
		panic(err)
	}
	releaseGroup, err := releases.Register(app, manifest)
	if err != nil {
		panic(err)
	}
	m, err := cliapp.ParseManifest(manifest)
	if err != nil {
		panic(err)
	}
	groups := []cliapp.SubcommandGroup{evidenceGroup, profilesGroup, readinessGroup, waiverGroup, releaseGroup, secrets.Register(app, m)}
	return append(groups, streetAPI{app}.groups(m)...)
}
