// Package session owns the replay-safe STT session contract. Transports may
// disconnect, but only this ledger decides acknowledged coverage and terminal
// state. Audio is retained until the processed cursor covers it.
package session

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"sort"
	"sync"

	"audio-tools/internal/protoint"
)

var (
	ErrGap                = errors.New("stt session: non-monotonic chunk sequence")
	ErrChunkConflict      = errors.New("stt session: duplicate chunk conflicts with retained digest")
	ErrResourceExhausted  = errors.New("stt session: retained audio quota exhausted")
	ErrIncompleteCoverage = errors.New("stt session: cannot complete before all audio is processed")
	ErrInvalidResumeToken = errors.New("stt session: invalid resume token")
	ErrUnknownChunk       = errors.New("stt session: processed acknowledgement exceeds received coverage")
	ErrSegmentConflict    = errors.New("stt session: committed segment identity conflicts")
	ErrRouteConflict      = errors.New("stt session: native route identity changed")
	ErrTerminal           = errors.New("stt session: terminal")
)

type TerminalReason string

const (
	TerminalNone               TerminalReason = ""
	TerminalCompleted          TerminalReason = "completed"
	TerminalIncompleteCoverage TerminalReason = "incomplete_coverage"
	TerminalResourceExhausted  TerminalReason = "resource_exhausted"
)

type ReceiveResult string

const (
	ReceivedNew       ReceiveResult = "received_new"
	ReceivedDuplicate ReceiveResult = "received_duplicate"
)

type Config struct {
	SessionID   string
	ResumeToken string
	MaxBytes    int
}

type Chunk struct {
	Sequence    uint64
	StartSample int64
	EndSample   int64
	Audio       []byte
}

type Segment struct {
	ID                 string
	Text               string
	StartSample        int64
	EndSample          int64
	SpeakerPolicy      string
	SpeakerPolicyCause string  `json:",omitempty"`
	Language           string  `json:",omitempty"`
	ModelID            string  `json:",omitempty"`
	AlignmentQuality   string  `json:",omitempty"`
	LatencyMS          float64 `json:",omitempty"`
}

type Snapshot struct {
	SessionID         string
	ReceivedSequence  int64
	ProcessedSequence int64
	RetainedBytes     int
	TerminalReason    TerminalReason
	Replay            []Chunk
	Committed         []Segment
}

// MetadataSnapshot is the payload-free view used by diagnostics and
// qualification observers. Replay audio and committed transcript text remain
// available only through the ledger's session-owned replay contract.
type MetadataSnapshot struct {
	SessionID          string
	ReceivedSequence   int64
	ProcessedSequence  int64
	ReceivedEndSample  int64
	ProcessedEndSample int64
	RetainedBytes      int
	CommittedCount     int
	TerminalReason     TerminalReason
}

// PersistedState is the bounded on-disk form of a ledger. It deliberately
// excludes transcript diagnostics beyond committed segment IDs/text; the file
// exists solely to finish or replay an interrupted turn and must live in a
// service-private 0700 directory.
type PersistedState struct {
	SessionID          string
	ResumeToken        string
	MaxBytes           int
	Received           []Chunk
	Committed          []Segment
	ReceivedSequence   int64
	ProcessedSequence  int64
	ProcessedEndSample int64 `json:",omitempty"`
	TerminalReason     TerminalReason
	NativeRoute        *NativeRoute `json:",omitempty"`
	InputEnded         bool         `json:",omitempty"`
}

// NativeRoute binds a replayable turn to the local recognizer that first
// admitted it. Retained turns also bind the verified actor and start contract.
type NativeRoute struct {
	EngineID      string
	ModelID       string
	Composition   string `json:",omitempty"`
	Actor         string `json:",omitempty"`
	StartContract string `json:",omitempty"`
}

type retainedChunk struct {
	Chunk
	digest [sha256.Size]byte
}

// Ledger is deliberately transport-free. It is safe for a receive pump,
// provider pump, and reconnect handler to use concurrently.
type Ledger struct {
	mu                 sync.Mutex
	cfg                Config
	received           map[uint64]retainedChunk
	committed          map[string]Segment
	committedOrder     []string
	receivedSequence   int64
	processedSequence  int64
	receivedEndSample  int64
	processedEndSample int64
	retainedBytes      int
	terminal           TerminalReason
	nativeRoute        NativeRoute
	reserveNative      func() (int, error)
	governedNative     bool
	retired            bool
	inputEnded         bool
	openerActor        string
}

