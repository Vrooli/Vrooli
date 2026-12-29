package capacitycli

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"

	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	engine "github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/cliout"
)

func RenderFit(w io.Writer, format cliout.Format, resp engine.FitVerdict) error {
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error { return cliout.WriteJSON(w, resp) }, func(w io.Writer) error {
		_, _ = fmt.Fprintf(w, "%s: static=%s reserve=%s usable=%s proposed=%s host=%s\n", resp.Verdict, humanBytes(resp.StaticBytes), humanBytes(resp.ReserveBytes), humanBytes(resp.AvailableBytes), humanBytes(resp.ProposedTotalBytes), resp.HostSource)
		for _, item := range resp.Unrunnable {
			_, _ = fmt.Fprintf(w, "  unrunnable %s: %s\n", item.Resource, item.Reason)
		}
		for _, item := range resp.Proposal {
			_, _ = fmt.Fprintf(w, "  propose %s %s %s -> %s (%s)\n", item.Resource, item.Change, item.From, item.To, humanBytes(item.DeltaBytes))
		}
		return nil
	})
}

// RenderClaim renders a claim admission result.
func RenderClaim(w io.Writer, format cliout.Format, resp capacityapp.ClaimOutput) error {
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error { return cliout.WriteJSON(w, resp) }, func(w io.Writer) error {
		v := resp.Verdict
		if resp.Claim.ClaimID == "" {
			_, err := fmt.Fprintf(w, "no claim recorded\n  verdict: %s\n  reason: %s\n", v.Kind, v.Reason)
			return err
		}
		_, _ = fmt.Fprintf(w, "claim %s\n  recorded: %s  amount: %s\n", resp.Claim.ClaimID, resp.Claim.Status, humanAmount(resp.Claim.ResourceKind, resp.Claim.AmountBytes))
		_, _ = fmt.Fprintf(w, "  verdict: %s", v.Kind)
		if v.Step != "" {
			_, _ = fmt.Fprintf(w, " (step %s)", v.Step)
		}
		_, _ = fmt.Fprintf(w, "  recommended: %s\n", humanAmount(resp.Claim.ResourceKind, v.GrantedBytes))
		_, _ = fmt.Fprintf(w, "  owner: %s/%s  priority: %s  enforce: %s\n", resp.Claim.OwnerKind, resp.Claim.OwnerID, resp.Claim.PriorityTier, resp.Enforce)
		if v.Reason != "" {
			_, _ = fmt.Fprintf(w, "  reason: %s\n", v.Reason)
		}
		for _, warn := range v.Warnings {
			_, _ = fmt.Fprintf(w, "  ⚠ %s\n", warn)
		}
		return nil
	})
}

// RenderClaimView renders a single claim (heartbeat/activity/degrade/release).
func RenderClaimView(w io.Writer, format cliout.Format, resp capacityapp.ClaimView) error {
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error { return cliout.WriteJSON(w, resp) }, func(w io.Writer) error {
		return cliout.WriteSection(w, cliout.Section{Rows: [][]string{{
			resp.ClaimID, resp.OwnerKind + "/" + resp.OwnerID, resp.Status,
			"activity=" + resp.ActivityState, "idle=" + resp.IdleReclaimState,
			fmt.Sprintf("gen=%d", resp.Generation), humanAmount(resp.ResourceKind, resp.AmountBytes),
		}}})
	})
}

// RenderAdmit renders a read-only admission verdict.
func RenderAdmit(w io.Writer, format cliout.Format, resp capacityapp.AdmitOutput) error {
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error { return cliout.WriteJSON(w, resp) }, func(w io.Writer) error {
		v := resp.Verdict
		_, _ = fmt.Fprintf(w, "admitted: %t\n  verdict: %s", resp.Admitted, v.Kind)
		if v.Step != "" {
			_, _ = fmt.Fprintf(w, " (step %s)", v.Step)
		}
		unit := "ram"
		if len(v.Budgets) == 1 {
			unit = v.Budgets[0].Pool
		}
		_, _ = fmt.Fprintf(w, "  granted: %s\n", poolAmount(unit, v.GrantedBytes))
		for _, b := range v.Budgets {
			say := func(n int64) string { return poolAmount(b.Pool, n) }
			fmt.Fprintf(w, "  %s  measured %s, promised beyond measured use %s, reserve %s, free %s of %s\n",
				b.Pool, say(b.Observed), say(b.Unobserved), say(b.Reserve), say(b.Free), say(b.Total))
			if b.Deficit > 0 {
				fmt.Fprintf(w, "  over capacity by %s before this request\n", say(b.Deficit))
			}
		}
		if v.Reason != "" {
			_, _ = fmt.Fprintf(w, "  reason: %s\n", v.Reason)
		}
		for _, warn := range v.Warnings {
			_, _ = fmt.Fprintf(w, "  ⚠ %s\n", warn)
		}
		return nil
	})
}

