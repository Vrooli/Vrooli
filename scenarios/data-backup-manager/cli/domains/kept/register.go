// Package kept is the CLI of kept copies: one folder, kept for some days,
// checked file by file, and restored into a folder.
package kept

import (
	"fmt"

	"github.com/vrooli/cli-core/cliapp"
)

// GroupName is the manifest group this package owns.
const GroupName = "kept"

// Register builds the group from the embedded manifest.
func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	h := newHandlers(core)
	group, err := cliapp.LoadFromManifest(manifest, GroupName, map[string]func(cliapp.RunContext) error{
		"KeptService.CheckKeptRoom":   h.check,
		"KeptService.KeepFolder":      h.keep,
		"KeptService.GetKeptCopy":     h.get,
		"KeptService.ListKeptCopies":  h.list,
		"KeptService.RestoreKeptCopy": h.restore,
		"KeptService.GetKeptRestore":  h.getRestore,
		"KeptService.LetGoKeptCopy":   h.letGo,
	})
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("kept: load from manifest: %w", err)
	}
	return group, nil
}