func New(cfg Config) (*Ledger, error) {
	if cfg.SessionID == "" || cfg.ResumeToken == "" || cfg.MaxBytes <= 0 {
		return nil, fmt.Errorf("stt session: session id, resume token, and positive max bytes are required")
	}
	return &Ledger{cfg: cfg, received: make(map[uint64]retainedChunk), committed: make(map[string]Segment), receivedSequence: -1, processedSequence: -1}, nil
}

func (l *Ledger) Receive(chunk Chunk) (ReceiveResult, error) {
	return l.receive(chunk, true)
}

// receive can adopt PCM allocated by the private journal decoder. Buffers
// supplied by public callers are copied so they can be reused or modified.
func (l *Ledger) receive(chunk Chunk, copyPCM bool) (ReceiveResult, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.retired || l.terminal != TerminalNone {
		return "", ErrTerminal
	}
	if chunk.EndSample < chunk.StartSample {
		return "", fmt.Errorf("stt session: invalid sample range")
	}
	digest := sha256.Sum256(chunk.Audio)
	if retained, ok := l.received[chunk.Sequence]; ok {
		if retained.digest != digest || retained.StartSample != chunk.StartSample || retained.EndSample != chunk.EndSample {
			return "", ErrChunkConflict
		}
		return ReceivedDuplicate, nil
	}
	if chunk.Sequence != protoint.ToUint64(l.receivedSequence+1) {
		return "", ErrGap
	}
	if len(chunk.Audio) > l.cfg.MaxBytes-l.retainedBytes ||
		(l.governedNative && len(l.received) >= nativeReplayMaxEntries) {
		l.terminal = TerminalResourceExhausted
		return "", ErrResourceExhausted
	}
	if copyPCM || len(chunk.Audio) == 0 {
		chunk.Audio = append([]byte(nil), chunk.Audio...)
	}
	l.received[chunk.Sequence] = retainedChunk{Chunk: chunk, digest: digest}
	l.receivedSequence = protoint.FromUint64(chunk.Sequence)
	l.receivedEndSample = chunk.EndSample
	l.retainedBytes += len(chunk.Audio)
	return ReceivedNew, nil
}

func (l *Ledger) AcknowledgeProcessed(sequence uint64) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.receivedSequence < 0 || sequence > protoint.ToUint64(l.receivedSequence) {
		return ErrUnknownChunk
	}
	if protoint.FromUint64(sequence) <= l.processedSequence {
		return nil
	}
	for next := l.processedSequence + 1; next <= protoint.FromUint64(sequence); next++ {
		chunk, ok := l.received[protoint.ToUint64(next)]
		if !ok {
			return ErrUnknownChunk
		}
		delete(l.received, protoint.ToUint64(next))
		l.retainedBytes -= len(chunk.Audio)
		l.processedEndSample = chunk.EndSample
	}
	l.processedSequence = protoint.FromUint64(sequence)
	return nil
}

// MatchesRetained identifies an acknowledgement in the transport's replay
// journal without copying replay audio or committing recognition progress.
func (l *Ledger) MatchesRetained(sequence int64, endSample int64) bool {
	if sequence < 0 {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	chunk, ok := l.received[protoint.ToUint64(sequence)]
	return ok && chunk.EndSample == endSample
}

// MatchesChunk compares a retransmission to the retained bytes without copying them.
func (l *Ledger) MatchesChunk(sequence uint64, start, end int64, digest [32]byte) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	chunk, ok := l.received[sequence]
	return ok && chunk.StartSample == start && chunk.EndSample == end && chunk.digest == digest
}

func (l *Ledger) Commit(segment Segment) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if segment.ID == "" {
		return false, fmt.Errorf("stt session: segment id is required")
	}
	if existing, ok := l.committed[segment.ID]; ok {
		if existing != segment {
			return false, ErrSegmentConflict
		}
		return false, nil
	}
	l.committed[segment.ID] = segment
	// Commit order is the canonical order for backends that do not report
	// sample cursors (OverlapAgree today). A map cannot preserve it.
	l.committedOrder = append(l.committedOrder, segment.ID)
	return true, nil
}

func (l *Ledger) Complete() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.terminal != TerminalNone {
		return ErrTerminal
	}
	if l.processedSequence != l.receivedSequence {
		l.terminal = TerminalIncompleteCoverage
		return ErrIncompleteCoverage
	}
	// Completed ledgers remain available for terminal replay. Release the
	// empty chunk index so it does not retain capacity for the whole turn.
	l.received = nil
	l.terminal = TerminalCompleted
	return nil
}

