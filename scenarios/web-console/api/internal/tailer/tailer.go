// Package tailer contains the shared lifecycle and cursor machinery for
// append-only agent transcript adapters. Source implementations own native
// discovery, record/document decoding, and agent metadata extraction.
package tailer

import (
	"bufio"
	"context"
	"errors"
	"github.com/vrooli/cli-core/agenttranscript"
	"io"
	"log"
	"os"
	"strconv"
	"sync"
	"time"
)

// FileRef identifies one append-only transcript and its owning web-console
// session. SourceKey is intentionally the path by default, but sources may
// use a stable logical key when a file can move.
type FileRef struct {
	Path      string
	SessionID string
	SourceKey string
}

// RecordIdentity identifies a row within an append-only provider transcript.
// It survives a move to another pane without depending on a local file path.
type RecordIdentity struct {
	SessionID string
	TurnID    string
	MessageID string
}

// Event is the normalized output of a source decoder. Commit controls the
// durable cursor: a source can consume a complete line while holding the
// checkpoint at the last complete turn boundary.
type Event struct {
	// Source optionally refines the capture classification; checkpoints remain
	// owned by the engine's configured source. Dispatch validates refinements.
	Source     string
	Role       string
	Text       string
	OccurredAt time.Time
	// Class is what the decoder knows natively about the row (kind, author,
	// agent thread). Nil lets the store classify the row from its text.
	Class   *agenttranscript.Classification
	Record  *RecordIdentity
	Commit  bool
	Ignored bool
}

// Checkpoint is an opaque source cursor. Append-only JSONL sources normally
// store a decimal byte offset; reconciliation sources may store another
// source-defined representation.
type Checkpoint struct {
	Source    string
	SourceKey string
	SessionID string
	Cursor    string
	UpdatedAt time.Time
}

// CheckpointStore is implemented by the web-console durable transcript
// cursor store and by small in-memory stores in adapter tests.
type CheckpointStore interface {
	Get(context.Context, string, string) (Checkpoint, bool, error)
	Save(context.Context, Checkpoint) error
}

// Source supplies the source-specific part of a transcript adapter.
type Source interface {
	DiscoverFiles(context.Context) ([]FileRef, error)
	DecodeLine(path string, line []byte) ([]Event, error)
	CaptureAgentInfo(path, sessionID string)
}

// PositionedLineSource receives the byte offset of a complete record in its
// source file. Adapters use it when identical native records at different
// positions must retain distinct stable identities.
type PositionedLineSource interface {
	DecodeLineAt(path string, line []byte, byteOffset int64) ([]Event, error)
}

// ReaderDecoderSource scopes state to a single watcher. The decoder may
// inspect records before the durable cursor without moving the file offset.
type ReaderDecoderSource interface {
	NewLineDecoder(path string, file io.ReaderAt, offset int64) PositionedLineSource
}

// EOFRecordSource marks formats whose files contain one complete record with
// no trailing newline. Sources must return false for an incomplete partial
// write so the tailer rewinds and retries from the record boundary.
type EOFRecordSource interface {
	CompleteEOFLine(path string, line []byte) bool
}

// DocumentSource handles native archives stored as one complete structured
// document rather than JSONL records. A false complete result leaves the
// cursor unchanged so a writer's partial document can be retried.
type DocumentSource interface {
	HandlesDocument(path string) bool
	DecodeDocument(path string, document []byte) (events []Event, complete bool, err error)
}

// SnapshotDocumentSource adapts a mutable, non-file transcript store such as
// a SQLite database. Version must change when the logical snapshot changes;
// ReadSnapshot returns one consistent serialized view. The ordinary source
// path remains unchanged for immutable native document files.
type SnapshotDocumentSource interface {
	UsesSnapshot(path string) bool
	SnapshotVersion(path string) (string, error)
	ReadSnapshot(path string) ([]byte, string, error)
}

