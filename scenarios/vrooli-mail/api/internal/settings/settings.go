// Package settings loads the scenario's schema-backed installation policy.
package settings

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/vrooli/scenarioconfig-go"
)

// Policy permits an owner's verified agents to use the named account
// operations. Capability, ownership, binding and send-review checks remain
// separate. A setting does not establish an agent identity or owner.
//
// Access is time-bounded: an enabled boolean with a deadline in the past
// denies agent access without discarding the owner's intent, so the deadline
// alone can move access in or out. A zero deadline means no time bound.
type Policy struct {
	Revision                  int64
	AllowOwnerAgentsRead      bool
	AllowOwnerAgentsDraft     bool
	AllowOwnerAgentsReadCodes bool
	ReadExpiresAtUnix         int64
	DraftExpiresAtUnix        int64
	ReadCodesExpiresAtUnix    int64
}

// ReadAllowed reports whether installation-wide agent read is enabled and,
// when time-bounded, still inside its deadline.
func (p Policy) ReadAllowed(now time.Time) bool {
	return p.AllowOwnerAgentsRead && withinDeadline(p.ReadExpiresAtUnix, now)
}

// DraftAllowed reports whether installation-wide agent draft access is enabled
// and, when time-bounded, still inside its deadline.
func (p Policy) DraftAllowed(now time.Time) bool {
	return p.AllowOwnerAgentsDraft && withinDeadline(p.DraftExpiresAtUnix, now)
}

// ReadCodesAllowed reports whether the separate verification-code permission is
// enabled and still inside its deadline. Reading codes also requires message
// read access; this permission never implies mailbox read by itself.
func (p Policy) ReadCodesAllowed(now time.Time) bool {
	return p.AllowOwnerAgentsReadCodes && withinDeadline(p.ReadCodesExpiresAtUnix, now)
}

func withinDeadline(expiresAtUnix int64, now time.Time) bool {
	return expiresAtUnix == 0 || now.Unix() < expiresAtUnix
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
	readCodes, ok := values["allow_owner_agents_read_codes"].(bool)
	if !ok {
		return Policy{}, fmt.Errorf("Mail verification-code access setting is missing or invalid")
	}
	readExpires, err := optionalUnixSeconds(values["agent_read_expires_at_unix"])
	if err != nil {
		return Policy{}, fmt.Errorf("Mail agent read deadline: %w", err)
	}
	draftExpires, err := optionalUnixSeconds(values["agent_draft_expires_at_unix"])
	if err != nil {
		return Policy{}, fmt.Errorf("Mail agent draft deadline: %w", err)
	}
	readCodesExpires, err := optionalUnixSeconds(values["agent_read_codes_expires_at_unix"])
	if err != nil {
		return Policy{}, fmt.Errorf("Mail agent verification-code deadline: %w", err)
	}
	return Policy{
		AllowOwnerAgentsRead:      read,
		AllowOwnerAgentsDraft:     draft,
		AllowOwnerAgentsReadCodes: readCodes,
		ReadExpiresAtUnix:         readExpires,
		DraftExpiresAtUnix:        draftExpires,
		ReadCodesExpiresAtUnix:    readCodesExpires,
	}, nil
}

// optionalUnixSeconds accepts the JSON number forms the settings loader can
// produce and rejects negative or non-numeric values rather than silently
// widening access.
func optionalUnixSeconds(value any) (int64, error) {
	switch v := value.(type) {
	case nil:
		return 0, nil
	case float64:
		if v < 0 || v != float64(int64(v)) {
			return 0, fmt.Errorf("must be a non-negative whole number of seconds")
		}
		return int64(v), nil
	case int64:
		if v < 0 {
			return 0, fmt.Errorf("must be a non-negative whole number of seconds")
		}
		return v, nil
	case int:
		if v < 0 {
			return 0, fmt.Errorf("must be a non-negative whole number of seconds")
		}
		return int64(v), nil
	default:
		return 0, fmt.Errorf("must be a non-negative whole number of seconds")
	}
}
