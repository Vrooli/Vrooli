package catalog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"

	"brand-manager/internal/workspace"
	"github.com/vrooli/repo-contract-go/brandlock"
)

func (a *App) checkVersion(root *os.Root) error {
	verifyErr := brandlock.Verify(root.Name())
	// Verify reads the deployed pin itself. A concurrent delivery could have
	// replaced the service manifest since this inspection began.
	if current, err := readInput(root, ".vrooli/service.json"); err != nil || !bytes.Equal(current, a.service) {
		return errors.New("service.json changed during inspection. Refresh the checks.")
	}
	if verifyErr != nil {
		a.answer("ver", false, "", verifyErr.Error(), false)
		return nil
	}
	if a.Brand == "" {
		a.skip("ver", "No approved brand linked")
		return nil
	}
	legacy := a.Version == 0
	a.VerifiedLock = !legacy
	if legacy {
		m, _ := a.page.manifest["_brand"].(map[string]any)
		if n, ok := m["version"].(float64); ok && text(m, "slug") == a.Brand {
			a.Version = int(n)
		}
	}
	latest, err := a.latestVersion(legacy)
	if err != nil {
		return fmt.Errorf("read approval: %w", err)
	}
	a.compareVersion(latest, legacy)
	return nil
}

func (a *App) compareVersion(latest int, legacy bool) {
	if latest < 1 {
		a.skip("ver", "No approved version available for comparison")
		return
	}
	if a.Version != latest {
		file := ".vrooli/service.json"
		if legacy && a.page.manifestPath != "" {
			file = a.page.manifestPath
		}
		a.finding("ver", file, fmt.Sprintf("App version %d, approved version %d", a.Version, latest), false)
		return
	}
	if legacy {
		a.skip("ver", "No file hashes recorded yet")
		return
	}
	a.answer("ver", true, fmt.Sprintf("Version %d, as approved", a.Version), "", false)
}

func (a *App) latestVersion(legacy bool) (int, error) {
	data, err := workspace.Approved(a.Brand, 0)
	// Older declarations may use a slug. Migrated designs are keyed by
	// their assigned scenario, so require the recorded association.
	fallback := legacy && errors.Is(err, os.ErrNotExist) && a.Scenario != a.Brand
	if fallback {
		data, err = workspace.Approved(a.Scenario, 0)
	}
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var latest struct {
		Ver  int
		Apps []string
	}
	if err = json.Unmarshal(data, &latest); err != nil {
		return 0, err
	}
	if latest.Ver < 1 {
		return 0, errors.New("approval has no valid version")
	}
	if fallback && !slices.Contains(latest.Apps, a.Scenario) {
		return 0, nil
	}
	return latest.Ver, nil
}