// Config controls one engine. Zero intervals use safe defaults.
type Config struct {
	Name         string
	Source       Source
	Checkpoints  CheckpointStore
	PollInterval time.Duration
	TailInterval time.Duration
	StaleTimeout time.Duration
	// OneShotPerFile scans a file from its durable checkpoint and releases its
	// reader when that pass reaches the current end. The source poller will pick
	// up later appends on a future scan without retaining one goroutine per file.
	OneShotPerFile bool
	// CheckpointBatchSize coalesces completed JSONL boundaries for one-shot
	// sources with idempotent dispatch. A crash can replay up to one batch.
	// Live readers and document sources always use their normal checkpoints.
	CheckpointBatchSize int
	// DispatchBatch accepts an entire one-shot JSONL batch before the cursor
	// advances. A rejected batch is retried from the previous durable offset.
	DispatchBatch func([]Event, string) bool
	// StopUndiscovered makes each successful discovery result authoritative
	// for reader lifetime. Use only for sources that return a complete snapshot.
	// Discovery errors retain existing readers; checkpoints are never removed.
	StopUndiscovered bool
	// Dispatch returns whether a durable projection accepted the event. A
	// rejected event keeps the source cursor behind so a later scan can retry it.
	Dispatch func(Event, string) bool
	Logger   *log.Logger
}

// Engine owns discovery, watcher lifecycle, byte-offset reads, and durable
// cursor updates for one transcript source.
type Engine struct {
	name                string
	source              Source
	checkpoints         CheckpointStore
	pollInterval        time.Duration
	tailInterval        time.Duration
	staleTimeout        time.Duration
	oneShotPerFile      bool
	checkpointBatchSize int
	dispatchBatch       func([]Event, string) bool
	stopUndiscovered    bool
	dispatch            func(Event, string) bool
	logger              *log.Logger

	stopOnce  sync.Once
	stopCh    chan struct{}
	pollWG    sync.WaitGroup
	tailWG    sync.WaitGroup
	captureWG sync.WaitGroup
	mu        sync.Mutex
	scanMu    sync.Mutex
	watchers  map[string]*watcher
	released  map[string]bool // guarded by mu, scoped to the current scan
	decodeMu  sync.Mutex
}

type watcher struct {
	ref     FileRef
	refresh chan chan struct{}
	done    chan struct{}
	stopCh  chan struct{}
}

// New constructs a shared transcript engine.
func New(cfg Config) *Engine {
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = time.Second
	}
	if cfg.TailInterval <= 0 {
		cfg.TailInterval = 500 * time.Millisecond
	}
	if cfg.StaleTimeout <= 0 {
		cfg.StaleTimeout = time.Hour
	}
	if cfg.Name == "" {
		cfg.Name = "transcript"
	}
	if cfg.Logger == nil {
		cfg.Logger = log.Default()
	}
	return &Engine{
		name:                cfg.Name,
		source:              cfg.Source,
		checkpoints:         cfg.Checkpoints,
		pollInterval:        cfg.PollInterval,
		tailInterval:        cfg.TailInterval,
		staleTimeout:        cfg.StaleTimeout,
		oneShotPerFile:      cfg.OneShotPerFile,
		checkpointBatchSize: cfg.CheckpointBatchSize,
		dispatchBatch:       cfg.DispatchBatch,
		stopUndiscovered:    cfg.StopUndiscovered,
		dispatch:            cfg.Dispatch,
		logger:              cfg.Logger,
		stopCh:              make(chan struct{}),
		watchers:            make(map[string]*watcher),
	}
}

// Start starts the source poller. A nil source is a no-op that still has
// well-defined shutdown semantics, which is useful for platform stubs.
func (e *Engine) Start() {
	if e == nil || e.source == nil {
		return
	}
	e.pollWG.Add(1)
	go func() {
		defer e.pollWG.Done()
		// Start the initial backfill promptly; the interval throttles recurring
		// discovery, not startup visibility of already-present history.
		e.Scan(context.Background())
		ticker := time.NewTicker(e.pollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-e.stopCh:
				return
			case <-ticker.C:
				e.Scan(context.Background())
			}
		}
	}()
}

