package cliinstall

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
)

// AgentServiceRecorded checks one exact service, including manager, name
// and the path of its owned definition. A conflicting entry is never an
// invitation to adopt the service.
func (r InstallRecord) AgentServiceRecorded(expected InstallEntry) (bool, error) {
	if expected.Kind != EntryService || expected.Scope != ScopeAgent ||
		expected.ServiceName == "" || expected.ServiceManager == "" ||
		!filepath.IsAbs(expected.Path) || filepath.Dir(expected.Path) != expected.Prefix {
		return false, errors.New("expected one recorded agent service")
	}
	found := false
	for _, entry := range r.Entries {
		if entry == expected && !found {
			found = true
			continue
		}
		if strings.EqualFold(entry.Path, expected.Path) || entry.Kind == EntryService &&
			entry.ServiceManager == expected.ServiceManager && strings.EqualFold(entry.ServiceName, expected.ServiceName) {
			return false, errors.New("a different installation owns that service or definition")
		}
	}
	return found, nil
}

// ReserveAgentService records ownership before registration. An interrupted
// installation can reuse its reservation, but a matching task or file without
// a reservation belongs to someone else. Check that under the same lock.
func ReserveAgentService(ctx context.Context, home string, expected InstallEntry, verify func(recorded bool) error) error {
	return updateInstallRecord(ctx, home, func(r *InstallRecord) (bool, error) {
		found, err := r.AgentServiceRecorded(expected)
		if err != nil {
			return false, err
		}
		if verify == nil {
			return false, errors.New("the agent service requires an ownership check")
		}
		if err := ctx.Err(); err != nil {
			return false, err
		}
		if err := verify(found); err != nil {
			return false, err
		}
		if found {
			return false, nil
		}
		r.Entries = append(r.Entries, expected)
		return true, nil
	})
}

// RetireAgentService holds the installation record lock until the owner
// confirms the exact native task and its definition have gone. A failed
// effect or a lost reply leaves the entry available for a verified retry.
func RetireAgentService(ctx context.Context, home string, expected InstallEntry, retire func() error) error {
	return updateInstallRecord(ctx, home, func(r *InstallRecord) (bool, error) {
		found, err := r.AgentServiceRecorded(expected)
		if err != nil {
			return false, err
		}
		if !found || retire == nil {
			return false, errors.New("the agent service is not recorded for this account")
		}
		if err := ctx.Err(); err != nil {
			return false, err
		}
		if err := retire(); err != nil {
			return false, err
		}
		i := slices.Index(r.Entries, expected)
		r.Entries = slices.Delete(r.Entries, i, i+1)
		return true, nil
	})
}
