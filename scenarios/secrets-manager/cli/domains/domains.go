package domains

import (
	"secrets-manager/cli/domains/access"
	"secrets-manager/cli/domains/agents"
	"secrets-manager/cli/domains/authorization"
	"secrets-manager/cli/domains/backup"
	"secrets-manager/cli/domains/broker"
	"secrets-manager/cli/domains/browser"
	"secrets-manager/cli/domains/checkup"
	"secrets-manager/cli/domains/credentials"
	"secrets-manager/cli/domains/descriptors"
	"secrets-manager/cli/domains/keyring"
	"secrets-manager/cli/domains/nodedelivery"
	"secrets-manager/cli/domains/overview"
	"secrets-manager/cli/domains/resources"
	"secrets-manager/cli/domains/scenarios"
	"secrets-manager/cli/domains/vault"

	"github.com/vrooli/cli-core/cliapp"
)

func CommandGroups(core *cliapp.ScenarioApp) []cliapp.CommandGroup {
	return []cliapp.CommandGroup{
		overview.Register(core),
	}
}

func SubcommandGroups(core *cliapp.ScenarioApp, manifest []byte) []cliapp.SubcommandGroup {
	return []cliapp.SubcommandGroup{
		resources.Register(core),
		scenarios.Register(core),
		authorization.Register(core),
		access.Register(core),
		agents.Register(core),
		checkup.Register(core),
		credentials.Register(core),
		nodedelivery.Register(core),
		descriptors.Register(core),
		backup.Register(core),
		broker.Register(core, manifest),
		browser.Register(core, manifest),
		keyring.Register(core),
		vault.Register(core),
	}
}
