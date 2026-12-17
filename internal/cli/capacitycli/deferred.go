package capacitycli

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	capacityapp "github.com/vrooli/vrooli/internal/app/capacity"
	"github.com/vrooli/vrooli/internal/cli/clipolicy"
	"github.com/vrooli/vrooli/internal/cli/commandtree"
	"github.com/vrooli/vrooli/internal/cliout"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
	"github.com/vrooli/vrooli/packages/capacity/schedule"
)

// The host queue for heavy work: defer, queue and run.
const (
	CommandDefer CommandID = "defer"
	CommandQueue CommandID = "queue"
	CommandRun   CommandID = "run"
)

const groupRun = "Run heavy work"

func demandOptions() []commandtree.OptionArg {
	return []commandtree.OptionArg{
		{Name: "--ram", ValueName: "size", Description: "RAM the command needs (bytes, 16GiB, 512MiB)"},
		{Name: "--vram", ValueName: "size", Description: "GPU memory the command needs (bytes, 9GiB)"},
		{Name: "--cpu", ValueName: "millicores", Description: "CPU the command needs (2000 = 2 cores)"},
		{Name: "--owner", ValueName: "name", Description: "Who the work is for (default: the program name)"},
		{Name: "--tier", ValueName: "tier", Description: "batch|service|interactive (default batch)"},
		{Name: "--no-reclaim", Description: "Use only free capacity; never reclaim idle claims"},
	}
}

func deferSpec() commandtree.Spec[CommandID] {
	return commandtree.Spec[CommandID]{
		Name: string(CommandDefer), Summary: "Queue a heavy command to start by itself when the host has room (off-hours by default): defer [options] -- <command...>", Group: groupRun,
		Args: commandtree.ArgSchema{Options: append(demandOptions(),
			commandtree.OptionArg{Name: "--id", ValueName: "id", Description: "Job id (idempotency key; default generated)"},
			commandtree.OptionArg{Name: "--run", ValueName: "duration", Description: "Expected run time (45m); required unless completed runs of its --series measure it"},
			commandtree.OptionArg{Name: "--series", ValueName: "name", Description: "Names repeated runs of the same work; their measured run times replace --run"},
			commandtree.OptionArg{Name: "--after", ValueName: "time", Description: "Earliest start: RFC3339 or a delay from now (2h)"},
			commandtree.OptionArg{Name: "--by", ValueName: "time", Description: "Deadline: RFC3339 or a delay from now; near it the forecast no longer holds the job back"},
			commandtree.OptionArg{Name: "--self-admits", Description: "The command takes its own capacity claims; the queue only decides when it starts (its demand is still the size the start rule plans with)"},
			commandtree.OptionArg{Name: "--dir", ValueName: "path", Description: "Working directory"},
			commandtree.OptionArg{Name: "--env", ValueName: "K=V", Repeatable: true, Description: "Extra environment variable (repeatable)"},
			commandtree.JSONOption(),
		)},
		Handler: CommandDefer,
	}
}

func queueSpec() commandtree.Spec[CommandID] {
	return commandtree.Spec[CommandID]{
		Name: string(CommandQueue), Summary: "Show deferred work (waiting and why, running, finished), or: queue show|cancel <id>, queue reschedule <id> --after <time>, queue run [--once]", Group: groupRun,
		Args: commandtree.ArgSchema{
			Positionals: []commandtree.PositionalArg{{Name: "action", Description: "show|cancel|reschedule|run (default: list)"}, {Name: "id", Description: "Job id for show, cancel and reschedule"}},
			Options: []commandtree.OptionArg{
				{Name: "--after", ValueName: "time", Description: "With reschedule: new earliest start (RFC3339 or delay such as 2h)"},
				{Name: "--once", Description: "With run: one pass, then exit"},
				commandtree.JSONOption(),
			},
		},
		Handler: CommandQueue,
	}
}

func runSpec() commandtree.Spec[CommandID] {
	return commandtree.Spec[CommandID]{
		Name: string(CommandRun), Summary: "Run a command now under a capacity claim: admit, hold, run, release; exits with its status (75 when refused): run [options] -- <command...>", Group: groupRun,
		Args:    commandtree.ArgSchema{Options: demandOptions()},
		Handler: CommandRun,
	}
}

// splitCommand separates options from the command after "--".
func splitCommand(command string, args []string) (options, argv []string, err error) {
	for i, arg := range args {
		if arg == "--" {
			options, argv = args[:i], args[i+1:]
			break
		}
	}
	if argv == nil {
		for _, arg := range args {
			if arg == "--help" || arg == "-h" {
				return args, nil, nil
			}
		}
		return nil, nil, clipolicy.UsageErrorf(command, "the command to run goes after --, for example: vrooli %s --ram 8GiB -- make build", command)
	}
	if len(argv) == 0 {
		return nil, nil, clipolicy.UsageErrorf(command, "no command after --")
	}
	return options, argv, nil
}

