package tasks

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// ---- what a person types ----

func timeOf(raw string) (time.Time, error) {
	if at, err := time.Parse(time.RFC3339, raw); err == nil {
		return at, nil
	}
	for _, layout := range []string{"2006-01-02 15:04", "2006-01-02T15:04"} {
		if at, err := time.ParseInLocation(layout, raw, time.Local); err == nil {
			return at, nil
		}
	}
	return time.Time{}, fmt.Errorf("%q is not a time. Write it like 2027-01-31 22:00", raw)
}

func whenOf(raw string) (*tasksv1.When, error) {
	switch raw {
	case "now":
		return &tasksv1.When{Start: &tasksv1.When_Now{Now: true}}, nil
	case "", "quiet":
		return &tasksv1.When{Start: &tasksv1.When_Quiet{Quiet: true}}, nil
	}
	at, err := timeOf(raw)
	if err != nil {
		return nil, err
	}
	return &tasksv1.When{Start: &tasksv1.When_At{At: timestamppb.New(at)}}, nil
}

func durationOf(raw string) (*durationpb.Duration, error) {
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return nil, fmt.Errorf("%q is not a length of time. Write it like 90m or 3h", raw)
	}
	return durationpb.New(d), nil
}

var units = []struct {
	name  string
	bytes float64
}{{"TB", 1 << 40}, {"GB", 1 << 30}, {"MB", 1 << 20}}

// bytesOf reads a size the way computers are sold: 8GB is 8 times 2^30 bytes.
func bytesOf(raw string) (int64, error) {
	word := strings.ReplaceAll(strings.ToUpper(strings.ReplaceAll(raw, " ", "")), "IB", "B")
	for _, unit := range units {
		if number, ok := strings.CutSuffix(word, unit.name); ok {
			if n, err := strconv.ParseFloat(number, 64); err == nil && n > 0 && n < 1e6 {
				return int64(n * unit.bytes), nil
			}
		}
	}
	return 0, fmt.Errorf("%q is not a size. Write it like 8GB or 512MB", raw)
}

// needOf is what was typed, or nil when nothing was.
func needOf(ctx cliapp.RunContext) (*tasksv1.Need, error) {
	need, given := &tasksv1.Need{Basis: tasksv1.NeedBasis_NEED_BASIS_TYPED}, false
	var err error
	if raw := ctx.Flag("cores"); raw != "" {
		given = true
		if need.Cores, err = strconv.ParseFloat(raw, 64); err != nil || !(need.Cores > 0 && need.Cores < 1e5) {
			return nil, fmt.Errorf("%q is not a number of cores", raw)
		}
	}
	for name, field := range map[string]*int64{"memory": &need.MemoryBytes, "gpu-memory": &need.GpuMemoryBytes} {
		if raw := ctx.Flag(name); raw != "" {
			given = true
			if *field, err = bytesOf(raw); err != nil {
				return nil, err
			}
		}
	}
	if raw := ctx.Flag("takes"); raw != "" {
		given = true
		if need.Expected, err = durationOf(raw); err != nil {
			return nil, err
		}
	}
	if !given {
		return nil, nil
	}
	return need, nil
}

var rules = map[string]tasksv1.RepeatRule{"day": tasksv1.RepeatRule_REPEAT_RULE_DAILY, "weekday": tasksv1.RepeatRule_REPEAT_RULE_WEEKDAYS, "week": tasksv1.RepeatRule_REPEAT_RULE_WEEKLY}

func specOf(ctx cliapp.RunContext) (*tasksv1.TaskSpec, error) {
	spec := &tasksv1.TaskSpec{Title: ctx.Flag("title"), KindId: ctx.Flag("kind"), AlwaysOn: ctx.BoolFlag("always-on"), Inputs: map[string]string{}}
	argv := ctx.Positionals("command")
	switch {
	case spec.KindId == "" && len(argv) == 0:
		return nil, fmt.Errorf("say what to run: --kind, or a command after --")
	case spec.KindId != "" && len(argv) > 0:
		return nil, fmt.Errorf("give --kind or a command, not both")
	case len(argv) > 0:
		spec.Command = &tasksv1.Command{Argv: argv, Dir: ctx.Flag("dir")}
	}
	for _, input := range ctx.FlagValues("input") {
		name, value, ok := strings.Cut(input, "=")
		if !ok || name == "" {
			return nil, fmt.Errorf("--input %q must be name=value", input)
		}
		spec.Inputs[name] = value
	}
	var err error
	if spec.When, err = whenOf(ctx.Flag("when")); err != nil {
		return nil, err
	}
	if spec.Need, err = needOf(ctx); err != nil {
		return nil, err
	}
	if raw := ctx.Flag("limit"); raw != "" {
		if spec.TimeLimit, err = durationOf(raw); err != nil {
			return nil, err
		}
	}
	if every := ctx.Flag("every"); every != "" {
		zone := ctx.Flag("time-zone")
		if zone == "" {
			if zone = localZone(); zone == "" {
				return nil, fmt.Errorf("this computer does not name its time zone: add --time-zone, such as Europe/Paris")
			}
		}
		spec.Repeat = &tasksv1.Repeat{Rule: rules[every], TimeZone: zone}
	}
	send, back := ctx.Flag("send"), ctx.Flag("return")
	if send != "" || back != "" {
		spec.Files = &tasksv1.Files{}
		for raw, field := range map[*string]*string{&send: &spec.Files.SendPath, &back: &spec.Files.ReturnPath} {
			if *raw == "" {
				continue
			}
			if *field, err = filepath.Abs(*raw); err != nil {
				return nil, err
			}
		}
	}
	return spec, nil
}

