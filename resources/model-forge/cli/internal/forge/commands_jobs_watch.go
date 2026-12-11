package forge

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/vrooli/vrooli/packages/modelvariant"
)

const watchSchema = "model-forge.job-watch/v1"

type watchLine struct {
	Schema        string                      `json:"schema"`
	Type          string                      `json:"type"`
	JobID         string                      `json:"job_id"`
	At            time.Time                   `json:"at,omitempty"`
	State         string                      `json:"state,omitempty"`
	Event         *modelvariant.Event         `json:"event,omitempty"`
	EventIndex    int                         `json:"event_index,omitempty"`
	Progress      *modelvariant.ProgressEvent `json:"progress,omitempty"`
	ProgressIndex int                         `json:"progress_index,omitempty"`
	Job           *modelvariant.JobRecord     `json:"job,omitempty"`
}

func runJobsWatch(deps Deps, args []string) error {
	fs := flag.NewFlagSet("jobs watch", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	jobID := fs.String("id", "", "Job id")
	rootFlag := fs.String("root", "", "Data root override")
	follow := fs.Bool("follow", false, "Keep watching until the job reaches a terminal state")
	interval := fs.Duration("interval", 750*time.Millisecond, "Poll interval")
	fromEvent := fs.Int("from-event", 0, "First event index to emit")
	fromProgress := fs.Int("from-progress", 0, "First progress index to emit")
	asJSON := fs.Bool("json", false, "Emit newline-delimited JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *jobID == "" {
		return errors.New("--id is required and positional arguments are not accepted")
	}
	if *interval < 100*time.Millisecond {
		return errors.New("--interval must be at least 100ms")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	store, err := openStore(deps, root)
	if err != nil {
		return err
	}
	record, err := store.Get(context.Background(), *jobID)
	if err != nil {
		return err
	}
	eventIndex := clampIndex(*fromEvent, 0, len(record.Events))
	progressIndex := clampIndex(*fromProgress, 0, len(record.Progress))
	emit := func(line watchLine) error {
		if *asJSON {
			return writeJSONLine(deps.Stdout, line)
		}
		switch line.Type {
		case "snapshot":
			_, err := fmt.Fprintf(deps.Stdout, "job %s state=%s updated=%s\n", line.JobID, line.State, line.At.UTC().Format(time.RFC3339))
			return err
		case "event":
			_, err := fmt.Fprintf(deps.Stdout, "event [%d] %s -> %s  %s\n", line.EventIndex, emptyDash(string(line.Event.From)), line.Event.To, line.Event.Reason)
			return err
		case "progress":
			percent := ""
			if line.Progress.Percent > 0 {
				percent = fmt.Sprintf(" %d%%", line.Progress.Percent)
			}
			step := ""
			if line.Progress.StepID != "" {
				step = " [" + line.Progress.StepID + "]"
			}
			_, err := fmt.Fprintf(deps.Stdout, "progress [%d]%s%s %s: %s\n", line.ProgressIndex, percent, step, line.Progress.Kind, line.Progress.Message)
			return err
		default:
			return nil
		}
	}
	// The snapshot intentionally omits the result, event list, and progress
	// list: those are emitted separately below, and a large case payload must
	// not make the first SSE frame unbounded.
	snapshot := record
	snapshot.Result = nil
	snapshot.Events = nil
	snapshot.Progress = nil
	if err := emit(watchLine{
		Schema: watchSchema, Type: "snapshot", JobID: record.JobID, At: record.UpdatedAt,
		State: string(record.State), Job: &snapshot,
	}); err != nil {
		return err
	}
	drain := func(current modelvariant.JobRecord) error {
		for eventIndex < len(current.Events) {
			event := current.Events[eventIndex]
			if err := emit(watchLine{Schema: watchSchema, Type: "event", JobID: current.JobID, At: event.At, State: string(current.State), Event: &event, EventIndex: eventIndex}); err != nil {
				return err
			}
			eventIndex++
		}
		for progressIndex < len(current.Progress) {
			event := current.Progress[progressIndex]
			if err := emit(watchLine{Schema: watchSchema, Type: "progress", JobID: current.JobID, At: event.At, State: string(current.State), Progress: &event, ProgressIndex: progressIndex}); err != nil {
				return err
			}
			progressIndex++
		}
		return nil
	}
	if err := drain(record); err != nil {
		return err
	}
	if !*follow || record.State.Terminal() {
		return nil
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ticker := time.NewTicker(*interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			current, err := store.Get(context.Background(), *jobID)
			if err != nil {
				return err
			}
			if err := drain(current); err != nil {
				return err
			}
			if current.State.Terminal() {
				return nil
			}
		}
	}
}

func clampIndex(value, low, high int) int {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

func writeJSONLine(w io.Writer, value any) error {
	encoder := json.NewEncoder(w)
	return encoder.Encode(value)
}

func runJobsLogs(deps Deps, args []string) error {
	fs := flag.NewFlagSet("jobs logs", flag.ContinueOnError)
	fs.SetOutput(deps.Stderr)
	jobID := fs.String("id", "", "Job id")
	step := fs.String("step", "", "Only the log for this step id")
	tail := fs.Int("tail", 200, "Lines per log")
	follow := fs.Bool("follow", false, "Follow appended log lines until the job is terminal")
	interval := fs.Duration("interval", 750*time.Millisecond, "Follow poll interval")
	rootFlag := fs.String("root", "", "Data root override")
	asJSON := fs.Bool("json", false, "Emit JSON (newline-delimited when following)")
	fs.SetOutput(deps.Stderr)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *jobID == "" {
		return errors.New("--id is required and positional arguments are not accepted")
	}
	if *tail < 0 || *tail > 10000 {
		return errors.New("--tail must be in 0..10000")
	}
	if *interval < 100*time.Millisecond {
		return errors.New("--interval must be at least 100ms")
	}
	root, err := resolveRoot(deps, *rootFlag)
	if err != nil {
		return err
	}
	store, err := openStore(deps, root)
	if err != nil {
		return err
	}
	record, err := store.Get(context.Background(), *jobID)
	if err != nil {
		return err
	}
	artifactDir := filepath.Join(root, "artifacts", record.JobID)
	logs, err := findJobLogs(artifactDir, *step)
	if err != nil {
		return err
	}
	type logPayload struct {
		Path   string   `json:"path"`
		StepID string   `json:"step_id"`
		Lines  []string `json:"lines"`
	}
	payloads := make([]logPayload, 0, len(logs))
	offsets := map[string]int64{}
	for _, path := range logs {
		lines, size, err := tailLines(path, *tail)
		if err != nil {
			return err
		}
		offsets[path] = size
		payloads = append(payloads, logPayload{Path: path, StepID: stepIDFromLog(path), Lines: lines})
	}
	if *asJSON && !*follow {
		return writeJSON(deps.Stdout, map[string]any{"job_id": record.JobID, "logs": payloads})
	}
	if !*asJSON {
		for _, payload := range payloads {
			if _, err := fmt.Fprintf(deps.Stdout, "== %s (%s) ==\n", payload.Path, payload.StepID); err != nil {
				return err
			}
			for _, line := range payload.Lines {
				if _, err := fmt.Fprintln(deps.Stdout, line); err != nil {
					return err
				}
			}
		}
	} else {
		for _, payload := range payloads {
			for _, line := range payload.Lines {
				if err := writeJSONLine(deps.Stdout, map[string]any{"type": "log", "path": payload.Path, "step_id": payload.StepID, "line": line}); err != nil {
					return err
				}
			}
		}
	}
	if !*follow {
		return nil
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ticker := time.NewTicker(*interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			logs, err := findJobLogs(artifactDir, *step)
			if err != nil {
				return err
			}
			for _, path := range logs {
				offset, ok := offsets[path]
				if !ok {
					offset = 0
				}
				lines, size, err := readFrom(path, offset)
				if err != nil {
					return err
				}
				offsets[path] = size
				for _, line := range lines {
					if *asJSON {
						if err := writeJSONLine(deps.Stdout, map[string]any{"type": "log", "path": path, "step_id": stepIDFromLog(path), "line": line}); err != nil {
							return err
						}
					} else if _, err := fmt.Fprintln(deps.Stdout, line); err != nil {
						return err
					}
				}
			}
			current, err := store.Get(context.Background(), *jobID)
			if err != nil {
				return err
			}
			if current.State.Terminal() {
				return nil
			}
		}
	}
}

func findJobLogs(dir, stepFilter string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list job logs: %w", err)
	}
	filter := strings.TrimSpace(stepFilter)
	logs := make([]string, 0)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".log") {
			continue
		}
		if filter != "" && stepIDFromLog(entry.Name()) != filter {
			continue
		}
		logs = append(logs, filepath.Join(dir, entry.Name()))
	}
	sort.Strings(logs)
	return logs, nil
}

