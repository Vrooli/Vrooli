package installation

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/vrooli/internal/controlplane"
	"github.com/vrooli/vrooli/internal/hostreq"
	"github.com/vrooli/vrooli/internal/operatorstate"
)

// These aliases keep the API projection small while making the control-plane
// operatorstate package the only production writer and evaluator.
type (
	Settings    = operatorstate.Document
	OptInChoice = operatorstate.OptInChoice
)

var (
	Now        = time.Now
	StateRoots *filerouting.RoutedRoots
	// operatorStatePath remains a test seam for existing API fixtures. Normal
	// runtime path resolution is performed by internal/operatorstate.
	SettingsPath = func() (string, error) {
		roots, err := ResolveRoots()
		if err != nil {
			return "", fmt.Errorf("locate operator state: %w", err)
		}
		return filepath.Join(roots.StateRoot, operatorstate.StateFile), nil
	}
)

func UseStateRoots() error {
	path, err := SettingsPath()
	if err != nil {
		return err
	}
	root := filepath.Dir(path)
	StateRoots = filerouting.New(storage.Paths{ConfigDir: root, DataDir: root, CacheDir: root, LogsDir: root, StateDir: root})
	return nil
}

func SettingsStore() *operatorstate.Service {
	roots, _ := ResolveRoots()
	root := roots.RepoRoot
	return operatorstate.New(operatorstate.Config{
		RepoRoot: root, Roots: StateRoots,
		StatePath: func(context.Context) (string, error) { return SettingsPath() },
		Now:       Now,
	})
}

func LoadSettings(ctx context.Context) (Settings, error) {
	return SettingsStore().Load(ctx)
}

func Validate(state Settings) error {
	if err := validateOperatorStateSafeguardConfigs(state); err != nil {
		return err
	}
	if err := validateOperatorStateCapacity(state); err != nil {
		return err
	}
	return validateLockedModes(state)
}

// validateLockedModes keeps what Vrooli itself stands on switched on, whichever
// way the write came in.
func validateLockedModes(state Settings) error {
	root, err := Catalog()
	if err != nil {
		return err
	}
	for name, choice := range state.Scenarios {
		if choice.Mode == "" || choice.Mode == operatorstate.ModeAlwaysOn {
			continue
		}
		model, err := readApp(root, name)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if model.SystemRequired {
			return fmt.Errorf("%s: %w", name, controlplane.ErrLocked)
		}
	}
	return nil
}

func validateOperatorStateCapacity(state Settings) error {
	roots, err := ResolveRoots()
	if err != nil {
		return err
	}
	return operatorstate.ValidateCapacityChoices(roots.RepoRoot, state)
}

func validateOperatorStateSafeguardConfigs(state Settings) error {
	for name, choice := range state.HostSafeguards {
		if len(choice.Config) == 0 {
			continue
		}
		if err := hostreq.ValidateSafeguardConfig(name, choice.Config); err != nil {
			return err
		}
	}
	return nil
}
