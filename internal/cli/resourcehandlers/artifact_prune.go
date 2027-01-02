package resourcehandlers

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/vrooli/vrooli/internal/cli/commandtree"
	"github.com/vrooli/vrooli/internal/cli/resourcecli"
	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/cliout"
	"github.com/vrooli/vrooli/internal/resources"
)

// resourceArtifactPruneHandler previews artifact version retention by default
// and deletes only with --apply.
func resourceArtifactPruneHandler[C any](deps rootcli.HandlerDeps[C]) rootcli.ResourceHandler[C] {
	return func(ctx C, controller *resources.Controller, args []string) error {
		parsed, err := commandtree.ParseArgs("resource acquisition prune", resourcecli.AcquisitionCommandHelpText(resourcecli.AcquisitionCommandPrune), resourcecli.AcquisitionPruneArgs(), args)
		if err != nil {
			if commandtree.HandleHelp(deps.Stdout(ctx), err) {
				return nil
			}
			return err
		}
		if len(parsed.Positionals) > 1 {
			return rootcli.UsageErrorf("resource acquisition prune", "resource acquisition prune accepts at most one resource name")
		}
		opts := resources.ArtifactRetentionOptions{KeepPrevious: resources.DefaultArtifactKeepPrevious, Apply: parsed.HasFlag("--apply")}
		opts.ApplyComposeDuplicates = parsed.HasFlag("--apply-compose-duplicates")
		opts.StaleCompose = parsed.HasFlag("--stale-compose")
		opts.ApplyStaleCompose = parsed.HasFlag("--apply-stale-compose")
		if (opts.StaleCompose || opts.ApplyStaleCompose) && (len(parsed.Positionals) != 1 || strings.TrimSpace(parsed.Positionals[0]) == "" || opts.Apply || opts.ApplyComposeDuplicates || opts.StaleCompose && opts.ApplyStaleCompose) {
			return rootcli.UsageErrorf("resource acquisition prune", "select one compose mode and one resource")
		}
		if opts.ApplyComposeDuplicates && (opts.Apply || len(parsed.Positionals) != 1) {
			return rootcli.UsageErrorf("resource acquisition prune", "--apply-compose-duplicates requires one resource name and cannot be combined with --apply")
		}
		if parsed.HasFlag("--keep-previous") {
			keep, err := strconv.Atoi(parsed.FlagValue("--keep-previous"))
			if err != nil || keep < 0 {
				return rootcli.UsageErrorf("resource acquisition prune", "--keep-previous requires a non-negative integer")
			}
			opts.KeepPrevious = keep
		}
		names := make([]string, 0, 1)
		if len(parsed.Positionals) == 1 && strings.TrimSpace(parsed.Positionals[0]) != "" {
			names = append(names, strings.TrimSpace(parsed.Positionals[0]))
		} else {
			items, err := controller.Discover()
			if err != nil {
				return err
			}
			for _, item := range items {
				manifest, err := controller.LoadManifest(filepath.Join(controller.Root, "resources", item.Name, "resource.json"))
				if err == nil && manifest.ManagedService != nil && manifest.ManagedService.Acquisition != nil {
					names = append(names, item.Name)
				}
			}
		}
		plans := make([]resources.ArtifactRetentionPlan, 0, len(names))
		for _, name := range names {
			plan, err := controller.PruneManagedServiceArtifacts(name, opts)
			if err != nil {
				return err
			}
			if opts.StaleCompose || opts.ApplyStaleCompose || len(plan.Versions) > 0 || len(plan.ComposeDuplicates) > 0 || plan.ComposeDuplicatesApplied {
				plans = append(plans, plan)
			}
		}
		if parsed.HasFlag("--json") || (deps.Globals != nil && deps.Globals(ctx).JSON) {
			return json.NewEncoder(deps.Stdout(ctx)).Encode(plans)
		}
		return writeArtifactRetentionPlans(deps.Stdout(ctx), plans, opts.Apply)
	}
}

func writeArtifactRetentionPlans(w io.Writer, plans []resources.ArtifactRetentionPlan, applied bool) error {
	var rows [][]string
	var total int64
	for _, plan := range plans {
		if plan.StaleCompose {
			verb := "would remove"
			if plan.Applied {
				verb = "removed"
			}
			_, err := fmt.Fprintf(w, "%s %s %d obsolete compose cache entries (%s)\n", plan.Resource, verb, len(plan.StalePaths), artifactBytes(plan.ReclaimableBytes))
			return err
		}
		if plan.ComposeDuplicatesApplied {
			_, err := fmt.Fprintf(w, "%s removed %d verified duplicate compose entries (%s reclaimable allocated file bytes)\n", plan.Resource, len(plan.ComposeDuplicates), artifactBytes(plan.ComposeRemovedBytes))
			return err
		}
		for _, version := range plan.Versions {
			decision := "keep"
			if !version.Keep {
				decision = "remove"
				if version.Removed {
					decision = "removed"
				}
			}
			rows = append(rows, []string{plan.Resource, version.Version, artifactBytes(version.Bytes), decision, version.Reason})
		}
		if applied {
			total += plan.RemovedBytes
		} else {
			total += plan.ReclaimableBytes
		}
	}
	if err := cliout.RenderTable(w, []string{"RESOURCE", "VERSION", "SIZE", "DECISION", "REASON"}, rows); err != nil {
		return err
	}
	if applied {
		_, err := fmt.Fprintf(w, "removed %s of superseded artifact versions\n", artifactBytes(total))
		return err
	}
	for _, plan := range plans {
		if len(plan.ComposeDuplicates) > 0 {
			if _, err := fmt.Fprintf(w, "%s has %d verified duplicate compose entries (%s); this preview does not schedule their removal\n", plan.Resource, len(plan.ComposeDuplicates), artifactBytes(plan.ComposeDuplicateBytes)); err != nil {
				return err
			}
		}
	}
	_, err := fmt.Fprintf(w, "dry run: %s reclaimable; re-run with --apply to remove\n", artifactBytes(total))
	return err
}

func artifactBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%dB", n)
	}
	value, suffix := float64(n), "KMGTP"
	i := -1
	for value >= unit && i < len(suffix)-1 {
		value /= unit
		i++
	}
	return fmt.Sprintf("%.1f%ciB", value, suffix[i])
}