func stepIDFromLog(path string) string {
	name := filepath.Base(path)
	name = strings.TrimSuffix(name, ".log")
	if index := strings.Index(name, "-"); index >= 0 {
		return name[index+1:]
	}
	return name
}

func tailLines(path string, lines int) ([]string, int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, 0, err
	}
	if lines == 0 {
		return nil, info.Size(), nil
	}
	const maxTailBytes = 1 << 20
	start := info.Size() - maxTailBytes
	if start < 0 {
		start = 0
	}
	if _, err := file.Seek(start, io.SeekStart); err != nil {
		return nil, 0, err
	}
	body, err := io.ReadAll(io.LimitReader(file, maxTailBytes))
	if err != nil {
		return nil, 0, err
	}
	all := splitLines(string(body))
	if start > 0 && len(all) > 0 {
		all = all[1:] // the first line may be partial
	}
	if len(all) > lines {
		all = all[len(all)-lines:]
	}
	return all, info.Size(), nil
}

func readFrom(path string, offset int64) ([]string, int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, offset, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, offset, err
	}
	if info.Size() <= offset {
		return nil, offset, nil
	}
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		return nil, offset, err
	}
	body, err := io.ReadAll(io.LimitReader(file, 1<<20))
	if err != nil {
		return nil, offset, err
	}
	return splitLines(string(body)), offset + int64(len(body)), nil
}

func splitLines(value string) []string {
	out := make([]string, 0)
	scanner := bufio.NewScanner(strings.NewReader(value))
	scanner.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for scanner.Scan() {
		out = append(out, scanner.Text())
	}
	return out
}