// RenderList renders the claim listing.
func RenderList(w io.Writer, format cliout.Format, resp capacityapp.ListOutput) error {
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error { return cliout.WriteJSON(w, resp) }, func(w io.Writer) error {
		rows := make([][]string, 0, len(resp.Claims))
		for _, c := range resp.Claims {
			row := []string{
				c.ClaimID, c.OwnerKind + "/" + c.OwnerID, c.ResourceKind, c.Status,
				"prio=" + c.PriorityTier, fmt.Sprintf("protected=%t", c.Protected), "idle=" + c.IdleReclaimState,
				"granted=" + humanAmount(c.ResourceKind, c.AmountBytes),
			}
			row = append(row, sizingColumns(c)...)
			row = append(row,
				"observed="+humanAmount(c.ResourceKind, c.ObservedBytes), "peak="+humanAmount(c.ResourceKind, c.ObservedPeakBytes),
				"created="+c.CreatedAt, "updated="+c.UpdatedAt,
			)
			rows = append(rows, row)
		}
		return cliout.WriteSection(w, cliout.Section{Empty: cliout.EmptyLabel("capacity claims"), Rows: rows})
	})
}

// sizingColumns shows how a resource claim's amount is sized: its basis, the
// rung's declared amount and, when the evidence now sizes it differently, the
// sized amount.
func sizingColumns(c capacityapp.ClaimView) []string {
	if c.Basis == "" {
		return nil
	}
	basis := "basis=" + c.Basis
	if c.BasisPartial {
		basis += "; measured (partial): raises only"
	}
	columns := []string{basis, "rung=" + c.Rung}
	if c.PreferredBytes != 0 && c.PreferredBytes != c.AmountBytes {
		columns = append(columns, "preferred="+humanAmount(c.ResourceKind, c.PreferredBytes))
	}
	if c.DeclaredBytes != nil && c.Rung != engine.FootprintRungDynamic {
		columns = append(columns, "declared="+humanAmount(c.ResourceKind, *c.DeclaredBytes))
	}
	if c.SizedBytes != nil && *c.SizedBytes != c.AmountBytes {
		columns = append(columns, "sized="+humanAmount(c.ResourceKind, *c.SizedBytes))
	}
	return columns
}

func RenderPlacementTable(w io.Writer, format cliout.Format, resp capacityapp.PlacementTableOutput) error {
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error { return cliout.WriteJSON(w, resp) }, func(w io.Writer) error {
		_, _ = fmt.Fprintf(w, "placement evidence observed at %s\n", resp.ObservedAt)
		rows := make([][]string, 0, len(resp.Rows))
		for _, row := range resp.Rows {
			current := "unknown"
			if row.CurrentClaimRung {
				current = "current"
			}
			rows = append(rows, []string{
				row.Role, row.Model.Name, row.Model.Digest, row.Rung, row.Device,
				fmt.Sprintf("p95=%.1fms", row.P95LatencyMS), "measured-vram=" + humanBytes(row.MeasuredVRAMBytes),
				"claim=" + humanBytes(row.CurrentClaimAmountBytes), "claim-rung=" + current,
				row.EvidenceStatus, row.Suite, row.RunID,
			})
		}
		return cliout.WriteSection(w, cliout.Section{Empty: cliout.EmptyLabel("placement qualifications"), Rows: rows})
	})
}

// RenderReconcile renders reconciliation findings.
func RenderReconcile(w io.Writer, format cliout.Format, resp capacityapp.ReconcileOutput) error {
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error { return cliout.WriteJSON(w, resp) }, func(w io.Writer) error {
		inventory := resp.Inventory
		_, _ = fmt.Fprintf(w, "process inventory: status=%s complete=%t owners=%t device_accounting=%t observed=%s\n", inventory.Status, inventory.Complete, inventory.OwnerAttributionComplete, inventory.DeviceAccountingComplete, inventory.ObservedAt)
		for _, device := range inventory.Devices {
			_, _ = fmt.Fprintf(w, "  gpu %d: used=%s process_total=%s residual=%s processes=%d\n", device.GPUIndex, humanBytes(int64(device.DeviceUsedBytes)), humanBytes(int64(device.ObservedProcessBytes)), humanSignedBytes(device.UnattributedDeviceBytes), device.ProcessCount)
		}
		for _, process := range inventory.Processes {
			_, _ = fmt.Fprintf(w, "  gpu %d pid=%d owner=%s/%s via=%s memory=%s process=%s\n", process.GPUIndex, process.PID, process.OwnerKind, process.OwnerID, process.Attribution, humanBytes(int64(process.UsedBytes)), process.ProcessName)
		}
		for _, warning := range inventory.Warnings {
			_, _ = fmt.Fprintf(w, "  ⚠ inventory: %s\n", warning)
		}
		rows := make([][]string, 0, len(resp.Findings))
		for _, f := range resp.Findings {
			marker := " "
			if f.Severity == "warn" {
				marker = "⚠"
			}
			pidContext := fmt.Sprintf("pid=%d", f.PID)
			if len(f.PIDs) > 1 {
				values := make([]string, len(f.PIDs))
				for i, pid := range f.PIDs {
					values[i] = strconv.Itoa(pid)
				}
				pidContext = "pids=" + strings.Join(values, ",")
			}
			rows = append(rows, []string{
				marker + " " + strings.ToUpper(f.Class), f.OwnerID, f.Message,
				pidContext, "observed=" + humanBytes(f.ObservedBytes),
			})
		}
		return cliout.WriteSection(w, cliout.Section{Empty: "no GPU consumers above tracking threshold", Rows: rows})
	})
}