// Fail names an explicit terminal outcome while retaining replayable chunks.
// It is used for malformed input, disconnect, and provider failures; callers
// must never substitute a generic done for this outcome.
func (l *Ledger) Fail(reason TerminalReason) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.terminal == TerminalNone {
		l.terminal = reason
	}
}

func (l *Ledger) validateResumeToken(token, actor string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if subtle.ConstantTimeCompare([]byte(token), []byte(l.cfg.ResumeToken)) != 1 ||
		l.retired || (l.nativeRoute.Actor != "" && l.nativeRoute.Actor != actor) ||
		(l.nativeRoute == (NativeRoute{}) && l.openerActor != "" && l.openerActor != actor) {
		return ErrInvalidResumeToken
	}
	return nil
}

func (l *Ledger) retire() {
	l.mu.Lock()
	l.retired = true
	l.mu.Unlock()
}

func (l *Ledger) isRetired() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.retired
}

func (l *Ledger) prepareNativeReservation(reserve func() (int, error)) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reserveNative = reserve
	if l.nativeRoute != (NativeRoute{}) && l.terminal == TerminalNone {
		return l.reserveNativeLocked()
	}
	return nil
}

func (l *Ledger) reserveNativeLocked() error {
	if l.governedNative || l.reserveNative == nil {
		return nil
	}
	limit, err := l.reserveNative()
	if err != nil {
		return err
	}
	if limit > l.cfg.MaxBytes {
		l.cfg.MaxBytes = limit
	}
	l.governedNative = true
	return nil
}

func (l *Ledger) nativeJournalLimit() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.governedNative {
		return 0
	}
	return l.cfg.MaxBytes
}

func (l *Ledger) Resume(token string) (Snapshot, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if token != l.cfg.ResumeToken {
		return Snapshot{}, ErrInvalidResumeToken
	}
	return l.snapshotLocked(), nil
}

func (l *Ledger) Snapshot() Snapshot {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.snapshotLocked()
}

func (l *Ledger) MetadataSnapshot() MetadataSnapshot {
	if l == nil {
		return MetadataSnapshot{}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return MetadataSnapshot{
		SessionID:          l.cfg.SessionID,
		ReceivedSequence:   l.receivedSequence,
		ProcessedSequence:  l.processedSequence,
		ReceivedEndSample:  l.receivedEndSample,
		ProcessedEndSample: l.processedEndSample,
		RetainedBytes:      l.retainedBytes,
		CommittedCount:     len(l.committed),
		TerminalReason:     l.terminal,
	}
}

// CommittedSegments returns an ordered copy of the durable transcript commits
// without copying the retained PCM replay journal. Reconnect handlers that
// only need transcript metadata should avoid the full Snapshot allocation.
func (l *Ledger) CommittedSegments() []Segment {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return committedInSampleOrder(l.committed, l.committedOrder)
}

// CommittedSince returns a bounded page of native commits in arrival order.
func (l *Ledger) CommittedSince(offset, limit int) []Segment {
	l.mu.Lock()
	defer l.mu.Unlock()
	if offset >= len(l.committedOrder) {
		return nil
	}
	ids := l.committedOrder[offset:min(offset+limit, len(l.committedOrder))]
	out := make([]Segment, 0, len(ids))
	for _, id := range ids {
		out = append(out, l.committed[id])
	}
	return out
}

func (l *Ledger) RecordInputEnd() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.inputEnded = true
}

func (l *Ledger) InputEnded() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.inputEnded
}

// ReleaseOpeningActor ends the temporary enrollment fence on an unbound legacy route.
func (l *Ledger) ReleaseOpeningActor(actor string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.nativeRoute == (NativeRoute{}) && l.openerActor == actor {
		l.openerActor = ""
	}
}

func (l *Ledger) SessionID() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cfg.SessionID
}

func (l *Ledger) NativeRoute() NativeRoute {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.nativeRoute
}

func (l *Ledger) BindNativeRoute(route NativeRoute) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if route.EngineID == "" || route.ModelID == "" || l.nativeRoute != (NativeRoute{}) && l.nativeRoute != route ||
		(route.Actor != "" && l.openerActor != "" && route.Actor != l.openerActor) {
		return false, ErrRouteConflict
	}
	if l.retired {
		return false, ErrTerminal
	}
	if l.nativeRoute == route {
		return false, nil
	}
	if err := l.reserveNativeLocked(); err != nil {
		return false, err
	}
	l.nativeRoute = route
	return true, nil
}

