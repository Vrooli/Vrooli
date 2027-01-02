package analyze

import "github.com/vrooli/cli-core/cliapp"

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	h := newHandlers(core)
	return cliapp.LoadFromManifestWithHandlerFamilies(manifest, GroupName, map[string]func(cliapp.RunContext) error{"AnalysisService.ListAnalysisOperations": h.list},
		map[string]cliapp.ManifestHandlerFamily{"analyze": func(operation string) (func(cliapp.RunContext) error, bool) { return h.run(operation), true }})
}