// Stop prevents new watchers and waits for all active file readers.
func (e *Engine) Stop() {
	if e == nil {
		return
	}
	e.stopOnce.Do(func() { close(e.stopCh) })
	e.pollWG.Wait()
	e.scanMu.Lock()
	defer e.scanMu.Unlock()
	e.tailWG.Wait()
	e.captureWG.Wait()
}

// ReleaseSession drains an archived or orphaned pane before its events
// are copied. The source inventory must already exclude this owner.
func (e *Engine) ReleaseSession(id string) {
	if e == nil || id == "" {
		return
	}
	// One-shot scans can hold pending dispatch batches outside the reader.
	// Live readers commit independently. Don't wait for unrelated transcripts
	// to finish replaying before allowing this session to recover.
	if e.oneShotPerFile {
		e.scanMu.Lock()
		defer e.scanMu.Unlock()
	}
	e.mu.Lock()
	if e.released != nil {
		e.released[id] = true
	}
	e.mu.Unlock()
	e.stopReaders(func(_ string, ref FileRef) bool { return ref.SessionID == id })
}

// Keep draining readers visible until they unregister. Concurrent releases
// and scans must wait for the same reader before reusing its checkpoint.
func (e *Engine) stopReaders(shouldStop func(string, FileRef) bool) {
	var stopped []*watcher
	e.mu.Lock()
	for key, current := range e.watchers {
		if shouldStop(key, current.ref) {
			select {
			case <-current.stopCh:
			default:
				close(current.stopCh)
			}
			stopped = append(stopped, current)
		}
	}
	e.mu.Unlock()
	for _, current := range stopped {
		<-current.done
	}
}

// Scan runs one discovery pass immediately. It is safe to use in tests and
// in hosts that trigger discovery from an external scheduler.
func (e *Engine) Scan(ctx context.Context) {
	if e == nil || e.source == nil {
		return
	}
	e.scanMu.Lock()
	defer e.scanMu.Unlock()
	select {
	case <-e.stopCh:
		return
	default:
	}
	// Release can race discovery or a slow first read. Fence stale entries
	// from this snapshot only. A later scan can discover a new owner.
	e.mu.Lock()
	e.released = make(map[string]bool)
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		e.released = nil
		e.mu.Unlock()
	}()
	files, err := e.source.DiscoverFiles(ctx)
	if err != nil {
		e.printf("discover files: %v", err)
		return
	}
	// A path can survive a pane replacement. Retire its old reader before
	// loading the checkpoint for the new owner, even when discovery never
	// observed a gap. Conflicting claims must not route messages by list order.
	targets := make(map[string]FileRef, len(files))
	keys := make([]string, 0, len(files))
	for _, ref := range files {
		if ref.Path == "" || ref.SessionID == "" {
			continue
		}
		key := ref.SourceKey
		if key == "" {
			key = ref.Path
		}
		ref.SourceKey = key
		if previous, exists := targets[key]; exists {
			if previous != ref {
				targets[key] = FileRef{}
			}
			continue
		}
		keys = append(keys, key)
		targets[key] = ref
	}
	e.stopReaders(func(key string, ref FileRef) bool {
		target, present := targets[key]
		return (present && ref != target) || (!present && e.stopUndiscovered)
	})
	// One-shot readers finish before the next starts. Share a bounded batch
	// across adjacent single-record files, never across scans or sessions.
	var filesBatch *fileBatch
	if e.oneShotPerFile && e.checkpointBatchSize > 1 && e.dispatchBatch != nil {
		filesBatch = &fileBatch{engine: e, rejected: make(map[string]bool)}
		defer filesBatch.flush()
	}
	for _, key := range keys {
		select {
		case <-e.stopCh:
			return
		case <-ctx.Done():
			return
		default:
		}
		ref := targets[key]
		if ref.Path == "" {
			continue
		}
		if filesBatch != nil {
			if filesBatch.session != ref.SessionID {
				filesBatch.flush()
			}
			// Keep subsequent files behind a read or projection gap. Unrelated
			// sessions can still make progress during this scan.
			if filesBatch.rejected[ref.SessionID] {
				continue
			}
		}
		e.mu.Lock()
		if e.released[ref.SessionID] {
			e.mu.Unlock()
			continue
		}
		current, known := e.watchers[key]
		if !known {
			current = &watcher{ref: ref, refresh: make(chan chan struct{}), done: make(chan struct{}), stopCh: make(chan struct{})}
			e.watchers[key] = current
			e.tailWG.Add(1)
		}
		e.mu.Unlock()
		if known {
			ack := make(chan struct{})
			select {
			case current.refresh <- ack:
			case <-current.done:
			case <-e.stopCh:
			}
			select {
			case <-ack:
			case <-current.done:
			case <-e.stopCh:
			}
			continue
		}
		ready := make(chan struct{})
		e.captureWG.Add(1)
		go func() {
			defer e.captureWG.Done()
			e.capture(ref)
		}()
		go e.tail(ref, key, current, ready, filesBatch)
		// The first pass is bounded by one file open, seek, and currently
		// available append-only content. Waiting here makes an explicit Scan
		// deterministic for callers that use it as a one-shot reconciliation;
		// the normal poller still returns immediately after each file's initial
		// pass and never waits for future appends.
		<-ready
	}
}