// localZone is this computer's IANA time zone name, or empty when it has none.
func localZone() string {
	names := []string{os.Getenv("TZ"), time.Local.String()}
	if link, err := os.Readlink("/etc/localtime"); err == nil {
		if _, name, ok := strings.Cut(link, "zoneinfo/"); ok {
			names = append(names, name)
		}
	}
	for _, name := range names {
		if name == "" || name == "Local" {
			continue
		}
		if _, err := time.LoadLocation(name); err == nil {
			return name
		}
	}
	return ""
}

// ---- what a person reads ----

var states = map[tasksv1.TaskState]string{
	tasksv1.TaskState_TASK_STATE_NEEDS_COMPUTER: "needs a computer", tasksv1.TaskState_TASK_STATE_WAITING_FOR_COMPUTER: "waiting for its computer",
	tasksv1.TaskState_TASK_STATE_PLANNED: "planned", tasksv1.TaskState_TASK_STATE_RUNNING: "running", tasksv1.TaskState_TASK_STATE_DONE: "done",
	tasksv1.TaskState_TASK_STATE_FAILED: "failed", tasksv1.TaskState_TASK_STATE_STOPPED: "stopped",
	tasksv1.TaskState_TASK_STATE_WAITING_FOR_ANSWER: "waiting for an answer", tasksv1.TaskState_TASK_STATE_ALWAYS_ON: "always on",
}

func size(bytes int64) string {
	for _, unit := range units {
		if float64(bytes) >= unit.bytes {
			return strconv.FormatFloat(float64(bytes)/unit.bytes, 'f', 1, 64) + " " + unit.name
		}
	}
	return "under 1 MB"
}

// lost is the failure kind of a run whose end nobody saw.
const lost = "computer_lost"

func failureLine(f *tasksv1.Failure) string {
	if f.GetKind() == lost {
		return "We lost track of it. " + f.GetDetail()
	}
	return strings.TrimSpace("Failed: " + strings.ReplaceAll(f.GetKind(), "_", " ") + " " + f.GetDetail())
}

func clock(at *timestamppb.Timestamp) string { return at.AsTime().Local().Format("Mon 2 Jan 15:04") }

func taskLine(t *tasksv1.Task) string {
	where := t.GetComputerName()
	if where == "" {
		where = "no computer"
	}
	state := states[t.GetState()]
	if t.GetState() == tasksv1.TaskState_TASK_STATE_FAILED && t.GetFailure().GetKind() == lost {
		state = "lost track of"
	}
	line := fmt.Sprintf("%s  %s  %s on %s", t.GetId(), t.GetSpec().GetTitle(), state, where)
	if t.GetState() == tasksv1.TaskState_TASK_STATE_PLANNED && t.StartsAt != nil {
		line += ", starts " + clock(t.StartsAt)
	}
	if t.GetHoldDetail() != "" {
		line += ". " + t.HoldDetail
	}
	if t.GetStale() {
		line += ". Its computer is not answering"
		if t.ObservedAt != nil {
			line += "; last known " + clock(t.ObservedAt)
		}
	}
	return line
}

func renderTasks(ctx cliapp.RunContext, list *tasksv1.ListTasksResponse) error {
	summary := []string{fmt.Sprintf("%d tasks.", len(list.Tasks))}
	if len(list.UnreadComputerIds) > 0 {
		summary = append(summary, "Not answering just now: "+strings.Join(list.UnreadComputerIds, ", ")+". Their tasks are as last known.")
	}
	if len(list.UnreadApps) > 0 {
		summary = append(summary, "Could not be read, so their work is missing here: "+strings.Join(list.UnreadApps, ", ")+".")
	}
	var lines []string
	for _, t := range list.Tasks {
		lines = append(lines, taskLine(t))
	}
	return cliapp.RenderProtoList(ctx, list, cliapp.ListReport{Summary: summary, ResultsHeading: "Tasks", Results: lines})
}