func humanSignedBytes(value int64) string {
	if value < 0 {
		return "-" + humanBytes(-value)
	}
	return humanBytes(value)
}

// RenderSweep renders the presence-driven sweep result.
func RenderSweep(w io.Writer, format cliout.Format, resp capacityapp.SweepOutput) error {
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error { return cliout.WriteJSON(w, resp) }, func(w io.Writer) error {
		rows := make([][]string, 0, len(resp.Refreshed)+len(resp.Adopted)+len(resp.Expired)+len(resp.IdleUnloadCandidates))
		deferred := make([]string, 0, len(resp.Deferred))
		for id := range resp.Deferred {
			deferred = append(deferred, id)
		}
		sort.Strings(deferred)
		for _, id := range deferred {
			rows = append(rows, []string{"expiry deferred", id, resp.Deferred[id]})
		}
		for _, c := range resp.Refreshed {
			rows = append(rows, []string{"refreshed", c.OwnerID, c.ClaimID})
		}
		for _, c := range resp.Adopted {
			rows = append(rows, []string{"adopted", c.OwnerID, c.ClaimID})
		}
		for _, c := range resp.Expired {
			rows = append(rows, []string{"expired", c.OwnerID, c.ClaimID})
		}
		for _, c := range resp.IdleUnloadCandidates {
			rows = append(rows, []string{"would-idle-unload (advisory)", c.OwnerID, c.ClaimID, "->" + c.Status})
		}
		return cliout.WriteSection(w, cliout.Section{Empty: "no resident claims refreshed, expired, or adopted", Rows: rows})
	})
}

// RenderGC renders the terminal-claim GC result.
func RenderGC(w io.Writer, format cliout.Format, resp capacityapp.GCOutput) error {
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error { return cliout.WriteJSON(w, resp) }, func(w io.Writer) error {
		if resp.Pruned == 0 {
			_, _ = fmt.Fprintf(w, "no terminal claims past retention %s to prune\n", resp.RetentionSpent)
			return nil
		}
		_, _ = fmt.Fprintf(w, "pruned %d terminal claim(s) (%s) past retention %s\n", resp.Pruned, humanBytes(resp.Bytes), resp.RetentionSpent)
		return nil
	})
}

func RenderFootprint(w io.Writer, format cliout.Format, resp capacityapp.FootprintOutput) error {
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error { return cliout.WriteJSON(w, resp) }, func(w io.Writer) error {
		if resp.Action == "reset" {
			if resp.Rung != "" {
				_, _ = fmt.Fprintf(w, "reset %d capacity footprint row(s) for %q rung %q\n", resp.Reset, resp.Resource, resp.Rung)
				return nil
			}
			_, _ = fmt.Fprintf(w, "reset %d capacity footprint row(s) for %q\n", resp.Reset, resp.Resource)
			return nil
		}
		rows := make([][]string, 0, len(resp.Footprints))
		for _, footprint := range resp.Footprints {
			row := []string{footprint.Resource, footprint.Rung, footprint.TunablesKey, fmt.Sprintf("gpu=%d", footprint.GPUIndex), "peak=" + humanBytes(footprint.PeakBytes), fmt.Sprintf("samples=%d", footprint.Samples), "source=" + footprint.Source}
			if footprint.SeedEqual {
				row = append(row, "seed-equal (peak is the declared amount; not counted)")
			}
			if footprint.Partial {
				row = append(row, "measured (partial): raises only")
			}
			rows = append(rows, row)
		}
		return cliout.WriteSection(w, cliout.Section{Empty: "no capacity footprints recorded", Rows: rows})
	})
}

// RenderPolicy renders policy levers.
func RenderPolicy(w io.Writer, format cliout.Format, resp capacityapp.PolicyOutput) error {
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error { return cliout.WriteJSON(w, resp) }, func(w io.Writer) error {
		rows := make([][]string, 0, len(resp.Entries))
		for _, e := range resp.Entries {
			rows = append(rows, []string{e.Key, e.Value})
		}
		return cliout.WriteSection(w, cliout.Section{Rows: rows})
	})
}

// CPU shares the generic amount fields but uses millicores, never bytes.
func humanAmount(kind string, amount int64) string {
	if kind == engine.ResourceKindCPU {
		return fmt.Sprintf("%d mCPU (%.3f cores)", amount, float64(amount)/1000)
	}
	return humanBytes(amount)
}

func humanBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.2f %ciB", float64(b)/float64(div), "KMGTPE"[exp])
}