func (e *Engine) capture(ref FileRef) {
	defer func() {
		if recovered := recover(); recovered != nil {
			e.printf("capture %s panicked: %v", ref.Path, recovered)
		}
	}()
	e.source.CaptureAgentInfo(ref.Path, ref.SessionID)
}

func (e *Engine) tail(ref FileRef, key string, current *watcher, ready chan struct{}, filesBatch *fileBatch) {
	if source, ok := e.source.(DocumentSource); ok && source.HandlesDocument(ref.Path) {
		e.tailDocument(ref, key, current, ready, source)
		return
	}
	defer e.tailWG.Done()
	readySignaled := false
	signalReady := func() {
		if ready != nil && !readySignaled {
			close(ready)
			readySignaled = true
		}
	}
	if ready != nil {
		defer signalReady()
	}
	defer close(current.done)
	defer func() {
		e.mu.Lock()
		if e.watchers[key] == current {
			delete(e.watchers, key)
		}
		e.mu.Unlock()
	}()

	// A later file cannot fill the sequence slot of an unread record.
	// Preserve the accepted prefix and retry this owner on the next scan.
	var reachedEOF bool
	if filesBatch != nil {
		defer func() {
			if !reachedEOF {
				filesBatch.rejected[ref.SessionID] = true
			}
		}()
	}

	if source, ok := e.source.(interface{ ReleaseLineState(string) }); ok {
		defer source.ReleaseLineState(ref.Path)
	}
	f, err := os.Open(ref.Path)
	if err != nil {
		e.printf("open %s: %v", ref.Path, err)
		return
	}
	defer f.Close()

	checkpoint, ok := e.load(key)
	if !ok {
		return
	}
	var offset int64
	if checkpoint != "" {
		offset, err = strconv.ParseInt(checkpoint, 10, 64)
		if err != nil || offset < 0 {
			e.printf("invalid byte checkpoint for %s", key)
			return
		}
	}
	if stat, statErr := f.Stat(); statErr == nil && offset > stat.Size() {
		offset = 0
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		e.printf("seek %s: %v", ref.Path, err)
		return
	}

	positioned, _ := e.source.(PositionedLineSource)
	if factory, ok := e.source.(ReaderDecoderSource); ok {
		positioned = factory.NewLineDecoder(ref.Path, f, offset)
	}
	reader := bufio.NewReader(f)
	currentOffset := offset
	// A turn boundary may produce multiple events and reset a stateful
	// decoder. Keep the undelivered suffix across polls. Re-decoding only the
	// boundary would lose the turn, and replaying successful writes duplicates it.
	var pending []Event
	var commit bool
	// Keep the accepted boundary separate from the read position. A failed
	// projection or a partial line must never be included in the final save.
	var acceptedOffset int64
	var acceptedCount, acceptedLen int
	var batch []Event
	var batchBytes int
	var savedPrefix bool
	saveBatch := func() bool {
		if acceptedCount == 0 {
			return true
		}
		if filesBatch != nil {
			// Only defer the complete first record. Longer streams keep
			// synchronous checkpoints and stop on rejected dispatch.
			if acceptedCount == 1 && offset == 0 && !savedPrefix && acceptedOffset == currentOffset && batchBytes < 1<<20 {
				filesBatch.add(batch[:acceptedLen], batchBytes, Checkpoint{Source: e.name, SourceKey: key, SessionID: ref.SessionID, Cursor: strconv.FormatInt(acceptedOffset, 10), UpdatedAt: time.Now().UTC()})
				return true
			}
			filesBatch.flush()
			if filesBatch.rejected[ref.SessionID] {
				return false
			}
		}
		savedPrefix = true
		acceptedCount = 0
		if acceptedLen > 0 && !e.dispatchBatch(batch[:acceptedLen], ref.SessionID) {
			if filesBatch != nil {
				filesBatch.rejected[ref.SessionID] = true
			}
			return false
		}
		batch = nil
		batchBytes = 0
		return e.save(key, ref.SessionID, acceptedOffset)
	}
	flush := func() bool {
		for len(pending) > 0 {
			event := pending[0]
			if !event.Ignored && event.Text != "" {
				if e.oneShotPerFile && e.checkpointBatchSize > 1 && e.dispatchBatch != nil {
					batch = append(batch, event)
					batchBytes += len(event.Text)
				} else if e.dispatch != nil && !e.dispatch(event, ref.SessionID) {
					return false
				}
			}
			pending = pending[1:]
		}
		pending = nil
		if commit {
			if e.oneShotPerFile && e.checkpointBatchSize > 1 {
				acceptedOffset = currentOffset
				acceptedLen = len(batch)
				acceptedCount++
				commit = false
				if acceptedCount >= e.checkpointBatchSize || batchBytes >= 1<<20 {
					return saveBatch()
				}
				return true
			}
			if !e.save(key, ref.SessionID, currentOffset) {
				return false
			}
		}
		commit = false
		return true
	}
	process := func() bool {
		if !flush() {
			return false
		}
		processed := false
		for {
			// A desktop shutdown must not wait for the entire historical
			// corpus. Finish the accepted prefix and resume at the next boot.
			if e.oneShotPerFile {
				select {
				case <-e.stopCh:
					return processed
				default:
				}
			}
			lineStart := currentOffset
			line, readErr := reader.ReadBytes('\n')
			completeEOFRecord := false
			if readErr != nil {
				if !errors.Is(readErr, io.EOF) {
					e.printf("read %s: %v", ref.Path, readErr)
					return processed
				}
				if len(line) == 0 {
					reachedEOF = true
					return processed
				}
				if source, ok := e.source.(EOFRecordSource); ok && source.CompleteEOFLine(ref.Path, line) {
					completeEOFRecord = true
				} else {
					// ReadBytes consumed the partial suffix from its buffer. Rewind
					// so a later append can complete and decode the same record.
					if _, seekErr := f.Seek(lineStart, io.SeekStart); seekErr != nil {
						e.printf("rewind %s after incomplete record: %v", ref.Path, seekErr)
						return processed
					}
					reader = bufio.NewReader(f)
					return processed
				}
			}
			processed = true
			currentOffset += int64(len(line))
			e.decodeMu.Lock()
			var events []Event
			var decodeErr error
			if positioned != nil {
				events, decodeErr = positioned.DecodeLineAt(ref.Path, line, lineStart)
			} else {
				events, decodeErr = e.source.DecodeLine(ref.Path, line)
			}
			e.decodeMu.Unlock()
			if decodeErr != nil {
				e.printf("decode %s: %v", ref.Path, decodeErr)
				// Do not let a later valid record move the durable cursor past
				// this undecodable record. Rewind and retry on the next poll so
				// transient source/catalog changes can recover without data loss.
				if _, seekErr := f.Seek(lineStart, io.SeekStart); seekErr != nil {
					e.printf("rewind %s after decode failure: %v", ref.Path, seekErr)
					return processed
				}
				reader = bufio.NewReader(f)
				currentOffset = lineStart
				return processed
			}
			pending = events
			commit = len(events) == 0
			for _, event := range events {
				commit = commit || event.Commit
			}
			if !flush() {
				return processed
			}
			if completeEOFRecord {
				reachedEOF = true
				return processed
			}
		}
	}
	process()
	if e.oneShotPerFile {
		saveBatch()
		// Deferred readiness runs after this reader has left the watcher map.
		return
	}
	signalReady()

	ticker := time.NewTicker(e.tailInterval)
	defer ticker.Stop()
	stale := time.NewTimer(e.staleTimeout)
	defer stale.Stop()
	for {
		select {
		case <-e.stopCh:
			return
		case <-current.stopCh:
			return
		case ack := <-current.refresh:
			process()
			close(ack)
		case <-ticker.C:
			if process() {
				if !stale.Stop() {
					select {
					case <-stale.C:
					default:
					}
				}
				stale.Reset(e.staleTimeout)
			}
		case <-stale.C:
			if _, statErr := os.Stat(ref.Path); statErr != nil {
				return
			}
			stale.Reset(e.staleTimeout)
		}
	}
}

