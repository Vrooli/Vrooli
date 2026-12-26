package codecs

import (
	"bytes"
	"encoding/json"
	"io"

	"agent-manager/internal/adapters/runner"
	"github.com/google/uuid"
)

// A restarted tail can receive text and step_finish in separate drains.
// Restore only an adjacent complete text record, with the same occurrence
// ID already published by Consume. The normal finish handler still requires
// a successful stop and matching provider message and session IDs.
func (p *opencodeTranscriptParser) RestoreTranscriptCursor(runID uuid.UUID, source string, file io.ReaderAt, cursor int64, next string) error {
	var finish OpenCodeStreamEvent
	if json.Unmarshal([]byte(next), &finish) != nil || finish.Type != "step_finish" || finish.Part == nil || finish.Part.Reason != "stop" {
		return nil
	}
	// Allow a 64 KiB structured answer even when fully JSON-escaped.
	const maxRecord = 512 << 10
	start := max(int64(0), cursor-maxRecord)
	buf := make([]byte, cursor-start)
	if _, err := file.ReadAt(buf, start); err != nil {
		return err
	}
	if len(buf) == 0 || buf[len(buf)-1] != '\n' {
		return nil
	}
	i := bytes.LastIndexByte(buf[:len(buf)-1], '\n') + 1
	if i == 0 && start != 0 {
		return nil
	}
	record := buf[i:]
	var ev OpenCodeStreamEvent
	if json.Unmarshal(record, &ev) != nil || ev.Type != "text" || ev.Part == nil || ev.Part.Text == "" {
		return nil
	}
	msg := newOpenCodeMessageEvent(runID, ev, "assistant", runner.StripANSI(ev.Part.Text), false)
	msg.ID = runner.TranscriptEventID(runID, source, start+int64(i), 0, string(record))
	p.state.lastText = msg
	return nil
}