func parseDemand(command string, parsed commandtree.ParsedArgs) (sharedcapacity.Demand, error) {
	ram, err := parseBytes(parsed.FlagValue("--ram"))
	if err != nil {
		return sharedcapacity.Demand{}, err
	}
	vram, err := parseBytes(parsed.FlagValue("--vram"))
	if err != nil {
		return sharedcapacity.Demand{}, err
	}
	var cpu int64
	if raw := strings.TrimSpace(parsed.FlagValue("--cpu")); raw != "" {
		if cpu, err = strconv.ParseInt(raw, 10, 64); err != nil || cpu < 0 {
			return sharedcapacity.Demand{}, clipolicy.UsageErrorf(command, "--cpu takes millicores (2000 = 2 cores), got %q", raw)
		}
	}
	if ram < 0 || vram < 0 {
		return sharedcapacity.Demand{}, clipolicy.UsageErrorf(command, "a size cannot be negative")
	}
	return sharedcapacity.Demand{RAMBytes: ram, VRAMBytes: vram, CPUMilli: cpu}, nil
}

func parseTier(command, raw string) (string, error) {
	switch tier := strings.TrimSpace(raw); tier {
	case "", "batch", "service", "interactive":
		return tier, nil
	default:
		return "", clipolicy.UsageErrorf(command, "--tier must be batch, service or interactive, got %q", raw)
	}
}

// parseWhen reads RFC3339 or a delay from now.
func parseWhen(command, flag, raw string, now time.Time) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, nil
	}
	if at, err := time.Parse(time.RFC3339, raw); err == nil {
		return at, nil
	}
	if delay, err := time.ParseDuration(raw); err == nil && delay >= 0 {
		return now.Add(delay), nil
	}
	return time.Time{}, clipolicy.UsageErrorf(command, "%s takes RFC3339 (2026-12-10T02:00:00-05:00) or a delay (2h), got %q", flag, raw)
}

// ParseDeferRequest parses `vrooli capacity defer [options] -- <command...>`.
func ParseDeferRequest(args []string, now time.Time) (capacityapp.DeferRequest, error) {
	const command = "capacity defer"
	options, argv, err := splitCommand(command, args)
	if err != nil {
		return capacityapp.DeferRequest{}, err
	}
	parsed, err := parse(CommandDefer, command, options)
	if err != nil {
		return capacityapp.DeferRequest{}, err
	}
	demand, err := parseDemand(command, parsed)
	if err != nil {
		return capacityapp.DeferRequest{}, err
	}
	selfAdmits := parsed.HasFlag("--self-admits")
	if demand.RAMBytes == 0 && demand.VRAMBytes == 0 && demand.CPUMilli == 0 {
		return capacityapp.DeferRequest{}, clipolicy.UsageErrorf(command, "an unknown size is not zero; name at least one pool (ram, vram or cpu)")
	}
	tier, err := parseTier(command, parsed.FlagValue("--tier"))
	if err != nil {
		return capacityapp.DeferRequest{}, err
	}
	req := capacityapp.DeferRequest{
		ID: parsed.FlagValue("--id"), Owner: parsed.FlagValue("--owner"), Series: parsed.FlagValue("--series"), Tier: tier, Demand: demand,
		NoReclaim: parsed.HasFlag("--no-reclaim"), SelfAdmits: selfAdmits, Dir: parsed.FlagValue("--dir"), Argv: argv,
	}
	if raw := strings.TrimSpace(parsed.FlagValue("--run")); raw != "" {
		if req.Run, err = time.ParseDuration(raw); err != nil || req.Run <= 0 {
			return capacityapp.DeferRequest{}, clipolicy.UsageErrorf(command, "--run takes a positive duration (45m), got %q", raw)
		}
	}
	if req.After, err = parseWhen(command, "--after", parsed.FlagValue("--after"), now); err != nil {
		return capacityapp.DeferRequest{}, err
	}
	if req.By, err = parseWhen(command, "--by", parsed.FlagValue("--by"), now); err != nil {
		return capacityapp.DeferRequest{}, err
	}
	for _, pair := range parsed.FlagValues("--env") {
		key, value, ok := strings.Cut(pair, "=")
		if !ok || strings.TrimSpace(key) == "" {
			return capacityapp.DeferRequest{}, clipolicy.UsageErrorf(command, "--env takes K=V, got %q", pair)
		}
		if req.Env == nil {
			req.Env = map[string]string{}
		}
		req.Env[key] = value
	}
	return req, nil
}