func (e *Engine) tailDocument(ref FileRef, key string, current *watcher, ready chan struct{}, source DocumentSource) {
	defer e.tailWG.Done()
	readySignaled := false
	signalReady := func() {
		if ready != nil && !readySignaled {
			close(ready)
			readySignaled = true
		}
	}
	if ready != nil {
		defer signalReady()
	}
	defer close(current.done)
	defer func() {
		e.mu.Lock()
		if e.watchers[key] == current {
			delete(e.watchers, key)
		}
		e.mu.Unlock()
	}()
	checkpointVersion, ok := e.load(key)
	if !ok {
		return
	}
	cursor, _ := strconv.ParseInt(checkpointVersion, 10, 64)
	snapshotSource, supportsSnapshots := source.(SnapshotDocumentSource)
	snapshots := supportsSnapshots && snapshotSource.UsesSnapshot(ref.Path)
	process := func() bool {
		var document []byte
		version := ""
		if snapshots {
			before, err := snapshotSource.SnapshotVersion(ref.Path)
			if err != nil || before == "" || before == checkpointVersion {
				return false
			}
			document, version, err = snapshotSource.ReadSnapshot(ref.Path)
			if err != nil || version == "" || version != before {
				return false
			}
		} else {
			before, err := os.Stat(ref.Path)
			if err != nil || !before.Mode().IsRegular() || before.Size() <= cursor {
				return false
			}
			document, err = os.ReadFile(ref.Path)
			if err != nil {
				e.printf("read document %s: %v", ref.Path, err)
				return false
			}
			after, err := os.Stat(ref.Path)
			if err != nil || before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) || int64(len(document)) != after.Size() {
				return false
			}
			version = strconv.FormatInt(int64(len(document)), 10)
		}
		e.decodeMu.Lock()
		events, complete, decodeErr := source.DecodeDocument(ref.Path, document)
		e.decodeMu.Unlock()
		if decodeErr != nil {
			e.printf("decode document %s: %v", ref.Path, decodeErr)
			return false
		}
		if !complete {
			return false
		}
		for _, event := range events {
			if event.Ignored || event.Text == "" || e.dispatch == nil {
				continue
			}
			if !e.dispatch(event, ref.SessionID) {
				return false
			}
		}
		if e.checkpoints != nil {
			if err := e.checkpoints.Save(context.Background(), Checkpoint{Source: e.name, SourceKey: key, SessionID: ref.SessionID, Cursor: version, UpdatedAt: time.Now().UTC()}); err != nil {
				e.printf("save document checkpoint %s: %v", ref.Path, err)
				return false
			}
		}
		checkpointVersion = version
		if !snapshots {
			cursor = int64(len(document))
		}
		return true
	}
	process()
	signalReady()
	if e.oneShotPerFile {
		return
	}
	ticker := time.NewTicker(e.tailInterval)
	defer ticker.Stop()
	stale := time.NewTimer(e.staleTimeout)
	defer stale.Stop()
	for {
		select {
		case <-e.stopCh:
			return
		case <-current.stopCh:
			return
		case ack := <-current.refresh:
			process()
			close(ack)
		case <-ticker.C:
			if process() {
				if !stale.Stop() {
					select {
					case <-stale.C:
					default:
					}
				}
				stale.Reset(e.staleTimeout)
			}
		case <-stale.C:
			if _, statErr := os.Stat(ref.Path); statErr != nil {
				return
			}
			stale.Reset(e.staleTimeout)
		}
	}
}

