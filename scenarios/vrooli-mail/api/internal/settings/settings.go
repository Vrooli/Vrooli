// Package settings loads the scenario's schema-backed installation policy.
package settings

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/vrooli/scenarioconfig-go"
)

// Policy permits an owner's verified agents to use the named account
// operations. Capability, ownership, binding and send-review checks remain
// separate. A setting does not establish an agent identity or owner.
type Policy struct {
	Revision              int64
	AllowOwnerAgentsRead  bool
	AllowOwnerAgentsDraft bool
}

func ScenarioRoot() (string, error) {
	if dir := strings.TrimSpace(os.Getenv("VROOLI_SCENARIO_DIR")); dir != "" {
		return filepath.Clean(dir), nil
	}
	if root := strings.TrimSpace(os.Getenv("VROOLI_ROOT")); root != "" {
		return filepath.Join(root, "scenarios", "vrooli-mail"), nil
	}
	_, source, _, ok := runtime.Caller(0)
	if !ok || !filepath.IsAbs(source) {
		return "", fmt.Errorf("locate Mail settings: set VROOLI_SCENARIO_DIR")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(source), "../../..")), nil
}

// Load resolves the shared scenario settings contract; malformed settings
// fail startup instead of silently broadening access.
func Load(root string) (Policy, error) {
	values, err := scenarioconfig.Load(filepath.Join(root, ".vrooli", "config.json"), filepath.Join(root, ".vrooli", "config.schema.json"))
	if err != nil {
		return Policy{}, fmt.Errorf("load Mail settings: %w", err)
	}
	read, readOK := values["allow_owner_agents_read"].(bool)
	draft, draftOK := values["allow_owner_agents_draft"].(bool)
	if !readOK || !draftOK {
		return Policy{}, fmt.Errorf("Mail agent access settings are missing or invalid")
	}
	return Policy{AllowOwnerAgentsRead: read, AllowOwnerAgentsDraft: draft}, nil
}
