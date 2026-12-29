package capacitycli

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	"github.com/vrooli/vrooli/internal/cli/commandtree"
	"github.com/vrooli/vrooli/internal/cliout"
)

// CommandUsage shows how full the host has been and what that means ahead.
const CommandUsage CommandID = "usage"

func usageSpec() commandtree.Spec[CommandID] {
	return commandtree.Spec[CommandID]{
		Name:    string(CommandUsage),
		Summary: "Show how full each pool is and has been: now, by hour of the week, the next 24 hours, and how requests were answered",
		Group:   groupObserve,
		Args: commandtree.ArgSchema{Options: []commandtree.OptionArg{
			{Name: "--pool", ValueName: "kind", Description: "Only vram, ram or cpu"},
			{Name: "--days", ValueName: "n", Description: "History to read (default: everything retained)"},
			commandtree.JSONOption(),
		}},
		Handler: CommandUsage,
	}
}

// ParseUsageRequest parses `vrooli capacity usage`.
func ParseUsageRequest(args []string) (capacityapp.UsageRequest, error) {
	parsed, err := parse(CommandUsage, "vrooli capacity usage", args)
	if err != nil {
		return capacityapp.UsageRequest{}, err
	}
	req := capacityapp.UsageRequest{Pool: strings.TrimSpace(parsed.FlagValue("--pool"))}
	switch req.Pool {
	case "", "vram", "ram", "cpu":
	default:
		return capacityapp.UsageRequest{}, fmt.Errorf("--pool must be vram, ram or cpu")
	}
	if raw := strings.TrimSpace(parsed.FlagValue("--days")); raw != "" {
		days, err := strconv.Atoi(raw)
		if err != nil || days <= 0 {
			return capacityapp.UsageRequest{}, fmt.Errorf("--days must be a positive number of days")
		}
		req.Days = days
	}
	return req, nil
}

// weekShades maps a percentage of a pool to one character, emptiest first.
// A dot marks an hour with no history.
var weekShades = []rune(" ▁▂▃▄▅▆▇█")

func shade(pct int) rune {
	if pct < 0 {
		return '·'
	}
	return weekShades[min(pct*(len(weekShades)-1)/100, len(weekShades)-1)]
}

func poolAmount(pool string, amount int64) string {
	if pool == "cpu" {
		return fmt.Sprintf("%.1f cores", float64(amount)/1000)
	}
	return humanBytes(amount)
}

// RenderUsage renders the usage record: for each pool its week at a glance and
// the day ahead, then how requests were answered.
func RenderUsage(w io.Writer, format cliout.Format, resp capacityapp.UsageOutput) error {
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error { return cliout.WriteJSON(w, resp) }, func(w io.Writer) error {
		if len(resp.Pools) == 0 {
			_, err := fmt.Fprintln(w, "no usage recorded yet; the runtime supervisor records one reading of each pool every pass")
			return err
		}
		for _, pool := range resp.Pools {
			fmt.Fprintf(w, "%s  total %s  recorded %d h  occupied: mean %d%%, peak %d%%\n",
				pool.Pool, poolAmount(pool.Pool, pool.Total), pool.Hours, pool.MeanUsedPct, pool.PeakUsedPct)
			if pool.Now != nil {
				measured := "unavailable"
				if pool.Now.Measured != nil {
					measured = poolAmount(pool.Pool, *pool.Now.Measured)
				}
				fmt.Fprintf(w, "  now: measured %s, accounted for %s (cannot yield %s), reserved %s, free %s\n", measured,
					poolAmount(pool.Pool, pool.Now.Used), poolAmount(pool.Pool, pool.Now.Firm), poolAmount(pool.Pool, pool.Now.Held), poolAmount(pool.Pool, pool.Now.Free))
			}
			if now := pool.Now; pool.ResourceKind == "vram" && now != nil && now.Measured != nil {
				fmt.Fprintf(w, "  of the reservations, %s already appears in measured use and %s is held beyond it. Driver reserve %s.\n",
					humanBytes(max(0, now.Held-(now.Used-*now.Measured))), humanBytes(max(0, now.Used-*now.Measured)), humanBytes(now.Reserve))
			}
			if pool.Hours == 0 {
				fmt.Fprintln(w, "  no history recorded yet")
				fmt.Fprintln(w)
				continue
			}
			fmt.Fprintln(w, "  firm use by local hour of the week (highest seen; hourly mean for cpu, hourly peak for memory; · = no history)")
			fmt.Fprintln(w, "       00    03    06    09    12    15    18    21")
			for _, day := range []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday, time.Saturday, time.Sunday} {
				var row strings.Builder
				for _, pct := range pool.Week[int(day)] {
					row.WriteRune(shade(pct))
					row.WriteRune(shade(pct))
				}
				fmt.Fprintf(w, "  %s  %s\n", day.String()[:3], row.String())
			}
			var ahead strings.Builder
			quietest, known := int64(-1), 0
			var quietestHour string
			for _, hour := range pool.Ahead {
				if !hour.Known {
					ahead.WriteString("··")
					continue
				}
				known++
				pct := 0
				if pool.Total > 0 {
					pct = int(hour.Firm * 100 / pool.Total)
				}
				ahead.WriteRune(shade(pct))
				ahead.WriteRune(shade(pct))
				if hour.Room > quietest {
					quietest, quietestHour = hour.Room, hour.Hour
				}
			}
			fmt.Fprintf(w, "  next 24 h   %s\n", ahead.String())
			switch {
			case known == 0:
				fmt.Fprintf(w, "  no forecast yet: deferred work waits for quiet hours %s\n", resp.QuietHours)
			default:
				at, _ := time.Parse(time.RFC3339, quietestHour)
				fmt.Fprintf(w, "  most room expected at %s: %s for deferred work\n", at.Local().Format("Mon 15:04"), poolAmount(pool.Pool, quietest))
			}
			fmt.Fprintln(w)
		}
		rows := make([][]string, 0, len(resp.Admissions))
		for _, a := range resp.Admissions {
			denied := fmt.Sprintf("denied=%d", a.Denied)
			if len(a.DeniedBy) > 0 {
				reasons := make([]string, 0, len(a.DeniedBy))
				for reason, count := range a.DeniedBy {
					reasons = append(reasons, fmt.Sprintf("%s %d", reason, count))
				}
				sort.Strings(reasons)
				denied += " (" + strings.Join(reasons, ", ") + ")"
			}
			rows = append(rows, []string{a.Owner, a.Pool, a.Tier,
				fmt.Sprintf("granted=%d", a.Granted), fmt.Sprintf("queued=%d", a.Queued), denied,
				"asked=" + poolAmount(a.Pool, a.AmountSum)})
		}
		fmt.Fprintf(w, "admission answers since %s\n", resp.Since)
		return cliout.WriteSection(w, cliout.Section{Empty: "no admissions counted yet", Rows: rows})
	})
}
