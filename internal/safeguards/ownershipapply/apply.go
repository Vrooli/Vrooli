package ownershipapply

import (
	"fmt"

	"github.com/vrooli/vrooli/internal/hostreqkit"
)

const unknownOwner = "refusing to hand files to root: no invoking user is known; run through sudo from your own account"

type Policy struct {
	Mode        string
	Description string
	FormatPaths func([]string) string
}

type Run func(string, string, []string, hostreqkit.EnsureOptions) error

// Apply owns common setup ownership transitions. The scanner and policy keep
// path discovery and command details with each safeguard.
func Apply(status hostreqkit.ItemStatus, opts hostreqkit.EnsureOptions, rescan func() ([]string, error), ids func() (int, int), run Run, policy Policy) (hostreqkit.ItemStatus, error) {
	switch status.SupportClass {
	case hostreqkit.SupportUnsupported:
		status.ExecutionState = hostreqkit.ExecutionUnsupported
		return status, nil
	case hostreqkit.SupportNotApplicable:
		status.ExecutionState = hostreqkit.ExecutionNotApplicable
		return status, nil
	case hostreqkit.SupportManualOnly:
		status.ExecutionState = hostreqkit.ExecutionManualActionRequired
		return status, nil
	}
	if status.Applied {
		status.ExecutionState = hostreqkit.ExecutionAlreadyPresent
		return status, nil
	}
	paths, err := rescan()
	if err != nil {
		return status, err
	}
	if opts.DryRun {
		status.ExecutionState = hostreqkit.ExecutionWouldApply
		status.Notes = append(status.Notes, "would change ownership of: "+policy.FormatPaths(paths))
		return status, nil
	}
	if len(paths) == 0 {
		status.Applied = true
		status.ExecutionState = hostreqkit.ExecutionAlreadyPresent
		return status, nil
	}
	uid, gid := ids()
	if uid == 0 {
		status.ExecutionState = hostreqkit.ExecutionFailed
		status.Notes = append(status.Notes, unknownOwner)
		return status, nil
	}
	args := []string{policy.Mode, fmt.Sprintf("%d:%d", uid, gid)}
	args = append(args, paths...)
	if err := run(opts.SudoMode, "chown", args, opts); err != nil {
		status.ExecutionState = hostreqkit.ExecutionFailed
		status.Notes = append(status.Notes, fmt.Sprintf("chown %s failed: %v", policy.Description, err))
		return status, nil
	}
	status.Applied = true
	status.ExecutionState = hostreqkit.ExecutionApplied
	status.Notes = append(status.Notes, "handed back to the operator: "+policy.FormatPaths(paths))
	return status, nil
}
