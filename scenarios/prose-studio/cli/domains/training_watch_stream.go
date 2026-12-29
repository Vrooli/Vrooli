package domains

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
	"time"
)

type watchEvent struct {
	Type            string         `json:"type"`
	JobID           string         `json:"job_id"`
	At              string         `json:"at"`
	State           string         `json:"state"`
	EventIndex      int            `json:"event_index"`
	ProgressIndex   int            `json:"progress_index"`
	Phase           string         `json:"phase,omitempty"`
	Step            int            `json:"step,omitempty"`
	Total           int            `json:"total,omitempty"`
	Loss            *float64       `json:"loss,omitempty"`
	Checkpoint      string         `json:"checkpoint,omitempty"`
	LastHeartbeat   string         `json:"last_heartbeat,omitempty"`
	ElapsedSeconds  int64          `json:"elapsed_seconds,omitempty"`
	EstimateSeconds int64          `json:"estimate_seconds,omitempty"`
	Job             *watchJob      `json:"job,omitempty"`
	Progress        *watchProgress `json:"progress,omitempty"`
}

type watchJob struct {
	Attempt int `json:"attempt"`
}

type watchProgress struct {
	Kind    string `json:"kind"`
	Percent int    `json:"percent"`
	StepID  string `json:"step_id"`
}

type watchDisconnected struct {
	Type    string `json:"type"`
	JobID   string `json:"job_id"`
	Message string `json:"message"`
}

type watchSink struct {
	id           string
	out          io.Writer
	cursor       string
	events       int
	progress     int
	buffer       string
	terminal     string
	reportedLost bool
	lines        int
	last         atomic.Int64
}

func newWatchSink(id string, out io.Writer, cursor string) (*watchSink, error) {
	events, progress, ok := parseWatchCursor(cursor)
	if !ok {
		return nil, errors.New("invalid watch cursor")
	}
	s := &watchSink{id: id, out: out, cursor: cursor, events: events, progress: progress}
	s.last.Store(time.Now().UnixNano())
	return s, nil
}

func (s *watchSink) Write(chunk []byte) (int, error) {
	s.last.Store(time.Now().UnixNano())
	s.buffer += string(chunk)
	for {
		block, ok := nextSSEBlock(&s.buffer)
		if !ok {
			return len(chunk), nil
		}
		if err := s.dispatch(block); err != nil {
			return len(chunk), err
		}
	}
}

func nextSSEBlock(buffer *string) (string, bool) {
	value := *buffer
	lf := strings.Index(value, "\n\n")
	crlf := strings.Index(value, "\r\n\r\n")
	if lf < 0 && crlf < 0 {
		return "", false
	}
	index, width := lf, 2
	if lf < 0 || (crlf >= 0 && crlf < lf) {
		index, width = crlf, 4
	}
	*buffer = value[index+width:]
	return strings.ReplaceAll(value[:index], "\r\n", "\n"), true
}

func (s *watchSink) dispatch(block string) error {
	name, id, data := parseSSEBlock(block)
	if handled, err := s.dispatchControl(name); handled {
		return err
	}
	if (name != "" && name != "message") || data == "" {
		return nil
	}
	var event watchEvent
	if json.Unmarshal([]byte(data), &event) != nil {
		return errors.New("invalid stream event")
	}
	return s.emitEvent(&event, id)
}

func (s *watchSink) dispatchControl(name string) (bool, error) {
	switch name {
	case "heartbeat":
		return true, nil
	case "disconnected":
		s.noticeLost()
		return true, nil
	case "resnapshot":
		s.cursor = "0.0"
		return true, errWatchResnapshot
	default:
		return false, nil
	}
}

func (s *watchSink) emitEvent(event *watchEvent, id string) error {
	if event.JobID != s.id {
		return errors.New("unexpected stream job")
	}
	if event.Type == "heartbeat" {
		return nil
	}
	keep, err := s.advance(event, id)
	if err != nil || !keep {
		return err
	}
	if err := json.NewEncoder(s.out).Encode(*event); err != nil {
		return err
	}
	s.lines++
	if jobFailedState(event.State) || isJobSuccess(event.State) {
		s.terminal = event.State
		return errWatchTerminal
	}
	return nil
}

func parseSSEBlock(block string) (string, string, string) {
	name, id := "message", ""
	var data []string
	for _, line := range strings.Split(block, "\n") {
		if line == "" || strings.HasPrefix(line, ":") {
			continue
		}
		field, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			name = value
		case "id":
			id = value
		case "data":
			data = append(data, value)
		}
	}
	return name, id, strings.Join(data, "\n")
}

func (s *watchSink) advance(event *watchEvent, id string) (bool, error) {
	switch event.Type {
	case "snapshot":
		if events, progress, ok := parseWatchCursor(id); ok && id != "" {
			s.events, s.progress, s.cursor = events, progress, id
		}
		return true, nil
	case "event":
		if event.EventIndex < s.events {
			return false, nil
		}
		if event.EventIndex > s.events {
			s.cursor = "0.0"
			return false, errWatchResnapshot
		}
		s.events++
		s.cursor = fmt.Sprintf("%d.%d", s.events, s.progress)
		return true, nil
	case "progress":
		if event.ProgressIndex < s.progress {
			return false, nil
		}
		if event.ProgressIndex > s.progress {
			s.cursor = "0.0"
			return false, errWatchResnapshot
		}
		s.progress++
		s.cursor = fmt.Sprintf("%d.%d", s.events, s.progress)
		return true, nil
	default:
		return false, nil
	}
}

func isJobSuccess(state string) bool {
	switch state {
	case "qualified", "exported", "evaluated":
		return true
	default:
		return false
	}
}

func (s *watchSink) noticeLost() {
	if s.reportedLost {
		return
	}
	s.reportedLost = true
	_ = json.NewEncoder(s.out).Encode(watchDisconnected{Type: "disconnected", JobID: s.id, Message: "Live stream disconnected. Checking the job directly."})
}
