package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/storage"
)

const defaultSessionRecoveryTTL = 15 * time.Minute

// Registry keeps bounded session ledgers alive across transport reconnects.
// It is an explicit seam: production may replace it with durable storage
// without changing either transport's replay contract.
type Registry struct {
	mu             sync.Mutex
	maxBytes       int
	directory      string
	roots          *filerouting.RoutedRoots
	sessions       map[string]*Ledger
	locks          map[string]*registryLock
	persisted      map[string]PersistedState
	logOps         map[string]int
	spoolDirs      map[string]string
	expiry         time.Duration
	timers         map[string]*time.Timer
	generation     map[string]uint64
	nextGeneration uint64
	nativeReplay   *nativeReplayCapacity
	nativePins     map[*Ledger]int
}

type registryLock struct {
	mu   sync.Mutex
	refs int
}

type persistenceDelta struct {
	Kind      string          `json:"kind"`
	Snapshot  *PersistedState `json:"snapshot,omitempty"`
	Chunk     *Chunk          `json:"chunk,omitempty"`
	Sequence  int64           `json:"sequence,omitempty"`
	EndSample int64           `json:"end_sample,omitempty"`
	Segment   *Segment        `json:"segment,omitempty"`
	Terminal  TerminalReason  `json:"terminal,omitempty"`
}

func persistenceDeltas(previous, next PersistedState) []persistenceDelta {
	if (previous.NativeRoute == nil && next.NativeRoute != nil) || previous.MaxBytes != next.MaxBytes {
		return []persistenceDelta{{Kind: "snapshot", Snapshot: &next}}
	}
	var deltas []persistenceDelta
	// Receive enforces contiguous, increasing sequences. Anything at or below
	// the last persisted sequence is already represented in the disk journal.
	start := len(next.Received)
	for start > 0 && int64(next.Received[start-1].Sequence) > previous.ReceivedSequence {
		start--
	}
	for index := start; index < len(next.Received); index++ {
		deltas = append(deltas, persistenceDelta{Kind: "receive", Chunk: &next.Received[index]})
	}
	if next.ProcessedSequence > previous.ProcessedSequence {
		deltas = append(deltas, persistenceDelta{Kind: "ack", Sequence: next.ProcessedSequence, EndSample: next.ProcessedEndSample})
	}
	previousSegments := make(map[string]struct{}, len(previous.Committed))
	for _, segment := range previous.Committed {
		previousSegments[segment.ID] = struct{}{}
	}
	for index := range next.Committed {
		segment := next.Committed[index]
		if _, ok := previousSegments[segment.ID]; !ok {
			copySegment := segment
			deltas = append(deltas, persistenceDelta{Kind: "commit", Segment: &copySegment})
		}
	}
	if next.InputEnded && !previous.InputEnded {
		deltas = append(deltas, persistenceDelta{Kind: "input_end"})
	}
	if next.TerminalReason != previous.TerminalReason {
		deltas = append(deltas, persistenceDelta{Kind: "terminal", Terminal: next.TerminalReason})
	}
	return deltas
}

func applyPersistenceDelta(state *PersistedState, delta persistenceDelta) *PersistedState {
	if delta.Kind == "snapshot" && delta.Snapshot != nil {
		copy := *delta.Snapshot
		return &copy
	}
	if state == nil {
		return nil
	}
	switch delta.Kind {
	case "receive":
		if delta.Chunk != nil {
			state.Received = append(state.Received, *delta.Chunk)
			if int64(delta.Chunk.Sequence) > state.ReceivedSequence {
				state.ReceivedSequence = int64(delta.Chunk.Sequence)
			}
		}
	case "ack":
		state.ProcessedSequence = delta.Sequence
		state.ProcessedEndSample = delta.EndSample
		retained := state.Received[:0]
		for _, chunk := range state.Received {
			if int64(chunk.Sequence) > delta.Sequence {
				retained = append(retained, chunk)
			}
		}
		state.Received = retained
	case "commit":
		if delta.Segment != nil {
			state.Committed = append(state.Committed, *delta.Segment)
		}
	case "input_end":
		state.InputEnded = true
	case "terminal":
		state.TerminalReason = delta.Terminal
	}
	return state
}

