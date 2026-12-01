package capacitycli

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	"github.com/vrooli/vrooli/internal/cli/commandtree"
)

// ParseListRequest parses `vrooli capacity list`.
func ParseListRequest(args []string) (capacityapp.ListRequest, error) {
	parsed, err := parse(CommandList, "vrooli capacity list", args)
	if err != nil {
		return capacityapp.ListRequest{}, err
	}
	return capacityapp.ListRequest{
		OwnerID:    parsed.FlagValue("--owner"),
		ActiveOnly: parsed.HasFlag("--active"),
		AllHistory: parsed.HasFlag("--all"),
	}, nil
}

func ParsePlacementRequest(args []string) error {
	_, err := parse(CommandPlacement, "vrooli capacity placement", args)
	return err
}

// ParseSweepRequest validates `vrooli capacity sweep` (only --json/help).
func ParseSweepRequest(args []string) error {
	_, err := parse(CommandSweep, "vrooli capacity sweep", args)
	return err
}

// ParseGCRequest validates `vrooli capacity gc` (only --json/help).
func ParseGCRequest(args []string) error {
	_, err := parse(CommandGC, "vrooli capacity gc", args)
	return err
}

// ParseRecommendRequest parses `vrooli capacity recommend [--owner X]`.
func ParseRecommendRequest(args []string) (capacityapp.RecommendRequest, error) {
	parsed, err := parse(CommandRecommend, "vrooli capacity recommend", args)
	if err != nil {
		return capacityapp.RecommendRequest{}, err
	}
	return capacityapp.RecommendRequest{OwnerID: parsed.FlagValue("--owner")}, nil
}

// PolicyArgs is the parsed policy action.
type PolicyArgs struct {
	Action string
	Key    string
	Value  string
}

// ParsePolicyRequest parses `vrooli capacity policy {get,set} <key> [value]`.
func ParsePolicyRequest(args []string) (PolicyArgs, error) {
	parsed, err := parse(CommandPolicy, "vrooli capacity policy", args)
	if err != nil {
		return PolicyArgs{}, err
	}
	pos := parsed.Positionals
	if len(pos) == 0 {
		return PolicyArgs{}, fmt.Errorf("policy requires an action: get|set")
	}
	out := PolicyArgs{Action: pos[0]}
	switch out.Action {
	case "get":
		if len(pos) > 1 {
			out.Key = pos[1]
		}
	case "set":
		if len(pos) < commandsParameterA {
			return PolicyArgs{}, fmt.Errorf("policy set requires <key> <value>")
		}
		out.Key = pos[1]
		out.Value = strings.Join(pos[2:], " ")
	default:
		return PolicyArgs{}, fmt.Errorf("unknown policy action %q (want get|set)", out.Action)
	}
	return out, nil
}

func parseTTL(raw string) (time.Duration, error) {
	if raw == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid --ttl %q: %w", raw, err)
	}
	return d, nil
}

func parseOptionalInt(raw string) (*int, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("invalid integer %q: %w", raw, err)
	}
	return &n, nil
}

// parseBytes accepts a raw byte count or a human suffix (KiB/MiB/GiB/TiB and
// their decimal KB/MB/GB/TB forms). An empty string is 0.
func parseBytes(raw string) (int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, nil
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n, nil
	}
	upper := strings.ToUpper(s)
	multipliers := []struct {
		suffix string
		mult   int64
	}{
		{"TIB", 1 << 40},
		{"GIB", 1 << 30},
		{"MIB", 1 << 20},
		{"KIB", 1 << 10},
		{"TB", 1e12},
		{"GB", 1e9},
		{"MB", 1e6},
		{"KB", 1e3},
		{"B", 1},
	}
	for _, m := range multipliers {
		if strings.HasSuffix(upper, m.suffix) {
			numPart := strings.TrimSpace(upper[:len(upper)-len(m.suffix)])
			f, err := strconv.ParseFloat(numPart, 64)
			if err != nil {
				return 0, fmt.Errorf("invalid byte amount %q: %w", raw, err)
			}
			return int64(f * float64(m.mult)), nil
		}
	}
	return 0, fmt.Errorf("invalid byte amount %q", raw)
}

func commandSpec(id CommandID) commandtree.Spec[CommandID] {
	for _, spec := range CommandSpecs() {
		if spec.Handler == id {
			return spec
		}
	}
	panic("unknown capacity command spec: " + string(id))
}

func commandHelpText(id CommandID) string {
	spec := commandSpec(id)
	return commandtree.SpecHelpText("", "vrooli capacity "+spec.Name, spec)
}

// RenderCommandHelp renders `vrooli capacity` group help.
func RenderCommandHelp(w io.Writer) {
	commandtree.RenderHelp(w, commandtree.Help{
		Title:        "Vrooli Capacity Broker Commands",
		Description:  "Host resource claim/lease arbitration (GPU VRAM, RAM, CPU). Resources, scenarios, and the lifecycle claim against a contention-aware ledger; idleness is reported by the work-owner, never inferred. Amounts use bytes for memory and millicores for CPU (4000 = 4 cores).",
		Usage:        "vrooli capacity <subcommand> [options]",
		DefaultGroup: groupClaims,
	}, CommandSpecs())
}
