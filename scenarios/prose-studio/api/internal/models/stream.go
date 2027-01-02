package models

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type streamCursor struct{ events, progress int }

func cursor(s string) (streamCursor, bool) {
	var c streamCursor
	if s == "" {
		return c, true
	}
	n, e := fmt.Sscanf(s, "%d.%d", &c.events, &c.progress)
	return c, n == 2 && e == nil && c.events >= 0 && c.progress >= 0 && c.String() == s
}

func (c streamCursor) String() string { return fmt.Sprintf("%d.%d", c.events, c.progress) }

var (
	streamToken        = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
	streamBeatInterval = 15 * time.Second
)

func token(value string) string {
	value = strings.TrimSpace(value)
	if !streamToken.MatchString(value) {
		return ""
	}
	return value
}

func safeTime(value string) string {
	parsed, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(value))
	if err != nil {
		return ""
	}
	return parsed.UTC().Format(time.RFC3339Nano)
}

func safeLoss(value *float64) *float64 {
	if value == nil || math.IsNaN(*value) || math.IsInf(*value, 0) || *value < -1e6 || *value > 1e6 {
		return nil
	}
	copy := *value
	return &copy
}

func safeCount(value int) int {
	if value < 0 || value > 1_000_000 {
		return 0
	}
	return value
}

func safeDuration(value int64) int64 {
	if value < 0 || value > 366*24*3600 {
		return 0
	}
	return value
}

func safePercent(value int) int {
	if value < 0 || value > 100 {
		return 0
	}
	return value
}

type forgeWatchLine struct {
	Type            string              `json:"type"`
	JobID           string              `json:"job_id"`
	At              string              `json:"at"`
	State           string              `json:"state"`
	EventIndex      int                 `json:"event_index"`
	ProgressIndex   int                 `json:"progress_index"`
	Phase           string              `json:"phase"`
	Step            int                 `json:"step"`
	Total           int                 `json:"total"`
	Loss            *float64            `json:"loss"`
	Checkpoint      string              `json:"checkpoint"`
	LastHeartbeat   string              `json:"last_heartbeat"`
	ElapsedSeconds  int64               `json:"elapsed_seconds"`
	EstimateSeconds int64               `json:"estimate_seconds"`
	Job             *forgeWatchJob      `json:"job"`
	Progress        *forgeWatchProgress `json:"progress"`
}

type forgeWatchJob struct {
	Attempt   int             `json:"attempt"`
	CreatedAt string          `json:"created_at"`
	UpdatedAt string          `json:"updated_at"`
	Plan      json.RawMessage `json:"plan"`
}

type forgeWatchProgress struct {
	Kind            string   `json:"kind"`
	Percent         int      `json:"percent"`
	StepID          string   `json:"step_id"`
	Step            int      `json:"step"`
	Total           int      `json:"total"`
	Loss            *float64 `json:"loss"`
	Checkpoint      string   `json:"checkpoint"`
	ElapsedSeconds  int64    `json:"elapsed_seconds"`
	EstimateSeconds int64    `json:"estimate_seconds"`
}

