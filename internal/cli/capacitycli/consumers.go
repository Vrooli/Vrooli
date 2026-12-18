package capacitycli

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"

	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	engine "github.com/vrooli/vrooli/internal/capacity"
	"github.com/vrooli/vrooli/internal/cli/commandtree"
	"github.com/vrooli/vrooli/internal/cliout"
)

// CommandConsumers shows who is using the machine, claimed or not.
const CommandConsumers CommandID = "consumers"

const defaultConsumersLimit = 15

func consumersSpec() commandtree.Spec[CommandID] {
	return commandtree.Spec[CommandID]{
		Name:    string(CommandConsumers),
		Summary: "Show who is using memory and CPU right now, by service, resource and agent session, with what each one's claims reserve",
		Group:   groupObserve,
		Args: commandtree.ArgSchema{Options: []commandtree.OptionArg{
			{Name: "--sort", ValueName: "by", Description: "memory (default), cpu or tasks"},
			{Name: "--limit", ValueName: "n", Description: fmt.Sprintf("Units to show (default %d; 0 shows all)", defaultConsumersLimit)},
			{Name: "--window", ValueName: "duration", Description: "Span CPU use is measured over (default 1s)"},
			commandtree.JSONOption(),
		}},
		Handler: CommandConsumers,
	}
}

// ParseConsumersRequest parses `vrooli capacity consumers`.
func ParseConsumersRequest(args []string) (capacityapp.ConsumersRequest, error) {
	parsed, err := parse(CommandConsumers, "vrooli capacity consumers", args)
	if err != nil {
		return capacityapp.ConsumersRequest{}, err
	}
	req := capacityapp.ConsumersRequest{Sort: strings.TrimSpace(parsed.FlagValue("--sort")), Limit: defaultConsumersLimit}
	switch req.Sort {
	case "", capacityapp.ConsumersByMemory, capacityapp.ConsumersByCPU, capacityapp.ConsumersByTasks:
	default:
		return capacityapp.ConsumersRequest{}, fmt.Errorf("--sort must be memory, cpu or tasks")
	}
	if raw := strings.TrimSpace(parsed.FlagValue("--limit")); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 0 {
			return capacityapp.ConsumersRequest{}, fmt.Errorf("--limit must be 0 or a positive number")
		}
		req.Limit = limit
	}
	if raw := strings.TrimSpace(parsed.FlagValue("--window")); raw != "" {
		window, err := time.ParseDuration(raw)
		if err != nil || window <= 0 || window > time.Minute {
			return capacityapp.ConsumersRequest{}, fmt.Errorf("--window must be a duration up to 1m, such as 1s")
		}
		req.Window = window
	}
	return req, nil
}

// unitName is "kind:name", with the first characters of the instance when
// the caller needs two units of one name told apart.
func unitName(consumer engine.Consumer, withInstance bool) string {
	name := consumer.Kind + ":" + consumer.Name
	if withInstance && consumer.Instance != "" {
		name += " " + consumer.Instance[:min(len(consumer.Instance), 8)]
	}
	return name
}

func readBytes(value int64) string {
	if value < 0 {
		return "unread"
	}
	return humanBytes(value)
}

func claimedText(consumer engine.Consumer) string {
	if consumer.Claims == 0 {
		return "no claim"
	}
	kinds := make([]string, 0, len(consumer.Claimed))
	for kind := range consumer.Claimed {
		kinds = append(kinds, kind)
	}
	sort.Strings(kinds)
	parts := make([]string, 0, len(kinds))
	for _, kind := range kinds {
		parts = append(parts, kind+" "+poolAmount(kind, consumer.Claimed[kind]))
	}
	return strings.Join(parts, ", ")
}

// RenderConsumers renders the consumer view: totals, then one row per unit.
func RenderConsumers(w io.Writer, format cliout.Format, resp capacityapp.ConsumersOutput) error {
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error { return cliout.WriteJSON(w, resp) }, func(w io.Writer) error {
		fmt.Fprintf(w, "%d units hold %s of memory that cannot be dropped, use %s and run %d tasks; %d of them hold claims. CPU measured over %.1fs.\n",
			resp.Units, humanBytes(resp.TotalMemory), poolAmount("cpu", resp.TotalCPU), resp.TotalTasks, resp.Claiming, resp.WindowSeconds)
		if resp.MostCPU != nil {
			fmt.Fprintf(w, "Most CPU: %s, %s.", unitName(*resp.MostCPU, true), poolAmount("cpu", resp.MostCPU.CPUMillis))
		}
		if resp.MostTasks != nil {
			fmt.Fprintf(w, " Most tasks: %s, %d.", unitName(*resp.MostTasks, true), resp.MostTasks.Tasks)
		}
		fmt.Fprintln(w)
		// An instance is shown only where two units share a name.
		named := map[string]int{}
		for _, consumer := range resp.Consumers {
			named[consumer.Kind+":"+consumer.Name]++
		}
		rows := make([][]string, 0, len(resp.Consumers))
		for _, consumer := range resp.Consumers {
			cpu := "unread"
			if consumer.CPUMillis >= 0 {
				cpu = poolAmount("cpu", consumer.CPUMillis)
			}
			tasks := "unread"
			if consumer.Tasks >= 0 {
				tasks = strconv.FormatInt(consumer.Tasks, 10)
			}
			rows = append(rows, []string{
				unitName(consumer, named[consumer.Kind+":"+consumer.Name] > 1), readBytes(consumer.MemoryBytes), readBytes(consumer.CacheBytes),
				readBytes(consumer.SwapBytes), cpu, tasks, claimedText(consumer),
			})
		}
		if err := cliout.WriteSection(w, cliout.Section{
			Empty: "no unit holds a process", Headers: []string{"UNIT", "MEMORY", "CACHE", "SWAP", "CPU", "TASKS", "CLAIMS"}, Rows: rows,
		}); err != nil {
			return err
		}
		if hidden := resp.Units - len(resp.Consumers); hidden > 0 {
			fmt.Fprintf(w, "%d smaller units not shown; --limit 0 shows all.\n", hidden)
		}
		return nil
	})
}