// NewRoutedDiskRegistry persists ledgers beneath the per-request data root.
// A Test Genie lease changes that root without changing the stream protocol.
func NewRoutedDiskRegistry(roots *filerouting.RoutedRoots, maxBytes int) (*Registry, error) {
	if roots == nil {
		return nil, fmt.Errorf("stt session: routed roots are required")
	}
	// RoutedRoots.Pick(ctx, class) is the file-isolation seam. The startup
	// directory is resolved once here; request-scoped reloads resolve it again
	// through OpenContext below.
	directory, err := roots.Pick(context.Background(), storage.ClassData)
	if err != nil {
		return nil, fmt.Errorf("resolve session persistence directory: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(directory, "stt-session-spool"), 0o700); err != nil {
		return nil, fmt.Errorf("create session persistence directory: %w", err)
	}
	r := NewRegistry(maxBytes)
	r.roots = roots
	if maxBytes <= 0 {
		r.nativeReplay = newNativeReplayCapacity()
		if err := r.inventoryNativeReplay(filepath.Join(directory, "stt-session-spool")); err != nil {
			return nil, err
		}
	}
	return r, nil
}

func NewRegistry(maxBytes int) *Registry {
	return newRegistry(maxBytes, defaultSessionRecoveryTTL)
}

func newRegistry(maxBytes int, recoveryTTL time.Duration) *Registry {
	if maxBytes <= 0 {
		maxBytes = 64 << 20
	}
	if recoveryTTL <= 0 {
		recoveryTTL = defaultSessionRecoveryTTL
	}
	return &Registry{
		maxBytes: maxBytes, sessions: make(map[string]*Ledger), locks: make(map[string]*registryLock),
		persisted: make(map[string]PersistedState), logOps: make(map[string]int), spoolDirs: make(map[string]string), expiry: recoveryTTL,
		timers: make(map[string]*time.Timer), generation: make(map[string]uint64),
	}
}

// NewDiskRegistry persists each bounded ledger with owner-only permissions so
// a process restart can offer replay rather than silently starting empty.
func NewDiskRegistry(directory string, maxBytes int) (*Registry, error) {
	if directory == "" {
		return nil, fmt.Errorf("stt session: persistence directory is required")
	}
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return nil, fmt.Errorf("create session persistence directory: %w", err)
	}
	r := NewRegistry(maxBytes)
	r.directory = directory
	return r, nil
}

// Open returns the same ledger for a valid reconnect. Session identity and
// resume token are mandatory; accepting either implicitly would turn a retry
// into a fresh session and make silent loss possible.
func (r *Registry) Open(sessionID, resumeToken string) (*Ledger, bool, error) {
	return r.OpenContext(context.Background(), sessionID, resumeToken)
}

func (r *Registry) touch(sessionID string) {
	r.scheduleExpiry(sessionID, r.expiry)
}

func (r *Registry) scheduleExpiry(sessionID string, delay time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.scheduleExpiryLocked(sessionID, delay)
}

func (r *Registry) scheduleExpiryLocked(sessionID string, delay time.Duration) {
	if timer := r.timers[sessionID]; timer != nil {
		timer.Stop()
	}
	r.nextGeneration++
	generation := r.nextGeneration
	r.generation[sessionID] = generation
	r.timers[sessionID] = time.AfterFunc(delay, func() {
		r.expire(sessionID, generation)
	})
}

