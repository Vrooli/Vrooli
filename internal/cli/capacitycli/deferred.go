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

// The host queue for heavy work. Each verb has one effect, because Bridge
// grants verbs by effect: what reads the queue, what changes a job, and what
// runs a command the caller typed are three different permissions.
const (
	CommandDefer         CommandID = "defer"
	CommandDeferKind     CommandID = "defer-kind"
	CommandKinds         CommandID = "kinds"
	CommandQueue         CommandID = "queue"
	CommandQueueRun      CommandID = "queue-run"
	CommandJobShow       CommandID = "job-show"
	CommandJobCancel     CommandID = "job-cancel"
	CommandJobReschedule CommandID = "job-reschedule"
	CommandJobNow        CommandID = "job-now"
	CommandJobExtend     CommandID = "job-extend"
	CommandRun           CommandID = "run"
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

// queueOptions are what every queued piece of work can say about itself.
func queueOptions() []commandtree.OptionArg {
	return append(demandOptions(),
		commandtree.OptionArg{Name: "--id", ValueName: "id", Description: "Job id, remembered for good: a second submit returns the first record (default generated)"},
		commandtree.OptionArg{Name: "--next-round", Description: "Queue the --id's work again under its next round (id#2, id#3) once its last round finished"},
		commandtree.OptionArg{Name: "--run", ValueName: "duration", Description: "Expected run time (45m); needed unless a kind or completed runs of its --series say"},
		commandtree.OptionArg{Name: "--series", ValueName: "name", Description: "Names repeated runs of the same work; what they measured replaces --run and raises the demand"},
		commandtree.OptionArg{Name: "--now", Description: "Do not wait for a quiet spell; it still waits for room"},
		commandtree.OptionArg{Name: "--at", ValueName: "time", Description: "Start at a time, quiet or not: RFC3339 or a delay from now (2h); it still waits for room"},
		commandtree.OptionArg{Name: "--after", ValueName: "time", Description: "Start in the first quiet spell after a time: RFC3339 or a delay from now (2h)"},
		commandtree.OptionArg{Name: "--by", ValueName: "time", Description: "Deadline: RFC3339 or a delay from now; near it the forecast no longer holds the job back"},
		commandtree.OptionArg{Name: "--limit", ValueName: "duration", Description: "Longest run: it is then asked to stop, stopped after a minute, and fails with time_limit"},
		commandtree.OptionArg{Name: "--attempts", ValueName: "n", Description: "How often it may be tried (default 5)"},
		commandtree.OptionArg{Name: "--asked-by", ValueName: "kind:name", Description: "Who asked: person:<name> or agent:<name>. Agents need the agent_tasks policy on"},
		commandtree.JSONOption(),
	)
}

func deferSpec() commandtree.Spec[CommandID] {
	return commandtree.Spec[CommandID]{
		Name: string(CommandDefer), Summary: "Queue a heavy command to start by itself when the host has room (off-hours by default): defer [options] -- <command...>", Group: groupRun,
		Args: commandtree.ArgSchema{Options: append(queueOptions(),
			commandtree.OptionArg{Name: "--self-admits", Description: "The command takes its own capacity claims; the queue only decides when it starts (its demand is still the size the start rule plans with)"},
			commandtree.OptionArg{Name: "--dir", ValueName: "path", Description: "Working directory"},
			commandtree.OptionArg{Name: "--env", ValueName: "K=V", Repeatable: true, Description: "Extra environment variable (repeatable)"},
		)},
		Handler: CommandDefer,
	}
}

func deferKindSpec() commandtree.Spec[CommandID] {
	return commandtree.Spec[CommandID]{
		Name: string(CommandDeferKind), Summary: "Queue a ready-made kind of work: defer-kind <kind> --input folder=/path (see vrooli capacity kinds)", Group: groupRun,
		Args: commandtree.ArgSchema{
			Positionals: []commandtree.PositionalArg{{Name: "kind", Description: "Kind id, from vrooli capacity kinds"}},
			Options: append(queueOptions(),
				commandtree.OptionArg{Name: "--input", ValueName: "K=V", Repeatable: true, Description: "One of the kind's inputs (repeatable)"},
			),
		},
		Handler: CommandDeferKind,
	}
}

func jobSpec(id CommandID, summary string, options ...commandtree.OptionArg) commandtree.Spec[CommandID] {
	return commandtree.Spec[CommandID]{
		Name: string(id), Summary: summary, Group: groupRun,
		Args: commandtree.ArgSchema{
			Positionals: []commandtree.PositionalArg{{Name: "id", Description: "Job id"}},
			Options:     append(options, commandtree.JSONOption()),
		},
		Handler: id,
	}
}

// queueSpecs are the verbs of the host queue.
func queueSpecs() []commandtree.Spec[CommandID] {
	plain := func(id CommandID, summary string, options ...commandtree.OptionArg) commandtree.Spec[CommandID] {
		return commandtree.Spec[CommandID]{Name: string(id), Summary: summary, Group: groupRun,
			Args: commandtree.ArgSchema{Options: append(options, commandtree.JSONOption())}, Handler: id}
	}
	return []commandtree.Spec[CommandID]{
		deferSpec(), deferKindSpec(),
		plain(CommandKinds, "List the ready-made kinds of work, what each needs, and the models and jobs this computer has for them"),
		plain(CommandQueue, "Show queued work: what waits and why, what runs, what finished"),
		plain(CommandQueueRun, "Run the queue in the foreground (the runtime supervisor normally does)",
			commandtree.OptionArg{Name: "--once", Description: "One pass, then exit when what it started has ended"}),
		jobSpec(CommandJobShow, "Show one job, its runs, what it used and its log"),
		jobSpec(CommandJobCancel, "Withdraw a job; running work is asked to stop, then stopped"),
		jobSpec(CommandJobNow, "Start a waiting job as soon as there is room, without waiting for a quiet spell"),
		jobSpec(CommandJobReschedule, "Change when a waiting job starts",
			commandtree.OptionArg{Name: "--at", ValueName: "time", Description: "At a time, quiet or not (RFC3339 or a delay such as 2h)"},
			commandtree.OptionArg{Name: "--after", ValueName: "time", Description: "In the first quiet spell after a time"},
			commandtree.OptionArg{Name: "--quiet", Description: "In the next quiet spell"}),
		jobSpec(CommandJobExtend, "Let a job with a time limit run longer, also while it runs",
			commandtree.OptionArg{Name: "--limit", ValueName: "duration", Description: "The new limit counted from its start (repeating the call changes nothing)"}),
		runSpec(),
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
	req, err := parseQueued(command, parsed, now)
	if err != nil {
		return capacityapp.DeferRequest{}, err
	}
	if req.Demand == (sharedcapacity.Demand{}) {
		return capacityapp.DeferRequest{}, clipolicy.UsageErrorf(command, "an unknown size is not zero; name at least one pool (ram, vram or cpu)")
	}
	req.Argv, req.SelfAdmits, req.Dir = argv, parsed.HasFlag("--self-admits"), parsed.FlagValue("--dir")
	req.Env, err = parsePairs(command, "--env", parsed)
	return req, err
}

// ParseDeferKindRequest parses `vrooli capacity defer-kind <kind> [options]`.
func ParseDeferKindRequest(args []string, now time.Time) (capacityapp.DeferRequest, error) {
	const command = "capacity defer-kind"
	parsed, err := parse(CommandDeferKind, command, args)
	if err != nil {
		return capacityapp.DeferRequest{}, err
	}
	if len(parsed.Positionals) != 1 {
		return capacityapp.DeferRequest{}, clipolicy.UsageErrorf(command, "name one kind; vrooli capacity kinds lists them")
	}
	req, err := parseQueued(command, parsed, now)
	if err != nil {
		return capacityapp.DeferRequest{}, err
	}
	if req.AskedByKind == "" {
		// This verb is also reachable from another computer, which passes on
		// nothing else about who is asking.
		return capacityapp.DeferRequest{}, clipolicy.UsageErrorf(command, "say who asked with --asked-by person:<name> or --asked-by agent:<name>")
	}
	req.Kind = parsed.Positionals[0]
	req.Inputs, err = parsePairs(command, "--input", parsed)
	return req, err
}

func parseQueued(command string, parsed commandtree.ParsedArgs, now time.Time) (capacityapp.DeferRequest, error) {
	demand, err := parseDemand(command, parsed)
	if err != nil {
		return capacityapp.DeferRequest{}, err
	}
	tier, err := parseTier(command, parsed.FlagValue("--tier"))
	if err != nil {
		return capacityapp.DeferRequest{}, err
	}
	req := capacityapp.DeferRequest{
		ID: parsed.FlagValue("--id"), NextRound: parsed.HasFlag("--next-round"), Owner: parsed.FlagValue("--owner"),
		Series: parsed.FlagValue("--series"), Tier: tier, Demand: demand, NoReclaim: parsed.HasFlag("--no-reclaim"),
	}
	if req.NextRound && strings.TrimSpace(req.ID) == "" {
		return capacityapp.DeferRequest{}, clipolicy.UsageErrorf(command, "--next-round needs the --id whose work it repeats")
	}
	if req.Run, err = parseDuration(command, "--run", parsed); err != nil {
		return capacityapp.DeferRequest{}, err
	}
	if req.Limit, err = parseDuration(command, "--limit", parsed); err != nil {
		return capacityapp.DeferRequest{}, err
	}
	if req.Start, req.After, err = parseStart(command, parsed, now); err != nil {
		return capacityapp.DeferRequest{}, err
	}
	if req.By, err = parseWhen(command, "--by", parsed.FlagValue("--by"), now); err != nil {
		return capacityapp.DeferRequest{}, err
	}
	if raw := strings.TrimSpace(parsed.FlagValue("--attempts")); raw != "" {
		if req.Attempts, err = strconv.Atoi(raw); err != nil || req.Attempts < 1 {
			return capacityapp.DeferRequest{}, clipolicy.UsageErrorf(command, "--attempts takes a positive number, got %q", raw)
		}
	}
	if raw := strings.TrimSpace(parsed.FlagValue("--asked-by")); raw != "" {
		kind, name, ok := strings.Cut(raw, ":")
		if !ok || name == "" || (kind != "person" && kind != schedule.AskedByAgent) {
			return capacityapp.DeferRequest{}, clipolicy.UsageErrorf(command, "--asked-by takes person:<name> or agent:<name>, got %q", raw)
		}
		req.AskedByKind, req.AskedBy = kind, name
	}
	return req, nil
}

// parseStart reads the one choice of when: --now, --at, or a quiet spell with
// an optional --after.
func parseStart(command string, parsed commandtree.ParsedArgs, now time.Time) (schedule.StartMode, time.Time, error) {
	at, err := parseWhen(command, "--at", parsed.FlagValue("--at"), now)
	if err != nil {
		return "", time.Time{}, err
	}
	after, err := parseWhen(command, "--after", parsed.FlagValue("--after"), now)
	if err != nil {
		return "", time.Time{}, err
	}
	switch {
	case parsed.HasFlag("--now") && at.IsZero() && after.IsZero():
		return schedule.StartNow, time.Time{}, nil
	case !parsed.HasFlag("--now") && !at.IsZero() && after.IsZero():
		return schedule.StartAt, at, nil
	case !parsed.HasFlag("--now") && at.IsZero():
		return schedule.StartQuiet, after, nil
	}
	return "", time.Time{}, clipolicy.UsageErrorf(command, "choose one of --now, --at and --after")
}

func parseDuration(command, flag string, parsed commandtree.ParsedArgs) (time.Duration, error) {
	raw := strings.TrimSpace(parsed.FlagValue(flag))
	if raw == "" {
		return 0, nil
	}
	value, err := time.ParseDuration(raw)
	if err != nil || value <= 0 {
		return 0, clipolicy.UsageErrorf(command, "%s takes a positive duration (45m), got %q", flag, raw)
	}
	return value, nil
}

func parsePairs(command, flag string, parsed commandtree.ParsedArgs) (map[string]string, error) {
	var out map[string]string
	for _, pair := range parsed.FlagValues(flag) {
		key, value, ok := strings.Cut(pair, "=")
		if !ok || strings.TrimSpace(key) == "" {
			return nil, clipolicy.UsageErrorf(command, "%s takes K=V, got %q", flag, pair)
		}
		if out == nil {
			out = map[string]string{}
		}
		out[key] = value
	}
	return out, nil
}

// JobRequest is a parsed `vrooli capacity job-...`.
type JobRequest struct {
	ID    string
	Start schedule.StartMode
	After time.Time
	Limit time.Duration
}

// ParseJobRequest parses the verbs that act on one job.
func ParseJobRequest(id CommandID, args []string, now time.Time) (JobRequest, error) {
	command := "capacity " + string(id)
	parsed, err := parse(id, command, args)
	if err != nil {
		return JobRequest{}, err
	}
	if len(parsed.Positionals) != 1 {
		return JobRequest{}, clipolicy.UsageErrorf(command, "name one job; vrooli capacity queue lists them")
	}
	req := JobRequest{ID: parsed.Positionals[0]}
	switch id {
	case CommandJobReschedule:
		if req.Start, req.After, err = parseStart(command, parsed, now); err != nil {
			return JobRequest{}, err
		}
		if parsed.HasFlag("--quiet") != (req.Start == schedule.StartQuiet && req.After.IsZero()) {
			return JobRequest{}, clipolicy.UsageErrorf(command, "choose one of --at, --after and --quiet")
		}
	case CommandJobExtend:
		if req.Limit, err = parseDuration(command, "--limit", parsed); err != nil {
			return JobRequest{}, err
		}
		if req.Limit == 0 {
			return JobRequest{}, clipolicy.UsageErrorf(command, "say the new limit with --limit, for example --limit 3h")
		}
	}
	return req, nil
}

// ParseQueueRun parses `vrooli capacity queue-run [--once]`.
func ParseQueueRun(args []string) (once bool, err error) {
	parsed, err := parse(CommandQueueRun, "capacity queue-run", args)
	return parsed.HasFlag("--once"), err
}

// ParseNone parses a verb that takes no arguments of its own.
func ParseNone(id CommandID, args []string) error {
	_, err := parse(id, "capacity "+string(id), args)
	return err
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
		if !out.Created {
			fmt.Fprintf(w, "%s is already known: it is %s, and nothing was queued\n", out.Job.ID, out.Job.State)
			_, err := fmt.Fprintf(w, "see it with: vrooli capacity job-show %s\n", out.Job.ID)
			return err
		}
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
			if job.FailureKind != "" {
				line += "  " + job.FailureKind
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
	if job.LimitSeconds > 0 {
		label += ", stopped after " + (time.Duration(job.LimitSeconds) * time.Second).String()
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
		fmt.Fprintf(w, "starts %s, from %s  attempts %d/%d  estimate %.0fs\n", job.Start, job.NotBefore.Local().Format(time.RFC3339), job.Attempts, job.MaxAttempts, job.Estimate.Seconds)
		if job.LimitSeconds > 0 {
			fmt.Fprintf(w, "stopped after %s\n", time.Duration(job.LimitSeconds*float64(time.Second)))
		}
		if job.AskedByKind != "" {
			fmt.Fprintf(w, "asked by %s %s\n", job.AskedByKind, job.AskedBy)
		}
		if job.FailureKind != "" {
			fmt.Fprintf(w, "failure: %s\n", job.FailureKind)
		}
		if job.Peak != (sharedcapacity.Demand{}) {
			fmt.Fprintf(w, "used at most %s\n", capacityapp.DescribeDemand(job.Peak))
		}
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

// RenderKinds renders the ready-made kinds of work.
func RenderKinds(w io.Writer, format cliout.Format, out []capacityapp.KindView) error {
	return cliout.RenderJSONOr(w, format, func(w io.Writer) error { return cliout.WriteJSON(w, map[string]any{"kinds": out}) }, func(w io.Writer) error {
		for _, kind := range out {
			state := ""
			if kind.Missing != "" {
				state = "  (install " + kind.Missing + ")"
			}
			fmt.Fprintf(w, "%s  %s%s\n    takes %s\n    gives %s\n    needs about %s\n", kind.ID, kind.Name, state, kind.Takes, kind.Gives, capacityapp.DescribeDemand(kind.Need))
			for _, input := range kind.Inputs {
				fmt.Fprintf(w, "    --input %s=...  %s\n", input.ID, input.Label)
				for _, choice := range input.Choices {
					fmt.Fprintf(w, "      %s  %s\n", choice.ID, capacityapp.DescribeDemand(choice.Need))
				}
			}
		}
		return nil
	})
}
