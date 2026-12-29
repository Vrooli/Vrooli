package models

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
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

type streamLine struct {
	Type          string `json:"type"`
	ID            string `json:"job_id"`
	At            string `json:"at"`
	State         string `json:"state"`
	EventIndex    int    `json:"event_index"`
	ProgressIndex int    `json:"progress_index"`
	Job           *struct {
		Attempt int `json:"attempt"`
	} `json:"job,omitempty"`
	Progress *struct {
		Kind    string `json:"kind"`
		Percent int    `json:"percent"`
		Step    string `json:"step_id"`
	} `json:"progress,omitempty"`
}

func (c *streamCursor) advance(line streamLine) bool {
	switch line.Type {
	case "snapshot":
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

// A cursor is the next pair of durable Forge ledger offsets. Discard raw
// log messages, plans and event reasons before anything reaches the stream.
func jobEvents() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		pos, ok := cursor(r.Header.Get("Last-Event-ID"))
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
		cmd := exec.CommandContext(ctx, "resource-model-forge", args...)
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
		var line streamLine
		if json.Unmarshal(scan.Bytes(), &line) != nil || line.ID != id {
			err = fmt.Errorf("invalid stream")
			cancel()
			break
		}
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

func streamWatch(ctx context.Context, r *http.Request, w http.ResponseWriter, flush http.Flusher, pos streamCursor, lines <-chan streamLine, done <-chan error) {
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			if r.Context().Err() == nil {
				fmt.Fprint(w, "event: disconnected\ndata: {}\n\n")
				flush.Flush()
			}
			return
		case <-tick.C:
			if _, e := fmt.Fprint(w, "event: heartbeat\ndata: {}\n\n"); e != nil {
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