func (r *Registry) inventoryNativeReplay(directory string) error {
	if r.nativeReplay == nil {
		return nil
	}
	found, err := r.nativeReplay.inventory(directory, r.expiry)
	if err != nil {
		return fmt.Errorf("inventory native replay reservations: %w", err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for key, expiry := range found {
		if r.spoolDirs[key.sessionID] != "" {
			continue
		}
		r.spoolDirs[key.sessionID] = key.directory
		r.scheduleExpiryLocked(key.sessionID, time.Until(expiry))
	}
	return nil
}

func (r *Registry) attachNativeReplay(ledger *Ledger, directory string) error {
	if r.nativeReplay == nil {
		return nil
	}
	key := nativeReplayKey{directory, ledger.SessionID()}
	return ledger.prepareNativeReservation(func() (int, error) { return r.nativeReplay.reserve(key) })
}

func (r *Registry) expire(sessionID string, generation uint64) {
	// Expiry is the bounded recovery window for a client that disappeared
	// before terminal delivery. RemoveContext also clears the persisted replay
	// spool, so abandoned sessions cannot accumulate on disk indefinitely.
	_ = r.removeContext(context.Background(), sessionID, generation)
}

// validSessionID enforces a path-segment contract independent of the host OS.
// filepath.Base alone is insufficient here because Windows treats backslash
// as a separator while Unix does not, so the same protocol identity could
// resolve to a different persisted file on another platform.
func validSessionID(sessionID string) bool {
	if sessionID == "" || sessionID != strings.TrimSpace(sessionID) || strings.ContainsAny(sessionID, `/\\<>:"|?*`) || strings.HasSuffix(sessionID, ".") {
		return false
	}
	for _, r := range sessionID {
		if r < 0x20 {
			return false
		}
	}
	// Windows reserves these device names even when followed by an extension.
	base := strings.ToUpper(strings.SplitN(sessionID, ".", 2)[0])
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return false
	}
	if len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '1' && base[3] <= '9' {
		return false
	}
	return true
}

func (r *Registry) OpenContext(ctx context.Context, sessionID, resumeToken string) (*Ledger, bool, error) {
	return r.OpenStreamContext(ctx, sessionID, resumeToken, "")
}

// OpenStreamContext verifies the routed storage scope, resume token and bound actor
// before refreshing an existing turn or exposing persisted speech.
func (r *Registry) OpenStreamContext(ctx context.Context, sessionID, resumeToken, actor string) (*Ledger, bool, error) {
	ledger, resumed, _, err := r.openStreamContext(ctx, sessionID, resumeToken, actor, false)
	return ledger, resumed, err
}

// OpenPinnedStreamContext admits a transport and pins its ledger in the same
// critical section. A previous owner may release concurrently.
func (r *Registry) OpenPinnedStreamContext(ctx context.Context, sessionID, resumeToken, actor string) (*Ledger, bool, func() error, error) {
	return r.openStreamContext(ctx, sessionID, resumeToken, actor, true)
}

func (r *Registry) openStreamContext(ctx context.Context, sessionID, resumeToken, actor string, pin bool) (*Ledger, bool, func() error, error) {
	if sessionID == "" || resumeToken == "" {
		return nil, false, nil, fmt.Errorf("stt session: session id and resume token are required")
	}
	if !validSessionID(sessionID) {
		return nil, false, nil, fmt.Errorf("stt session: invalid session id")
	}
	release := r.acquireSessionLock(sessionID)
	defer release()
	ledger, resumed, err := r.openStreamLocked(ctx, sessionID, resumeToken, actor)
	if err != nil || !pin {
		return ledger, resumed, nil, err
	}
	unpin, err := r.pinNativeReplayLocked(ctx, sessionID, ledger)
	return ledger, resumed, unpin, err
}

func (r *Registry) openStreamLocked(ctx context.Context, sessionID, resumeToken, actor string) (*Ledger, bool, error) {
	directory, err := r.directoryFor(ctx)
	if err != nil {
		return nil, false, err
	}
	if err := r.inventoryNativeReplay(directory); err != nil {
		return nil, false, err
	}
	r.mu.Lock()
	if bound := r.spoolDirs[sessionID]; bound != "" && bound != directory {
		r.mu.Unlock()
		return nil, false, ErrInvalidResumeToken
	}
	if ledger, ok := r.sessions[sessionID]; ok {
		r.mu.Unlock()
		if err := ledger.validateResumeToken(resumeToken, actor); err != nil {
			return nil, false, err
		}
		r.touch(sessionID)
		return ledger, true, nil
	}
	r.mu.Unlock()
	if r.directory != "" || r.roots != nil {
		key := nativeReplayKey{directory, sessionID}
		var coldResume bool
		if r.nativeReplay != nil {
			coldResume, err = r.nativeReplay.beginResume(key, resumeToken, actor)
			if err != nil {
				return nil, false, err
			}
			defer func() {
				if coldResume {
					_ = r.nativeReplay.finishResume(key, false)
				}
			}()
		}
		if state, err := r.loadLocked(ctx, sessionID); err != nil {
			return nil, false, err
		} else if state != nil {
			if state.ResumeToken != resumeToken || (state.NativeRoute != nil && state.NativeRoute.Actor != "" && state.NativeRoute.Actor != actor) {
				return nil, false, ErrInvalidResumeToken
			}
			if r.nativeReplay != nil && state.NativeRoute != nil && state.TerminalReason == TerminalNone {
				if _, err := r.nativeReplay.reserve(key); err != nil {
					return nil, false, err
				}
			}
			// The decoder allocated private PCM that can be shared immutably
			// with the ledger and the persistence cursor.
			ledger, err := restore(*state, false)
			if err != nil {
				return nil, false, err
			}
			if err := r.attachNativeReplay(ledger, directory); err != nil {
				return nil, false, err
			}
			if coldResume {
				if state.NativeRoute == nil || state.TerminalReason == TerminalCompleted ||
					nativeReplayClosed(state.TerminalReason, state.ReceivedSequence, state.ProcessedSequence) {
					return nil, false, ErrTerminal
				}
				if err := r.nativeReplay.finishResume(key, true); err != nil {
					return nil, false, err
				}
				coldResume = false
			}
			if limit := ledger.nativeJournalLimit(); limit > 0 && limit == state.MaxBytes {
				state.Received = nil
			}
			r.mu.Lock()
			r.sessions[sessionID] = ledger
			r.persisted[sessionID] = *state
			r.mu.Unlock()
			r.touch(sessionID)
			return ledger, true, nil
		} else if coldResume {
			return nil, false, ErrTerminal
		}
	}
	ledger, err := New(Config{SessionID: sessionID, ResumeToken: resumeToken, MaxBytes: r.maxBytes})
	if err != nil {
		return nil, false, err
	}
	ledger.openerActor = actor
	if err := r.attachNativeReplay(ledger, directory); err != nil {
		return nil, false, err
	}
	if err := r.persistLocked(ctx, ledger); err != nil {
		return nil, false, err
	}
	r.mu.Lock()
	r.sessions[sessionID] = ledger
	r.mu.Unlock()
	r.touch(sessionID)
	return ledger, false, nil
}

func (r *Registry) Persist(ledger *Ledger) error {
	return r.PersistContext(context.Background(), ledger)
}

func (r *Registry) PersistContext(ctx context.Context, ledger *Ledger) error {
	if r == nil || ledger == nil {
		return nil
	}
	id := ledger.SessionID()
	release := r.acquireSessionLock(id)
	defer release()
	r.mu.Lock()
	current := r.sessions[id]
	r.mu.Unlock()
	if current != ledger || ledger.isRetired() {
		return ErrTerminal
	}
	var err error
	if r.directory != "" || r.roots != nil {
		err = r.persistLocked(ctx, ledger)
	}
	if err == nil {
		r.touch(ledger.SessionID())
	}
	return err
}

// RemoveContext releases a session from the live registry and removes its
// replay spool. Callers use it after terminal delivery; the registry also
// uses it when the bounded reconnect window expires. A bounded per-session
// audio ledger is not enough for unlimited use if committed segment metadata
// remains reachable forever. The session lock is retained as a small
// synchronization sentinel so a late opener cannot race a cleanup into a
// second live ledger.
func (r *Registry) RemoveContext(ctx context.Context, sessionID string) error {
	return r.removeContext(ctx, sessionID, 0)
}

func (r *Registry) removeContext(ctx context.Context, sessionID string, expectedGeneration uint64) error {
	if r == nil || sessionID == "" {
		return nil
	}
	if !validSessionID(sessionID) {
		return fmt.Errorf("stt session: invalid session id")
	}
	release := r.acquireSessionLock(sessionID)
	defer release()

	r.mu.Lock()
	if expectedGeneration != 0 && r.generation[sessionID] != expectedGeneration {
		r.mu.Unlock()
		return nil
	}
	ledger := r.sessions[sessionID]
	if expectedGeneration != 0 && r.nativePins[ledger] > 0 {
		r.scheduleExpiryLocked(sessionID, r.expiry)
		r.mu.Unlock()
		return nil
	}
	spoolDirectory := r.spoolDirs[sessionID]
	r.mu.Unlock()
	if ledger != nil {
		ledger.retire()
	}
	if spoolDirectory == "" {
		var err error
		spoolDirectory, err = r.directoryFor(ctx)
		if err != nil {
			return err
		}
	}
	if spoolDirectory != "" {
		key := nativeReplayKey{spoolDirectory, sessionID}
		if err := unlinkSessionSpool(key); err != nil {
			r.touch(sessionID)
			return err
		}
		if r.nativeReplay != nil {
			if err := r.nativeReplay.release(key); err != nil {
				r.touch(sessionID)
				return err
			}
		}
		if r.roots != nil {
			r.roots.RecordWrite(ctx)
		}
	}
	r.mu.Lock()
	if timer := r.timers[sessionID]; timer != nil {
		timer.Stop()
	}
	delete(r.timers, sessionID)
	delete(r.generation, sessionID)
	delete(r.sessions, sessionID)
	delete(r.persisted, sessionID)
	delete(r.logOps, sessionID)
	delete(r.spoolDirs, sessionID)
	r.mu.Unlock()
	return nil
}

// Remove is the context-free convenience form used by in-process handlers.
func (r *Registry) Remove(sessionID string) error {
	return r.RemoveContext(context.Background(), sessionID)
}

func (r *Registry) acquireSessionLock(sessionID string) func() {
	r.mu.Lock()
	lock, ok := r.locks[sessionID]
	if !ok {
		lock = &registryLock{}
		r.locks[sessionID] = lock
	}
	lock.refs++
	r.mu.Unlock()
	lock.mu.Lock()
	return func() {
		lock.mu.Unlock()
		r.mu.Lock()
		lock.refs--
		if lock.refs == 0 && r.locks[sessionID] == lock {
			delete(r.locks, sessionID)
		}
		r.mu.Unlock()
	}
}

func (r *Registry) persistLocked(ctx context.Context, ledger *Ledger) error {
	if r.directory == "" && r.roots == nil {
		return nil
	}
	directory, err := r.directoryFor(ctx)
	if err != nil {
		return err
	}
	id := ledger.SessionID()
	r.mu.Lock()
	previous, ok := r.persisted[id]
	bound := r.spoolDirs[id]
	r.mu.Unlock()
	if bound != "" && bound != directory {
		return ErrInvalidResumeToken
	}
	nativeLimit := ledger.nativeJournalLimit()
	persistAfter := int64(-1)
	if nativeLimit > 0 && previous.NativeRoute != nil && previous.MaxBytes == nativeLimit {
		persistAfter = previous.ReceivedSequence
	}
	persisted := ledger.persistedStateAfter(persistAfter)
	closedNative := nativeLimit > 0 && nativeReplayClosed(persisted.TerminalReason, persisted.ReceivedSequence, persisted.ProcessedSequence)
	if ok {
		deltas := persistenceDeltas(previous, persisted)
		appendRoom := int64(-1)
		if nativeLimit > 0 && !closedNative && len(deltas) > 0 {
			var err error
			appendRoom, err = r.nativeReplay.appendRoom(nativeReplayKey{directory, id})
			if err != nil {
				return err
			}
		}
		if err := r.appendDeltas(ctx, directory, id, deltas, appendRoom); err != nil {
			return err
		}
		next := persisted
		if nativeLimit > 0 {
			next.Received = nil
		}
		r.mu.Lock()
		r.persisted[id] = next
		r.logOps[id] += len(deltas)
		logOps := r.logOps[id]
		r.mu.Unlock()
		// Native streams need the entire prefix until exact end coverage.
		// Avoid rewriting it during each normal compaction interval.
		if !closedNative && (nativeLimit > 0 || logOps < 128) {
			return nil
		}
	}
	state, err := json.Marshal(persisted)
	if err != nil {
		return fmt.Errorf("marshal session ledger: %w", err)
	}
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return fmt.Errorf("create session persistence directory: %w", err)
	}
	path := filepath.Join(directory, persisted.SessionID+".json")
	temporary, err := os.CreateTemp(directory, ".session-*")
	if err != nil {
		return fmt.Errorf("create session ledger temporary file: %w", err)
	}
	name := temporary.Name()
	defer os.Remove(name)
	if err := temporary.Chmod(0o600); err != nil {
		_ = temporary.Close()
		return err
	}
	if _, err := temporary.Write(state); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, path); err != nil {
		return fmt.Errorf("atomically persist session ledger: %w", err)
	}
	if err := os.Remove(filepath.Join(directory, id+".jsonl")); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("reclaim session journal: %w", err)
	}
	if closedNative {
		if err := r.nativeReplay.release(nativeReplayKey{directory, id}); err != nil {
			return fmt.Errorf("release native replay reservation: %w", err)
		}
	}
	r.mu.Lock()
	r.persisted[id] = persisted
	r.spoolDirs[id] = directory
	r.logOps[id] = 0
	r.mu.Unlock()
	if r.roots != nil {
		r.roots.RecordWrite(ctx)
	}
	return nil
}