// QueueArgs is a parsed `vrooli capacity queue`.
type QueueArgs struct {
	Action string
	ID     string
	Once   bool
	After  time.Time
}

// ParseQueueRequest parses `vrooli capacity queue [show|cancel <id> | reschedule <id> --after <time> | run [--once]]`.
func ParseQueueRequest(args []string) (QueueArgs, error) {
	const command = "capacity queue"
	parsed, err := parse(CommandQueue, command, args)
	if err != nil {
		return QueueArgs{}, err
	}
	out := QueueArgs{Action: "list", Once: parsed.HasFlag("--once")}
	if len(parsed.Positionals) > 0 {
		out.Action = parsed.Positionals[0]
	}
	if len(parsed.Positionals) > 1 {
		out.ID = parsed.Positionals[1]
	}
	switch out.Action {
	case "list", "run":
		if out.ID != "" {
			return QueueArgs{}, clipolicy.UsageErrorf(command, "queue %s takes no id", out.Action)
		}
	case "show", "cancel", "reschedule":
		if out.ID == "" {
			return QueueArgs{}, clipolicy.UsageErrorf(command, "queue %s needs a job id", out.Action)
		}
	default:
		return QueueArgs{}, clipolicy.UsageErrorf(command, "unknown queue action %q (want show, cancel, reschedule or run)", out.Action)
	}
	if out.Action == "reschedule" {
		out.After, err = parseWhen(command, "--after", parsed.FlagValue("--after"), time.Now())
		if err != nil {
			return QueueArgs{}, err
		}
		if out.After.IsZero() {
			return QueueArgs{}, clipolicy.UsageErrorf(command, "queue reschedule needs --after")
		}
	} else if parsed.HasFlag("--after") {
		return QueueArgs{}, clipolicy.UsageErrorf(command, "--after goes with queue reschedule")
	}
	if out.Once && out.Action != "run" {
		return QueueArgs{}, clipolicy.UsageErrorf(command, "--once goes with queue run")
	}
	return out, nil
}

// ParseRunRequest parses `vrooli capacity run [options] -- <command...>`.
func ParseRunRequest(args []string) (capacityapp.RunRequest, error) {
	const command = "capacity run"
	options, argv, err := splitCommand(command, args)
	if err != nil {
		return capacityapp.RunRequest{}, err
	}
	parsed, err := parse(CommandRun, command, options)
	if err != nil {
		return capacityapp.RunRequest{}, err
	}
	demand, err := parseDemand(command, parsed)
	if err != nil {
		return capacityapp.RunRequest{}, err
	}
	if demand.RAMBytes == 0 && demand.VRAMBytes == 0 && demand.CPUMilli == 0 {
		return capacityapp.RunRequest{}, clipolicy.UsageErrorf(command, "an unknown size is not zero; name at least one pool (ram, vram or cpu)")
	}
	tier, err := parseTier(command, parsed.FlagValue("--tier"))
	if err != nil {
		return capacityapp.RunRequest{}, err
	}
	return capacityapp.RunRequest{Owner: parsed.FlagValue("--owner"), Tier: tier, Demand: demand, NoReclaim: parsed.HasFlag("--no-reclaim"), Argv: argv}, nil
}

// Environment overrides belong to the runner, never to CLI receipts.
func receiptJob(job schedule.Job) schedule.Job {
	if job.Command != nil {
		cmd := *job.Command
		cmd.Env = nil
		job.Command = &cmd
	}
	return job
}

// RenderDefer prints the job id and what it waits for.
func RenderDefer(w io.Writer, format cliout.Format, out capacityapp.DeferOutput) error {
	out.Job = receiptJob(out.Job)
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error { return cliout.WriteJSON(w, out) }, func(w io.Writer) error {
		fmt.Fprintf(w, "queued %s (%s)\n", out.Job.ID, strings.Join(out.Job.Command.Argv, " "))
		fmt.Fprintln(w, "it starts by itself when all of these hold:")
		for _, wait := range out.Waits {
			fmt.Fprintf(w, "  - %s\n", wait)
		}
		switch {
		case out.Now.Error != "":
			fmt.Fprintf(w, "right now: unknown (%s)\n", out.Now.Error)
		case out.Now.Run:
			fmt.Fprintln(w, "right now: it may start; the queue's runner starts it on its next pass")
		default:
			fmt.Fprintf(w, "right now: waiting: %s: %s\n", out.Now.Hold, out.Now.Reason)
		}
		fmt.Fprintf(w, "output: %s\n", out.LogPath)
		_, err := fmt.Fprintln(w, "watch it with: vrooli capacity queue")
		return err
	})
}

