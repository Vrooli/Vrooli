package hosthandlers

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	artifactsapp "github.com/vrooli/vrooli/internal/app/artifacts"
	"github.com/vrooli/vrooli/internal/cli/rootcli"
	"github.com/vrooli/vrooli/internal/cliout"
)

func runHostArtifacts(runCtx cliapp.RunContext, parent *rootcli.CommandContext) error {
	return runHostArtifactsWith(runCtx, parent, artifactsapp.Service{Root: parent.Root})
}

func runHostArtifactsWith(runCtx cliapp.RunContext, parent *rootcli.CommandContext, service artifactsapp.Service) error {
	const command = "host artifacts"
	action := strings.ToLower(strings.TrimSpace(runCtx.Positional("action")))
	cache := strings.TrimSpace(runCtx.Flag("cache"))
	keep := artifactsapp.DefaultKeep
	if value := strings.TrimSpace(runCtx.Flag("keep")); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 {
			return rootcli.UsageErrorf(command, "--keep requires a positive integer")
		}
		keep = parsed
	}
	jsonOutput := parent.Globals.JSON || runCtx.JSON()
	out := runCtx.Stdout()
	ctx := parent.OperationContext()

	switch action {
	case "status":
		status, err := service.Status(ctx, cache, keep)
		if err != nil {
			return err
		}
		if jsonOutput {
			return cliout.WriteJSONValue(out, status)
		}
		return renderArtifactStatus(out, status)
	case "plan":
		plan, err := service.Plan(ctx, artifactsapp.PlanOptions{Cache: cache, Keep: keep})
		if err != nil {
			return err
		}
		if jsonOutput {
			return cliout.WriteJSONValue(out, plan)
		}
		return renderArtifactPlan(out, plan, plan.ReclaimableBytes > 0)
	case "prune":
		if runCtx.BoolFlag("dry-run") && runCtx.BoolFlag("apply") {
			return rootcli.UsageErrorf(command, "--dry-run and --apply are mutually exclusive")
		}
		if runCtx.BoolFlag("apply") {
			receipt, err := service.Reclaim(ctx, artifactsapp.ReclaimOptions{Cache: cache, Keep: keep})
			if err != nil {
				return err
			}
			if jsonOutput {
				return cliout.WriteJSONValue(out, receipt)
			}
			return renderArtifactReceipt(out, receipt)
		}
		plan, err := service.Plan(ctx, artifactsapp.PlanOptions{Cache: cache, Keep: keep})
		if err != nil {
			return err
		}
		if jsonOutput {
			return cliout.WriteJSONValue(out, plan)
		}
		return renderArtifactPlan(out, plan, false)
	case "reclaim":
		maxBytes, err := parseOptionalInt(runCtx.Flag("max-bytes"))
		if err != nil {
			return rootcli.UsageErrorf(command, "--max-bytes: %v", err)
		}
		var budget time.Duration
		if value := strings.TrimSpace(runCtx.Flag("time-budget")); value != "" {
			if budget, err = time.ParseDuration(value); err != nil || budget <= 0 {
				return rootcli.UsageErrorf(command, "--time-budget must be a positive duration such as 40s")
			}
		}
		receipt, err := service.Reclaim(ctx, artifactsapp.ReclaimOptions{
			Cache: cache, Keep: keep, Token: strings.TrimSpace(runCtx.Flag("token")),
			MaxBytes: maxBytes, TimeBudget: budget,
		})
		if err != nil {
			return err
		}
		if jsonOutput {
			return cliout.WriteJSONValue(out, receipt)
		}
		return renderArtifactReceipt(out, receipt)
	default:
		return rootcli.UsageErrorf(command, "the action must be status, plan, prune, or reclaim")
	}
}

func renderArtifactStatus(out io.Writer, status artifactsapp.Status) error {
	rows := [][]string{
		{"root", status.Root},
		{"budget", humanBytes(status.BudgetBytes)},
		{"store", humanBytes(status.StoreBytes)},
		{"reclaimable", humanBytes(status.ReclaimableBytes)},
	}
	for _, store := range status.Stores {
		detail := store.Detail
		if store.BlockedReason != "" {
			detail = "blocked: " + store.BlockedReason
		}
		rows = append(rows, []string{store.ID, humanBytes(store.StoreBytes), humanBytes(store.ReclaimableBytes), detail})
	}
	return cliout.WriteSection(out, cliout.Section{Headers: []string{"store", "bytes", "reclaimable", "detail"}, Rows: rows})
}

func renderArtifactPlan(out io.Writer, plan artifactsapp.Plan, dryRun bool) error {
	rows := [][]string{
		{"root", plan.Cache},
		{"budget", humanBytes(plan.BudgetBytes)},
		{"store", humanBytes(plan.StoreBytes)},
		{"reclaimable", humanBytes(plan.ReclaimableBytes)},
	}
	if plan.Token != "" {
		rows = append(rows, []string{"token", plan.Token})
	}
	if plan.BlockedReason != "" {
		rows = append(rows, []string{"blocked", plan.BlockedReason})
	}
	for _, store := range plan.Stores {
		detail := store.Detail
		if store.BlockedReason != "" {
			detail = "blocked: " + store.BlockedReason
		}
		rows = append(rows, []string{store.ID, humanBytes(store.StoreBytes), humanBytes(store.ReclaimableBytes), detail})
	}
	if err := cliout.WriteSection(out, cliout.Section{Headers: []string{"store", "bytes", "reclaimable", "detail"}, Rows: rows}); err != nil {
		return err
	}
	if !dryRun {
		_, err := fmt.Fprintln(out, "dry run: nothing was removed; re-run `vrooli host artifacts prune --apply` to remove the reported artifacts")
		return err
	}
	return nil
}

func renderArtifactReceipt(out io.Writer, receipt artifactsapp.Receipt) error {
	rows := [][]string{
		{"root", receipt.Cache},
		{"result", receipt.StopReason},
		{"freed", humanBytes(receipt.FreedBytes)},
		{"removed", strconv.Itoa(receipt.RemovedEntries)},
	}
	if receipt.BlockedReason != "" {
		rows = append(rows, []string{"blocked", receipt.BlockedReason})
	}
	for _, store := range receipt.Receipts {
		detail := store.Detail
		if store.BlockedReason != "" {
			detail = "blocked: " + store.BlockedReason
		}
		rows = append(rows, []string{store.ID, humanBytes(store.FreedBytes), strconv.Itoa(store.RemovedEntries), detail})
	}
	return cliout.WriteSection(out, cliout.Section{Headers: []string{"store", "freed", "removed", "detail"}, Rows: rows})
}
