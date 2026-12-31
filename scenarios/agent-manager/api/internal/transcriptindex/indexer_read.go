package transcriptindex

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/domain"

	"github.com/google/uuid"
	"github.com/vrooli/cli-core/agenttranscript"
)

// This file owns bounded transcript reads and their staged event commits.

func retryCommit(ctx context.Context, commit func() error) error {
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		if err = commit(); err == nil {
			return nil
		}
		if !TransientStoreFailure(err.Error()) {
			return err
		}
		delay := time.Duration(attempt+1) * 250 * time.Millisecond
		select {
		case <-ctx.Done():
			return err
		case <-time.After(delay):
		}
	}
	return err
}

type readResult struct {
	cursor         int64
	documentHash   string
	usage          []UsageRow
	turns          int64
	events         int
	sessionID      string
	label          string
	started, ended time.Time
}

// read parses [start, end) of a file. Only complete lines are consumed, so a
// line still being written is read on the next tick.
func (ix *Indexer) read(ctx context.Context, row *FileRow, runID uuid.UUID, state *tailState, start, end int64, recall, keepUsage bool) (readResult, error) {
	return ix.readSource(ctx, row, runID, state, start, end, recall, keepUsage, ix.host, nil)
}

func readTranscriptDocument(ctx context.Context, row *FileRow, runID uuid.UUID, parser runner.TranscriptDocumentParser, recall, keepUsage bool, host Host, snapshot io.Reader) (readResult, error) {
	result := readResult{}
	var source io.ReadCloser
	if snapshot == nil {
		if row.RootKind == RootCursor {
			data, err := ReadCursorSnapshot(ctx, row.Path, row.SessionID)
			if err != nil {
				return result, err
			}
			snapshot = strings.NewReader(string(data))
		} else {
			opened, err := OpenTranscript(row.Path)
			if err != nil {
				return result, err
			}
			source = opened
			snapshot = opened
		}
	}
	data, err := io.ReadAll(io.LimitReader(snapshot, maxTranscriptDocumentBytes+1))
	if source != nil {
		if closeErr := source.Close(); err == nil {
			err = closeErr
		}
	}
	if err != nil {
		return result, err
	}
	if len(data) > maxTranscriptDocumentBytes {
		return result, fmt.Errorf("transcript document exceeds %d-byte import limit", maxTranscriptDocumentBytes)
	}
	parsed := parser.ParseTranscriptDocument(runID, data)
	if parsed.Err != nil {
		return result, parsed.Err
	}
	result.cursor = int64(len(data))
	result.documentHash = agenttranscript.SHA256Bytes(data)
	result.sessionID = parsed.SessionID
	result.label = strings.TrimSpace(parsed.Label)
	sink := &recordSink{ctx: ctx, host: host, runID: row.RunID, recall: recall, discard: row.Owner == OwnerRun}
	for ordinal, event := range parsed.Events {
		if event == nil {
			continue
		}
		at := event.Timestamp
		if at.IsZero() {
			at = parsed.Timestamp
		}
		if !at.IsZero() {
			if result.started.IsZero() || at.Before(result.started) {
				result.started = at
			}
			if at.After(result.ended) {
				result.ended = at
			}
		}
		if usage, ok := event.Data.(*domain.UsageEventData); ok && usage.PayloadKind != domain.PayloadKindCharge && keepUsage {
			result.usage = append(result.usage, UsageRow{FileKey: row.Key, LineOffset: int64(ordinal), RunID: row.RunID, ObservedAt: at, Usage: *usage, Facts: TurnFacts{}})
		}
		if err := sink.Emit(event); err != nil {
			return result, err
		}
	}
	if err := sink.flush(); err != nil {
		return result, err
	}
	result.events = sink.recorded
	return result, nil
}

