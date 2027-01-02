package releaseinstall

import (
	"fmt"
	"path/filepath"

	"github.com/vrooli/vrooli/internal/cliinstall"
)

// recordInstall writes explicit installer-created paths into the durable
// ownership ledger so `vrooli uninstall` can remove exactly what this install
// created. Callers name paths; the installer never relies on uninstall-time
// discovery.
func (o Options) recordInstall(entries ...cliinstall.InstallEntry) error {
	if len(entries) == 0 {
		return nil
	}
	for i := range entries {
		entries[i].Path = filepath.Clean(entries[i].Path)
		if entries[i].Prefix == "" {
			entries[i].Prefix = filepath.Dir(entries[i].Path)
		} else {
			entries[i].Prefix = filepath.Clean(entries[i].Prefix)
		}
	}
	if err := cliinstall.RecordInstallEntries(o.Home, entries...); err != nil {
		return fmt.Errorf("record release installation artifacts: %w", err)
	}
	return nil
}