// Only a confirmed missing checkpoint permits backfill from the beginning.
// On read failure the watcher exits so the next discovery pass can retry
// without replaying saved messages or overwriting a newer durable cursor.
func (e *Engine) load(key string) (string, bool) {
	if e.checkpoints == nil {
		return "", true
	}
	cp, found, err := e.checkpoints.Get(context.Background(), e.name, key)
	if err != nil {
		e.printf("load checkpoint %s: %v", key, err)
		return "", false
	}
	if !found {
		return "", true
	}
	return cp.Cursor, true
}

func (e *Engine) save(key, sessionID string, offset int64) bool {
	if e.checkpoints == nil {
		return true
	}
	if err := e.checkpoints.Save(context.Background(), Checkpoint{
		Source: e.name, SourceKey: key, SessionID: sessionID,
		Cursor: strconv.FormatInt(offset, 10), UpdatedAt: time.Now().UTC(),
	}); err != nil {
		e.printf("save checkpoint %s: %v", key, err)
		return false
	}
	return true
}

func (e *Engine) printf(format string, args ...any) {
	if e.logger != nil {
		e.logger.Printf(e.name+": "+format, args...)
	}
}

// A file batch is owned by Scan. Only committed projections may advance
// cursors. A rejected group is rediscovered at its old offsets next scan.
type fileBatch struct {
	rejected map[string]bool
	engine   *Engine
	session  string
	events   []Event
	cursors  []Checkpoint
	bytes    int
}