func (r *Registry) appendDeltas(ctx context.Context, directory, sessionID string, deltas []persistenceDelta, appendRoom int64) error {
	if len(deltas) == 0 {
		return nil
	}
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return fmt.Errorf("create session persistence directory: %w", err)
	}
	file, err := os.OpenFile(filepath.Join(directory, sessionID+".jsonl"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open session ledger journal: %w", err)
	}
	defer file.Close()
	if err := file.Chmod(0o600); err != nil {
		return err
	}
	for _, delta := range deltas {
		encoded, err := json.Marshal(delta)
		if err != nil {
			return fmt.Errorf("marshal session ledger journal: %w", err)
		}
		if appendRoom >= 0 {
			n := int64(len(encoded)) + 1
			if n > appendRoom {
				return ErrResourceExhausted
			}
			appendRoom -= n
		}
		if _, err := file.Write(append(encoded, '\n')); err != nil {
			return fmt.Errorf("append session ledger journal: %w", err)
		}
	}
	if r.roots != nil {
		r.roots.RecordWrite(ctx)
	}
	return nil
}

func (r *Registry) loadLocked(ctx context.Context, sessionID string) (*PersistedState, error) {
	directory, err := r.directoryFor(ctx)
	if err != nil {
		return nil, err
	}
	var state *PersistedState
	contents, err := os.ReadFile(filepath.Join(directory, sessionID+".json"))
	if err == nil {
		var decoded PersistedState
		if err := json.Unmarshal(contents, &decoded); err != nil {
			return nil, fmt.Errorf("decode session ledger: %w", err)
		}
		state = &decoded
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("read session ledger: %w", err)
	}
	log, logErr := os.Open(filepath.Join(directory, sessionID+".jsonl"))
	if logErr != nil && !os.IsNotExist(logErr) {
		return nil, fmt.Errorf("read session ledger journal: %w", logErr)
	}
	if logErr == nil {
		defer log.Close()
		decoder := json.NewDecoder(log)
		for {
			var delta persistenceDelta
			err := decoder.Decode(&delta)
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, fmt.Errorf("decode session ledger journal: %w", err)
			}
			state = applyPersistenceDelta(state, delta)
		}
	}
	if state == nil {
		return nil, nil
	}
	r.mu.Lock()
	r.spoolDirs[sessionID] = directory
	r.mu.Unlock()
	return state, nil
}

// OwnerContext carries only routed storage authority into a retained worker.
// The worker never inherits caller headers, deadline or arbitrary context values.
func (r *Registry) OwnerContext(lifetime, request context.Context) (context.Context, error) {
	if r.roots == nil || !database.IsTestMode(request) {
		return lifetime, nil
	}
	testRoot, err := r.roots.PickRequired(request, storage.ClassData)
	if err != nil {
		return nil, err
	}
	scoped, err := r.roots.PinTestRoots(lifetime, r.roots.ActiveLeaseID())
	if err != nil {
		return nil, err
	}
	pinnedRoot, err := r.roots.PickRequired(scoped, storage.ClassData)
	if err != nil || pinnedRoot != testRoot {
		return nil, errors.New("native owner storage route changed")
	}
	return scoped, nil
}

func (r *Registry) directoryFor(ctx context.Context) (string, error) {
	if r.roots != nil {
		root, err := r.roots.PickRequired(ctx, storage.ClassData)
		if err != nil {
			return "", fmt.Errorf("resolve session persistence root: %w", err)
		}
		return filepath.Join(root, "stt-session-spool"), nil
	}
	return r.directory, nil
}