func (ix *Indexer) readSource(ctx context.Context, row *FileRow, runID uuid.UUID, state *tailState, start, end int64, recall, keepUsage bool, host Host, snapshot io.Reader) (readResult, error) {
	if parser, ok := state.parser.(runner.TranscriptDocumentParser); ok {
		return readTranscriptDocument(ctx, row, runID, parser, recall, keepUsage, host, snapshot)
	}
	result := readResult{cursor: start}
	if snapshot == nil && Sealed(row.Path) {
		// A compressed transcript is read through its decoded bytes.
		decoded, err := OpenTranscriptAt(row.Path, start)
		if err != nil {
			return result, err
		}
		defer decoded.Close()
		snapshot = decoded
	}
	sink := &recordSink{ctx: ctx, host: host, runID: row.RunID, recall: recall, discard: row.Owner == OwnerRun}
	lineOffset := start
	parse := func(id uuid.UUID, line string) runner.TranscriptParseResult {
		offset := lineOffset
		lineOffset += int64(len(line))
		parsed := state.parser.ParseTranscriptLine(id, line)
		state.facts.observeLine(line)
		state.facts.observeEvents(parsed.Events)
		if parsed.ProviderTurnStarted {
			result.turns++
		}
		ordinal := 0
		for _, event := range parsed.Events {
			if event == nil {
				continue
			}
			at := event.Timestamp
			if at.IsZero() {
				at = parsed.Timestamp
			}
			if !at.IsZero() {
				if result.started.IsZero() || at.Before(result.started) {
					result.started = at
				}
				if at.After(result.ended) {
					result.ended = at
				}
			}
			usage, ok := event.Data.(*domain.UsageEventData)
			if !ok || usage.PayloadKind == domain.PayloadKindCharge {
				continue
			}
			if usage.StreamedMS > 0 && time.UnixMilli(usage.StreamedMS).After(result.ended) {
				result.ended = time.UnixMilli(usage.StreamedMS).UTC()
			}
			if keepUsage {
				result.usage = append(result.usage, UsageRow{FileKey: row.Key, LineOffset: offset, Ordinal: ordinal, RunID: row.RunID, ObservedAt: at, Usage: *usage, Facts: state.facts.take()})
			}
			ordinal++
		}
		return parsed
	}
	cursor, _, err := runner.Consume(ctx, runner.ConsumeArgs{
		RunID: runID, Transcript: row.Path, Snapshot: snapshot, StartAt: start, EndAt: end, ParseFn: parse, EventSink: sink,
		OnAdvance:   func(cursor, _ int64) error { result.cursor = cursor; return nil },
		OnSessionID: func(id string) error { result.sessionID = id; return nil },
		OnLabel: func(label string, source domain.RunLabelSource) error {
			if source == domain.RunLabelSourceHarness {
				result.label = strings.TrimSpace(label)
			}
			return nil
		},
	})
	if cursor > result.cursor {
		result.cursor = cursor
	}
	if flushErr := sink.flush(); flushErr != nil {
		err = errors.Join(err, flushErr)
	}
	result.events = sink.recorded
	return result, err
}

// recordSink batches parsed events to the host.
type recordSink struct {
	ctx      context.Context
	host     Host
	runID    string
	recall   bool
	discard  bool // the file's run records its own events
	batch    []*domain.RunEvent
	recorded int
}

func (s *recordSink) Emit(event *domain.RunEvent) error {
	if event == nil {
		return nil
	}
	s.batch = append(s.batch, event)
	if len(s.batch) >= recordBatch {
		return s.flush()
	}
	return nil
}

func (s *recordSink) Close() error { return nil }

func (s *recordSink) flush() error {
	if len(s.batch) == 0 {
		return nil
	}
	batch := s.batch
	s.batch = nil
	if s.discard {
		return nil
	}
	if s.recall {
		s.recorded += len(batch)
	}
	err := s.host.Record(s.ctx, s.runID, batch, s.recall)
	return err
}

// completeIdle moves runs whose files stopped growing to complete.
func (ix *Indexer) completeIdle(ctx context.Context, t *tick) {
	for _, row := range t.byKey {
		if !row.Active || row.Owner != OwnerIndexer || row.RunID == "" || t.now.Sub(row.activityTime()) < ix.cfg.ActiveWindow {
			continue
		}
		// An old checkpoint does not establish that a missing, changed, or
		// incompletely captured source is idle. In particular, uncertain event
		// writes and deferred reads must not become an imported completion.
		candidate, observed := t.candidates[row.Key]
		if !observed {
			ix.settleVanished(ctx, t, row)
			continue
		}
		mtimeChanged := row.MtimeUnixNano != candidate.MtimeUnixNano
		if row.RootKind == RootCursor {
			mtimeChanged = false // one workspace DB timestamp covers unrelated composers
		}
		if row.Status != StatusIndexed || row.Error != "" || row.Offset < candidate.Size ||
			row.Path != candidate.Path || row.Size != candidate.Size || mtimeChanged || ix.stale(row, t) {
			continue
		}
		if t.runActiveElsewhere(row) {
			// Another file of the run still carries it: this file goes idle,
			// the run does not.
			ix.deactivate(ctx, t, row, "complete idle run")
			continue
		}
		update := RunUpdate{Active: false, EndedAt: t.runLastObserved(row)}
		if owner, ok := ix.host.(interface {
			CommitTranscript(context.Context, Store, FileRow, []UsageRow, *FileRow, string, RunUpdate) error
		}); ok {
			checkpoint := *row
			checkpoint.Active = false
			if err := owner.CommitTranscript(ctx, ix.store, checkpoint, nil, row, "", update); err != nil {
				t.summary.Failures = append(t.summary.Failures, row.Path+": complete idle run: "+err.Error())
				continue
			}
			row.Active = false
			t.summary.Completed++
			continue
		}
		t.summary.Failures = append(t.summary.Failures, row.Path+": complete idle run: atomic transcript/run update unavailable")
	}
}

// transcriptCommitter commits a checkpoint and its run update atomically.
