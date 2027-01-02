package harnessfileownership

import (
	"fmt"
	"os"
	"strings"

	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/safeguards/ownershipapply"
	"github.com/vrooli/vrooli/packages/harness-lifecycle"
)

// Seams. Setup runs as root, and the files belong to the invoking operator.
var (
	homeDir       = config.HomeDir
	rootOwnedList = agentinstall.RootOwnedHarnessPaths
	invokingIDs   = func() (int, int) {
		if uid, gid, ok := hostreqkit.InvokingUserIDs(); ok {
			return uid, gid
		}
		return os.Getuid(), os.Getgid()
	}
	runPrivileged = hostreqkit.RunPrivilegedCommand
)

type handler struct {
	manifest hostreqkit.SafeguardManifest
}

// NewHandler is wired into the runtime registry as "harness_file_ownership".
func NewHandler(manifest hostreqkit.SafeguardManifest) hostreqkit.Handler {
	return handler{manifest: manifest}
}

func (h handler) Name() string           { return h.manifest.Name }
func (h handler) Kind() hostreqspec.Kind { return hostreqspec.KindSafeguard }

func (h handler) Inspect(host hostreqkit.Host, requirement hostreqspec.ResolvedRequirement) hostreqkit.ItemStatus {
	status := hostreqkit.BaseStatus(requirement)
	status.SupportClass = hostreqkit.SupportSupported
	if requirement.Manual {
		status.SupportClass = hostreqkit.SupportManualOnly
		status.ExecutionState = hostreqkit.ExecutionManualActionRequired
		return status
	}
	if host.OS == string(hostreqspec.PlatformWindows) {
		status.SupportClass = hostreqkit.SupportNotApplicable
		status.ExecutionState = hostreqkit.ExecutionNotApplicable
		status.Notes = append(status.Notes, "not applicable: Windows installs have no root-owned file case")
		return status
	}
	home, err := homeDir()
	if err != nil {
		return hostreqkit.InvalidConfigStatus(requirement, err.Error())
	}
	owned, err := rootOwnedList(home)
	if err != nil {
		return hostreqkit.InvalidConfigStatus(requirement, err.Error())
	}
	if len(owned) > 0 {
		status.Notes = append(status.Notes, "root-owned coding-agent files block updates: "+describe(owned))
		return status
	}
	status.Applied = true
	status.ExecutionState = hostreqkit.ExecutionAlreadyPresent
	status.Notes = append(status.Notes, "coding-agent files belong to the operator")
	return status
}

func (h handler) Apply(_ hostreqkit.Host, status hostreqkit.ItemStatus, opts hostreqkit.EnsureOptions) (hostreqkit.ItemStatus, error) {
	return ownershipapply.Apply(status, opts, func() ([]string, error) {
		home, err := homeDir()
		if err != nil {
			return nil, err
		}
		return rootOwnedList(home)
	}, invokingIDs, runPrivileged, ownershipapply.Policy{
		Mode: "-h", Description: "coding-agent files", FormatPaths: describe,
	})
}

func describe(paths []string) string {
	const shown = 8
	if len(paths) <= shown {
		return strings.Join(paths, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(paths[:shown], ", "), len(paths)-shown)
}