func details(t *tasksv1.Task) []string {
	lines := []string{"Needs " + needLine(t.GetSpec().GetNeed())}
	finished := "Finished "
	if t.GetState() == tasksv1.TaskState_TASK_STATE_FAILED && t.GetFailure().GetKind() == lost {
		finished = "Lost "
	}
	for name, at := range map[string]*timestamppb.Timestamp{"Started ": t.StartedAt, finished: t.FinishedAt} {
		if at != nil {
			lines = append(lines, name+clock(at))
		}
	}
	if t.Measured != nil {
		lines = append(lines, "Used at most "+needLine(t.Measured))
	}
	if f := t.Failure; f != nil {
		lines = append(lines, failureLine(f))
	}
	if t.GetState() == tasksv1.TaskState_TASK_STATE_RUNNING && t.StartedAt == nil && t.GetSpec().GetTimeLimit() != nil {
		// Only a queue that keeps limits says when a run began.
		lines = append(lines, "Its time limit is not kept: the Vrooli on that computer does not keep time limits yet")
	}
	if t.Suggested != nil {
		lines = append(lines, "Look for "+needLine(t.Suggested))
	}
	for _, round := range t.NextRounds {
		lines = append(lines, "Next "+clock(round))
	}
	if t.OwnerApp != "" {
		lines = append(lines, "Belongs to "+t.OwnerApp+". Change it there")
	}
	return lines
}

func needLine(n *tasksv1.Need) string {
	if n == nil {
		return "unknown"
	}
	var parts []string
	if n.Cores > 0 {
		parts = append(parts, strconv.FormatFloat(n.Cores, 'f', -1, 64)+" cores")
	}
	if n.MemoryBytes > 0 {
		parts = append(parts, size(n.MemoryBytes)+" memory")
	}
	if n.GpuMemoryBytes > 0 {
		parts = append(parts, size(n.GpuMemoryBytes)+" graphics memory")
	}
	if n.Expected != nil {
		parts = append(parts, "about "+n.Expected.AsDuration().Round(time.Second).String())
	}
	line := strings.Join(parts, ", ")
	switch n.Basis {
	case tasksv1.NeedBasis_NEED_BASIS_GUESS:
		line += " (a guess)"
	case tasksv1.NeedBasis_NEED_BASIS_LAST_RUNS:
		line += fmt.Sprintf(" (from %d past runs)", n.Runs)
	case tasksv1.NeedBasis_NEED_BASIS_MODEL_SIZE:
		line += " (from the model's size)"
	case tasksv1.NeedBasis_NEED_BASIS_MEASURED:
		line += " (from a trial)"
	}
	return line
}

func kindLines(kinds []*tasksv1.TaskKind) []string {
	var lines []string
	for _, k := range kinds {
		line := k.Id + "  " + k.Name + ": " + needLine(k.Need)
		for _, in := range k.Inputs {
			mark := ""
			if in.Required {
				mark = ", required"
			}
			line += fmt.Sprintf("; --input %s=<%s%s>", in.Id, in.Type, mark)
		}
		if k.Install != "" {
			line += ". " + k.Install
		}
		lines = append(lines, line)
	}
	return lines
}

func placesSummary(places []*tasksv1.Placement) string {
	for _, p := range places {
		if p.Suggested {
			return "Best choice: " + p.ComputerName + " (" + p.Id + ")"
		}
	}
	return "Nothing has room for it."
}

func placeLines(places []*tasksv1.Placement) []string {
	var lines []string
	for _, p := range places {
		line := p.Id + "  " + p.ComputerName + "  "
		if p.Fits {
			line += "fits"
			if p.StartsAt != nil {
				line += ", starts " + clock(p.StartsAt)
			}
		} else {
			line += "does not fit"
		}
		for _, s := range p.Short {
			line += "; " + shortage(s)
		}
		lines = append(lines, line)
	}
	return lines
}

func shortage(s *tasksv1.Shortage) string {
	name := strings.ReplaceAll(s.Kind, "_", " ")
	switch s.Kind {
	case "memory", "gpu_memory":
		name += fmt.Sprintf(": needs %s, has %s", size(int64(s.Needs)), size(int64(s.Has)))
	case "cores":
		name += fmt.Sprintf(": needs %g, has %g", s.Needs, s.Has)
	}
	if s.At != nil {
		name += " " + clock(s.At)
	}
	if s.Detail != "" {
		name += " (" + s.Detail + ")"
	}
	return name
}

func trialLine(t *tasksv1.Trial) string {
	line := t.GetId() + "  " + t.GetState()
	if t.GetMeasured() != nil {
		line += ": used at most " + needLine(t.Measured)
	}
	if f := t.GetFailure(); f != nil {
		line += ". " + failureLine(f)
	}
	return line
}