// persistedState is private to the journal. It shares immutable PCM with the
// ledger so each append can serialize the new chunk without cloning the turn.
func (l *Ledger) persistedState() PersistedState {
	return l.persistedStateAfter(-1)
}

func (l *Ledger) persistedStateAfter(after int64) PersistedState {
	l.mu.Lock()
	defer l.mu.Unlock()
	state := PersistedState{
		SessionID: l.cfg.SessionID, ResumeToken: l.cfg.ResumeToken, MaxBytes: l.cfg.MaxBytes,
		ReceivedSequence: l.receivedSequence, ProcessedSequence: l.processedSequence, TerminalReason: l.terminal,
		ProcessedEndSample: l.processedEndSample, InputEnded: l.inputEnded,
	}
	if l.nativeRoute != (NativeRoute{}) {
		route := l.nativeRoute
		state.NativeRoute = &route
	}
	start := max(l.processedSequence, after) + 1
	if start <= l.receivedSequence {
		state.Received = make([]Chunk, 0, min(int64(len(l.received)), l.receivedSequence-start+1))
	}
	for sequence := start; sequence <= l.receivedSequence; sequence++ {
		if chunk, ok := l.received[protoint.ToUint64(sequence)]; ok {
			state.Received = append(state.Received, chunk.Chunk)
		}
	}
	state.Committed = committedInSampleOrder(l.committed, l.committedOrder)
	return state
}

func Restore(state PersistedState) (*Ledger, error) {
	return restore(state, true)
}

func restore(state PersistedState, copyPCM bool) (*Ledger, error) {
	ledger, err := New(Config{SessionID: state.SessionID, ResumeToken: state.ResumeToken, MaxBytes: state.MaxBytes})
	if err != nil {
		return nil, err
	}
	if state.NativeRoute != nil {
		if _, err := ledger.BindNativeRoute(*state.NativeRoute); err != nil {
			return nil, err
		}
	}
	ledger.mu.Lock()
	ledger.receivedSequence = state.ProcessedSequence
	ledger.processedSequence = state.ProcessedSequence
	ledger.processedEndSample = state.ProcessedEndSample
	ledger.receivedEndSample = state.ProcessedEndSample
	ledger.mu.Unlock()
	for _, chunk := range state.Received {
		if _, err := ledger.receive(chunk, copyPCM); err != nil {
			return nil, fmt.Errorf("restore retained chunk: %w", err)
		}
	}
	ledger.mu.Lock()
	ledger.receivedSequence = state.ReceivedSequence
	ledger.terminal = state.TerminalReason
	ledger.inputEnded = state.InputEnded
	ledger.mu.Unlock()
	for _, segment := range state.Committed {
		if _, err := ledger.Commit(segment); err != nil {
			return nil, fmt.Errorf("restore committed segment: %w", err)
		}
	}
	return ledger, nil
}

func (l *Ledger) snapshotLocked() Snapshot {
	s := Snapshot{SessionID: l.cfg.SessionID, ReceivedSequence: l.receivedSequence, ProcessedSequence: l.processedSequence, RetainedBytes: l.retainedBytes, TerminalReason: l.terminal}
	for sequence := l.processedSequence + 1; sequence <= l.receivedSequence; sequence++ {
		if chunk, ok := l.received[protoint.ToUint64(sequence)]; ok {
			chunk.Audio = append([]byte(nil), chunk.Audio...)
			s.Replay = append(s.Replay, chunk.Chunk)
		}
	}
	s.Committed = committedInSampleOrder(l.committed, l.committedOrder)
	return s
}

// committedInSampleOrder projects the committed map into canonical order:
// ascending sample range when the backend reports one, otherwise commit order
// (OverlapAgree does not populate sample cursors). Reconnect replay and
// persisted recovery promise a stable order, and map iteration order is random.
func committedInSampleOrder(committed map[string]Segment, order []string) []Segment {
	out := make([]Segment, 0, len(committed))
	seen := make(map[string]struct{}, len(order))
	for _, id := range order {
		segment, ok := committed[id]
		if !ok {
			continue
		}
		out = append(out, segment)
		seen[id] = struct{}{}
	}
	// Defensive: a segment restored without an order entry must still appear.
	for id, segment := range committed {
		if _, ok := seen[id]; !ok {
			out = append(out, segment)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].StartSample != out[j].StartSample {
			return out[i].StartSample < out[j].StartSample
		}
		return out[i].EndSample < out[j].EndSample
	})
	return out
}