func (b *fileBatch) add(events []Event, size int, cp Checkpoint) {
	if b.bytes+size > 1<<20 {
		b.flush()
	}
	if b.rejected[cp.SessionID] {
		return
	}
	b.session = cp.SessionID
	b.events = append(b.events, events...)
	b.cursors = append(b.cursors, cp)
	b.bytes += size
	if len(b.cursors) >= b.engine.checkpointBatchSize {
		b.flush()
	}
}

func (b *fileBatch) flush() {
	if len(b.cursors) == 0 {
		return
	}
	e := b.engine
	defer func() { *b = fileBatch{engine: e, rejected: b.rejected} }()
	if len(b.events) > 0 && !e.dispatchBatch(b.events, b.session) {
		b.rejected[b.session] = true
		return
	}
	if e.checkpoints == nil {
		return
	}
	ctx := context.Background()
	if store, ok := e.checkpoints.(interface {
		SaveBatch(context.Context, []Checkpoint) error
	}); ok {
		if err := store.SaveBatch(ctx, b.cursors); err != nil {
			e.printf("save file checkpoints: %v", err)
		}
		return
	}
	for _, cp := range b.cursors {
		if err := e.checkpoints.Save(ctx, cp); err != nil {
			e.printf("save checkpoint %s: %v", cp.SourceKey, err)
		}
	}
}