type streamJob struct {
	Attempt   int    `json:"attempt"`
	CreatedAt string `json:"created_at,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

type streamProgress struct {
	Kind    string `json:"kind"`
	Percent int    `json:"percent"`
	StepID  string `json:"step_id"`
}

type streamLine struct {
	Type            string          `json:"type"`
	ID              string          `json:"job_id"`
	At              string          `json:"at"`
	State           string          `json:"state"`
	EventIndex      int             `json:"event_index"`
	ProgressIndex   int             `json:"progress_index"`
	Phase           string          `json:"phase,omitempty"`
	Step            int             `json:"step,omitempty"`
	Total           int             `json:"total,omitempty"`
	Loss            *float64        `json:"loss,omitempty"`
	Checkpoint      string          `json:"checkpoint,omitempty"`
	LastHeartbeat   string          `json:"last_heartbeat,omitempty"`
	ElapsedSeconds  int64           `json:"elapsed_seconds,omitempty"`
	EstimateSeconds int64           `json:"estimate_seconds,omitempty"`
	Job             *streamJob      `json:"job,omitempty"`
	Progress        *streamProgress `json:"progress,omitempty"`
	planTotal       int
	planSteps       map[string]int
}

func planSteps(raw json.RawMessage) (int, map[string]int) {
	if len(raw) == 0 || strings.TrimSpace(string(raw)) == "null" {
		return 0, nil
	}
	var plan struct {
		Steps []struct {
			ID string `json:"id"`
		} `json:"steps"`
	}
	if json.Unmarshal(raw, &plan) != nil {
		return 0, nil
	}
	steps := make(map[string]int, len(plan.Steps))
	for index, step := range plan.Steps {
		if id := token(step.ID); id != "" {
			steps[id] = index + 1
		}
	}
	return safeCount(len(plan.Steps)), steps
}

// line keeps the closed, redacted progress contract; raw messages and plans never enter it.
func (raw forgeWatchLine) line() streamLine {
	out := streamLine{
		Type:            token(raw.Type),
		ID:              token(raw.JobID),
		At:              safeTime(raw.At),
		State:           token(raw.State),
		EventIndex:      raw.EventIndex,
		ProgressIndex:   raw.ProgressIndex,
		Phase:           token(raw.Phase),
		Step:            safeCount(raw.Step),
		Total:           safeCount(raw.Total),
		Loss:            safeLoss(raw.Loss),
		Checkpoint:      token(raw.Checkpoint),
		LastHeartbeat:   safeTime(raw.LastHeartbeat),
		ElapsedSeconds:  safeDuration(raw.ElapsedSeconds),
		EstimateSeconds: safeDuration(raw.EstimateSeconds),
	}
	if raw.Job != nil {
		out.applyJob(raw.Job)
	}
	if raw.Progress != nil {
		out.applyProgress(raw.Progress)
	}
	out.deriveElapsed()
	return out
}

func (out *streamLine) applyJob(raw *forgeWatchJob) {
	out.Job = &streamJob{Attempt: raw.Attempt, CreatedAt: safeTime(raw.CreatedAt), UpdatedAt: safeTime(raw.UpdatedAt)}
	out.planTotal, out.planSteps = planSteps(raw.Plan)
	if out.At == "" {
		out.At = out.Job.UpdatedAt
	}
}

func (out *streamLine) applyProgress(p *forgeWatchProgress) {
	out.Progress = &streamProgress{Kind: token(p.Kind), Percent: safePercent(p.Percent), StepID: token(p.StepID)}
	if out.Phase == "" {
		out.Phase = token(p.Kind)
	}
	if out.Step == 0 {
		out.Step = safeCount(p.Step)
	}
	if out.Total == 0 {
		out.Total = safeCount(p.Total)
	}
	if out.Loss == nil {
		out.Loss = safeLoss(p.Loss)
	}
	if out.Checkpoint == "" {
		out.Checkpoint = token(p.Checkpoint)
	}
	if out.ElapsedSeconds == 0 {
		out.ElapsedSeconds = safeDuration(p.ElapsedSeconds)
	}
	if out.EstimateSeconds == 0 {
		out.EstimateSeconds = safeDuration(p.EstimateSeconds)
	}
}

func (out *streamLine) deriveElapsed() {
	if out.ElapsedSeconds != 0 || out.Job == nil || out.Job.CreatedAt == "" || out.At == "" {
		return
	}
	start, e1 := time.Parse(time.RFC3339Nano, out.Job.CreatedAt)
	end, e2 := time.Parse(time.RFC3339Nano, out.At)
	if e1 == nil && e2 == nil && end.After(start) {
		out.ElapsedSeconds = safeDuration(int64(end.Sub(start).Seconds()))
	}
}

func (c *streamCursor) advance(line streamLine) bool {
	switch line.Type {
	case "snapshot", "heartbeat":
		return true
	case "event":
		if line.EventIndex != c.events {
			return false
		}
		c.events++
	case "progress":
		if line.ProgressIndex != c.progress {
			return false
		}
		c.progress++
	default:
		return false
	}
	return true
}

func requestCursor(r *http.Request) (streamCursor, bool) {
	value := r.URL.Query().Get("cursor")
	if value == "" {
		value = r.Header.Get("Last-Event-ID")
	}
	return cursor(value)
}

// A cursor is the next pair of durable Forge ledger offsets.
func jobEvents() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		pos, ok := requestCursor(r)
		if !ok || !resourceID.MatchString(id) {
			writeError(w, 400, "invalid job ID or cursor")
			return
		}
		flush, ok := w.(http.Flusher)
		if !ok {
			writeError(w, 500, "streaming unsupported")
			return
		}
		args := []string{"jobs", "watch", "--id", id, "--follow", "--json", "--from-event", strconv.Itoa(pos.events), "--from-progress", strconv.Itoa(pos.progress)}
		if root := strings.TrimSpace(os.Getenv("MODEL_FORGE_ROOT")); root != "" {
			args = append(args, "--root", root)
		}
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		cmd, buildErr := forgeCommand(ctx, args...)
		if buildErr != nil {
			writeError(w, 400, "invalid job watch arguments")
			return
		}
		out, e := cmd.StdoutPipe()
		if e != nil || cmd.Start() != nil {
			writeError(w, 502, "Forge watcher unavailable")
			return
		}
		lines := make(chan streamLine)
		done := make(chan error, 1)
		go func() {
			scanWatch(ctx, id, cmd, out, cancel, lines, done)
			close(lines)
		}()
		defer func() {
			cancel()
			for range lines {
			}
		}()
		streamWatch(ctx, r, w, flush, pos, lines, done)
	}
}

func scanWatch(ctx context.Context, id string, cmd *exec.Cmd, out io.Reader, cancel context.CancelFunc, lines chan<- streamLine, done chan<- error) {
	scan := bufio.NewScanner(out)
	scan.Buffer(make([]byte, 65536), 16<<20)
	var err error
	for scan.Scan() {
		var raw forgeWatchLine
		if json.Unmarshal(scan.Bytes(), &raw) != nil || raw.JobID != id {
			err = fmt.Errorf("invalid stream")
			cancel()
			break
		}
		line := raw.line()
		select {
		case lines <- line:
		case <-ctx.Done():
		}
	}
	if scan.Err() != nil {
		err = scan.Err()
		cancel()
	}
	if e := cmd.Wait(); e != nil {
		err = e
	}
	done <- err
}

type streamMeta struct {
	state   string
	started time.Time
	steps   map[string]int
	total   int
}

func (m *streamMeta) observe(line *streamLine) {
	if line.State != "" {
		m.state = line.State
	}
	m.observeSnapshot(line)
	if line.Type == "progress" {
		m.annotateProgress(line)
	}
	m.annotateElapsed(line)
}

func (m *streamMeta) observeSnapshot(line *streamLine) {
	if line.Type != "snapshot" {
		return
	}
	if line.planTotal > 0 {
		m.total = line.planTotal
		m.steps = line.planSteps
	}
	if start, err := time.Parse(time.RFC3339Nano, line.At); err == nil {
		m.started = start
	}
	if m.total > 0 && line.Total == 0 {
		line.Total = m.total
	}
}

func (m *streamMeta) annotateProgress(line *streamLine) {
	if line.Total == 0 {
		line.Total = m.total
	}
	if line.Step == 0 && line.Progress != nil {
		line.Step = m.steps[line.Progress.StepID]
	}
}

func (m *streamMeta) annotateElapsed(line *streamLine) {
	if line.ElapsedSeconds != 0 || m.started.IsZero() {
		return
	}
	at, err := time.Parse(time.RFC3339Nano, line.At)
	if err != nil || !at.After(m.started) {
		return
	}
	line.ElapsedSeconds = safeDuration(int64(at.Sub(m.started).Seconds()))
}

func streamWatch(ctx context.Context, r *http.Request, w http.ResponseWriter, flush http.Flusher, pos streamCursor, lines <-chan streamLine, done <-chan error) {
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	id := r.PathValue("id")
	tick := time.NewTicker(streamBeatInterval)
	defer tick.Stop()
	var meta streamMeta
	for {
		select {
		case <-ctx.Done():
			if r.Context().Err() == nil {
				fmt.Fprint(w, "event: disconnected\ndata: {}\n\n")
				flush.Flush()
			}
			return
		case <-tick.C:
			now := time.Now().UTC().Format(time.RFC3339Nano)
			beat := encode(streamLine{Type: "heartbeat", ID: id, At: now, State: meta.state, LastHeartbeat: now})
			if _, e := fmt.Fprintf(w, "event: heartbeat\ndata: %s\n\n", beat); e != nil {
				return
			}
		case line, open := <-lines:
			if !open {
				if <-done != nil {
					fmt.Fprint(w, "event: disconnected\ndata: {}\n\n")
					flush.Flush()
				}
				return
			}
			meta.observe(&line)
			if !pos.send(w, line) {
				flush.Flush()
				return
			}
		}
		flush.Flush()
	}
}

func (pos *streamCursor) send(w http.ResponseWriter, line streamLine) bool {
	if !pos.advance(line) {
		fmt.Fprint(w, "event: resnapshot\nid:\ndata: {}\n\n")
		return false
	}
	if _, e := fmt.Fprintf(w, "id: %s\ndata: %s\n\n", pos, encode(line)); e != nil {
		return false
	}
	return true
}
