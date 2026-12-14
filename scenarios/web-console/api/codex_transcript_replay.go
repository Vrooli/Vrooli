package main

import (
	"bytes"
	"io"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/vrooli/cli-core/agenttranscript"
	"web-console/internal/tailer"
)

// Some Codex releases emit an event_msg immediately followed by the same
// message as a response_item. Only that ordered pair shares one delivery.
// Repeating the same response_item or event_msg is a distinct message.
type codexLineDecoder struct {
	source         codexTranscriptSource
	previous       *tailer.Event
	checkpointFile io.ReaderAt
}

func (s codexTranscriptSource) NewLineDecoder(path string, file io.ReaderAt, offset int64) tailer.PositionedLineSource {
	d := &codexLineDecoder{source: s}
	if offset > 1 {
		d.checkpointFile = file
	}
	return d
}

// The writer may have stopped between the two records. Look back only if
// the first new record could be a mirror. Idle readers do no extra I/O.
func (d *codexLineDecoder) beforeCheckpoint(path string, file io.ReaderAt, offset int64) *tailer.Event {
	size := min(offset-1, int64(256*1024))
	buf := make([]byte, size)
	start := offset - 1 - size
	if _, err := file.ReadAt(buf, start); err != nil {
		return nil
	}
	index := bytes.LastIndexByte(buf, '\n')
	if index < 0 && start != 0 {
		return nil
	}
	prior := codexLineDecoder{source: d.source}
	_, _ = prior.DecodeLineAt(path, buf[index+1:], start+int64(index+1))
	return prior.previous
}

func (d *codexLineDecoder) DecodeLineAt(path string, line []byte, offset int64) ([]tailer.Event, error) {
	row := agenttranscript.ParseCodexRecord(line)
	events := d.source.messageEvents(path, row.Messages)
	previous, file := d.previous, d.checkpointFile
	d.previous, d.checkpointFile = nil, nil
	if len(events) == 0 {
		return nil, nil
	}
	if len(events) == 1 {
		current := &events[0]
		switch row.Envelope {
		case "event_msg":
			switch row.PayloadType {
			case "user_message", "agent_message", "assistant_message":
				d.previous = current
			}
		case "response_item":
			if row.PayloadType == "message" && file != nil {
				previous = d.beforeCheckpoint(path, file, offset)
			}
			if row.PayloadType == "message" && previous != nil && previous.Role == current.Role && previous.Source == current.Source && previous.Text == current.Text {
				return nil, nil
			}
		}
	}
	// A file locator is sufficient for replay. Leave TurnID unset because a
	// byte position can never authorize a managed Codex fork or rewind.
	id := row.ItemID
	key := "id:" + id
	if id == "" {
		key = "offset:" + strconv.FormatInt(offset, 10)
	}
	rollout := strings.TrimSuffix(filepath.Base(path), ".jsonl")
	for i := range events {
		events[i].Record = &tailer.RecordIdentity{SessionID: rollout, MessageID: key + ":block:" + strconv.Itoa(i)}
	}
	return events, nil
}