// RenderQueue renders the host queue.
func RenderQueue(w io.Writer, format cliout.Format, out capacityapp.QueueOutput) error {
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error { return cliout.WriteJSON(w, out) }, func(w io.Writer) error {
		fmt.Fprintf(w, "waiting (%d)\n", len(out.Waiting))
		for _, job := range out.Waiting {
			why := "not asked yet"
			if job.Hold != "" {
				why = "waiting: " + job.Hold + ": " + job.Reason
			} else if job.Reason != "" {
				why = job.Reason
			}
			fmt.Fprintf(w, "  %s  %s  due %s  attempts %d/%d  %s\n", job.ID, job.Owner, job.Due.Local().Format("Mon 15:04"), job.Attempts, job.MaxAttempts, runLabel(job))
			fmt.Fprintf(w, "    needs %s\n    %s\n", needsLabel(job), why)
		}
		fmt.Fprintf(w, "running (%d)\n", len(out.Running))
		for _, job := range out.Running {
			started := ""
			if job.StartedAt != nil {
				started = " since " + job.StartedAt.Local().Format("Mon 15:04")
			}
			fmt.Fprintf(w, "  %s  %s%s  attempt %d/%d  %s\n", job.ID, job.Owner, started, job.Attempts, job.MaxAttempts, runLabel(job))
		}
		fmt.Fprintf(w, "finished (last %d)\n", len(out.Finished))
		for _, job := range out.Finished {
			finished := ""
			if job.FinishedAt != nil {
				finished = " " + job.FinishedAt.Local().Format("Mon 15:04")
			}
			line := fmt.Sprintf("  %s  %s  %s%s", job.ID, job.Owner, job.State, finished)
			if job.Ran {
				line += fmt.Sprintf("  estimated %.0fs, actual %.1fs", job.EstimatedSeconds, job.ActualSeconds)
			}
			if job.State != "completed" && job.Reason != "" {
				line += "  (" + job.Reason + ")"
			}
			fmt.Fprintln(w, line)
		}
		return nil
	})
}

func runLabel(job capacityapp.QueueJob) string {
	label := fmt.Sprintf("run %s", (time.Duration(job.RunSeconds) * time.Second).String())
	if job.Measured {
		label += " (measured, series " + job.Series + ")"
	}
	return label
}

func needsLabel(job capacityapp.QueueJob) string {
	if job.SelfAdmits {
		return "its own claims (self-admitting)"
	}
	return capacityapp.DescribeDemand(job.Demand)
}

// RenderQueueJob renders one job.
func RenderQueueJob(w io.Writer, format cliout.Format, out capacityapp.QueueJobDetail) error {
	out.Job = receiptJob(out.Job)
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error { return cliout.WriteJSON(w, out) }, func(w io.Writer) error {
		job := out.Job
		series := ""
		if job.Series != "" {
			series = "  series " + job.Series
		}
		fmt.Fprintf(w, "%s  %s  %s  owner %s%s  tier %s\n", job.ID, job.Kind, job.State, job.Owner, series, job.Tier)
		if job.Command != nil {
			fmt.Fprintf(w, "command: %s\n", strings.Join(job.Command.Argv, " "))
		}
		fmt.Fprintf(w, "due %s  attempts %d/%d  estimate %.0fs\n", job.NotBefore.Local().Format(time.RFC3339), job.Attempts, job.MaxAttempts, job.Estimate.Seconds)
		switch {
		case job.State.Terminal():
			if job.LastReason != "" {
				fmt.Fprintf(w, "%s: %s\n", job.State, job.LastReason)
			}
		case job.Hold != "":
			fmt.Fprintf(w, "waiting: %s: %s\n", job.Hold, job.LastReason)
		case job.LastReason != "":
			fmt.Fprintf(w, "last: %s\n", job.LastReason)
		}
		for _, run := range out.Runs {
			fmt.Fprintf(w, "  run %s  %s  estimated %.0fs, actual %.1fs\n", run.StartedAt.Local().Format("Mon 15:04"), run.Outcome, run.EstimatedSeconds, run.ActualSeconds)
		}
		if out.LogPath != "" {
			fmt.Fprintf(w, "log: %s\n", out.LogPath)
		}
		return nil
	})
}

// RenderTick renders one pass of `queue run --once`.
func RenderTick(w io.Writer, format cliout.Format, result schedule.TickResult) error {
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error { return cliout.WriteJSON(w, result) }, func(w io.Writer) error {
		fmt.Fprintf(w, "ran %d, held %d, returned to the queue %d, failed attempts %d, recovered %d\n", result.Ran, result.Held, result.Deferred, result.Failed, result.Recovered)
		if result.Gate != "" {
			fmt.Fprintf(w, "stopped: %s\n", result.Gate)
		}
		for _, warning := range result.Warnings {
			fmt.Fprintf(w, "note: %s\n", warning)
		}
		return nil
	})
}
