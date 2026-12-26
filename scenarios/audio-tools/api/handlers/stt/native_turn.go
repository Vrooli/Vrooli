package stt

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"audio-tools/internal/logx"
	"audio-tools/internal/stt/chain"
	"audio-tools/internal/stt/native"
	"audio-tools/internal/stt/session"

	"audio-tools/internal/catalog"
	"audio-tools/internal/stt/streamidle"
	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	"google.golang.org/protobuf/proto"
)

const nativeAttachmentGrace = 15 * time.Second
const nativeMaxFrameBytes = 32_000

var errNativeAttachmentReplaced = errors.New("native stream attachment was superseded")
var errNativeAttachmentGone = errors.New("native stream consumer disconnected")

func nativeStreamActor(ctx context.Context) string {
	p, ok := identity.PrincipalFromContext(ctx)
	if !ok {
		return ""
	}
	// Store only a stable, noncredential key in the private speech journal.
	fields := []string{string(p.Kind), p.Subject, p.Realm, p.Issuer}
	b, _ := json.Marshal(fields)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func nativeStartContract(start *sttv1.StreamStart) string {
	b, _ := json.Marshal(struct {
		Format      commonv1.AudioFormat
		Rate        int32
		Language    string
		Prompt      string
		SkipSpeaker bool
	}{start.GetInputFormat(), start.GetInputSampleRateHz(), start.GetLanguage(), start.GetInitialPrompt(), start.GetSkipSpeakerVerification()})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func nativeStartMatches(route session.NativeRoute, start *sttv1.StreamStart) bool {
	override := streamStartEngineID(start)
	return (override == "" || override == route.EngineID) && route.StartContract == nativeStartContract(start)
}

func bindRetainedNativeRoute(route session.NativeRoute, start *sttv1.StreamStart, actor string) session.NativeRoute {
	if actor == "" || start.GetInputFormat() != commonv1.AudioFormat_AUDIO_FORMAT_PCM_S16LE || start.GetInputSampleRateHz() != 16000 {
		return route
	}
	model, ok := catalog.DefaultModels().ByEngineModelID(route.EngineID, route.ModelID)
	if !ok || model.RuntimeCompositionSHA256 == "" {
		return route
	}
	route.Actor = actor
	route.Composition = model.RuntimeCompositionSHA256
	route.StartContract = nativeStartContract(start)
	return route
}

type nativeTurnRegistry struct {
	mu    sync.Mutex
	turns map[*session.Ledger]*nativeTurn
}

func (r *nativeTurnRegistry) find(ledger *session.Ledger) *nativeTurn {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.turns[ledger]
}

func (r *nativeTurnRegistry) serve(
	ctx context.Context, stream transcribeStreamTransport, start *sttv1.StreamStart, registry *session.Registry, ledger *session.Ledger,
	idle time.Duration, lifetime *native.Lifetime, logger logx.Logger, run func(context.Context, transcribeStreamTransport, bool) error,
) error {
	r.mu.Lock()
	turn := r.turns[ledger]
	if turn == nil {
		if r.turns == nil {
			r.turns = make(map[*session.Ledger]*nativeTurn)
		}
		if idle <= 0 {
			idle = streamidle.DefaultTimeout
		}
		processCtx, release, err := lifetime.Begin()
		if err != nil {
			r.mu.Unlock()
			return err
		}
		scoped, err := registry.OwnerContext(processCtx, ctx)
		if err != nil {
			release()
			r.mu.Unlock()
			return connect.NewError(connect.CodeFailedPrecondition, err)
		}
		releaseReplay, err := registry.PinNativeReplay(scoped, ledger)
		if err != nil {
			release()
			r.mu.Unlock()
			return connect.NewError(connect.CodeUnavailable, err)
		}
		ownerCtx, cancel := context.WithCancel(scoped)
		state := ledger.MetadataSnapshot()
		turn = &nativeTurn{
			ctx: ownerCtx, cancel: cancel, ledger: ledger, idle: idle,
			input: make(chan *sttv1.TranscribeStreamRequest, 1), inputSpace: make(chan struct{}, 1),
			finished: make(chan struct{}),
			received: state.ReceivedSequence, endSample: state.ReceivedEndSample, pending: make(map[uint64]nativeFrame),
		}
		if ledger.InputEnded() {
			turn.ending = true
			turn.input <- &sttv1.TranscribeStreamRequest{Payload: &sttv1.TranscribeStreamRequest_End{End: &sttv1.StreamEnd{}}}
		}
		r.turns[ledger] = turn
		go func() {
			defer release()
			defer func() {
				logStreamHandlerFailure(logger, "park_native_replay", releaseReplay())
			}()
			err := run(ownerCtx, turn, true)
			cancel()
			r.mu.Lock()
			defer r.mu.Unlock()
			turn.complete(err)
			delete(r.turns, ledger)
		}()
	}
	r.mu.Unlock()
	return turn.attach(ctx, stream, start)
}

// nativeTurn adapts the existing single transport-neutral pipeline to a series
// of fenced consumer transports. Nobody else can advance its native input.
type nativeTurn struct {
	ctx        context.Context
	cancel     context.CancelFunc
	ledger     *session.Ledger
	idle       time.Duration
	input      chan *sttv1.TranscribeStreamRequest
	inputSpace chan struct{}
	finished   chan struct{}

	mu                                                sync.Mutex
	epoch                                             uint64
	attachment                                        *nativeAttachment
	timer                                             *time.Timer
	timerVersion                                      uint64
	received, endSample                               int64
	pending                                           map[uint64]nativeFrame
	ending                                            bool
	err                                               error
	accepted, status, ack, partial, failure, terminal *sttv1.TranscribeStreamEvent
	partialCommittedCount                             int
}

type nativeFrame struct {
	start, end int64
	digest     [32]byte
}

type nativeAttachment struct {
	epoch   uint64
	done    chan struct{}
	changed chan struct{}
}

func (t *nativeTurn) notifyLocked() {
	if t.attachment != nil {
		streamidle.Signal(t.attachment.changed)
	}
}

func (t *nativeTurn) complete(err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.err = err
	t.partial = nil
	if t.timer != nil {
		t.timer.Stop()
	}
	close(t.finished)
	t.notifyLocked()
}

func (t *nativeTurn) resetTimerLocked(timeout time.Duration, attachment *nativeAttachment) {
	if t.timer != nil {
		t.timer.Stop()
	}
	t.timerVersion++
	version := t.timerVersion
	t.timer = time.AfterFunc(timeout, func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.attachment == attachment && t.timerVersion == version {
			t.cancel()
		}
	})
}

func (t *nativeTurn) detach(attachment *nativeAttachment) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.attachment != attachment {
		return
	}
	close(attachment.done)
	// Keep the epoch for the grace timer; detach removes only the writer.
	t.attachment = nil
	if t.timer != nil {
		t.timer.Stop()
	}
	if t.ctx.Err() == nil {
		epoch := t.epoch
		t.timer = time.AfterFunc(nativeAttachmentGrace, func() {
			t.mu.Lock()
			defer t.mu.Unlock()
			if t.epoch == epoch && t.attachment == nil {
				t.cancel()
			}
		})
	}
}

func (t *nativeTurn) attach(ctx context.Context, stream transcribeStreamTransport, start *sttv1.StreamStart) (err error) {
	defer func() {
		if errors.Is(err, errNativeAttachmentGone) {
			err = nil
		}
	}()
	if !nativeStartMatches(t.ledger.NativeRoute(), start) {
		return connect.NewError(connect.CodeFailedPrecondition, session.ErrRouteConflict)
	}
	t.mu.Lock()
	if t.ctx.Err() != nil && t.terminal == nil {
		t.mu.Unlock()
		return connect.NewError(connect.CodeUnavailable, sttchain.ErrNativeRecognizerInterrupted)
	}
	if t.attachment != nil {
		close(t.attachment.done)
	}
	t.epoch++
	attachment := &nativeAttachment{epoch: t.epoch, done: make(chan struct{}), changed: make(chan struct{}, 1)}
	t.attachment = attachment
	t.resetTimerLocked(t.idle, attachment)
	t.notifyLocked()
	t.mu.Unlock()
	defer t.detach(attachment)

	readResult := make(chan error, 1)

	var delivered int
	var previous [6]*sttv1.TranscribeStreamEvent
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-attachment.done:
			return connect.NewError(connect.CodeAborted, errNativeAttachmentReplaced)
		case err := <-readResult:
			if isStreamTransportInterruption(err) {
				return nil
			}
			if err != nil {
				return err
			}
			// The explicit marker was queued. Continue waiting for Done.
		case <-attachment.changed:
			t.mu.Lock()
			next := [6]*sttv1.TranscribeStreamEvent{t.accepted, t.status, t.ack, t.partial, t.failure, t.terminal}
			partialCommittedCount := t.partialCommittedCount
			t.mu.Unlock()
			if next[0] != nil {
				if previous[0] == nil {
					if err := sendNativeAttachment(attachment, stream, next[0]); err != nil {
						return err
					}
					go func() { readResult <- t.receiveAttachment(ctx, attachment, stream) }()
				}
				if err := t.sendCommitted(attachment, stream, &delivered); err != nil {
					return err
				}
				for index, event := range next[1:] {
					if event == nil || event == previous[index+1] {
						continue
					}
					// The ledger can advance while the attachment sends its
					// snapshot. A scoped preview captured before a commit
					// must not appear after that commit on the wire.
					if event.GetPartial().GetSegmentLocal() && delivered != partialCommittedCount {
						continue
					}
					if err := sendNativeAttachment(attachment, stream, event); err != nil {
						return err
					}
				}
			}
			previous = next
			select {
			case <-t.finished:
				// Re-read once if the owner finished after the snapshot.
				t.mu.Lock()
				err := t.err
				terminal := t.terminal
				t.mu.Unlock()
				if terminal == nil || terminal == previous[5] {
					return err
				}
				streamidle.Signal(attachment.changed)
			default:
			}
		}
	}
}

func sendNativeAttachment(attachment *nativeAttachment, stream transcribeStreamTransport, event *sttv1.TranscribeStreamEvent) error {
	select {
	case <-attachment.done:
		return connect.NewError(connect.CodeAborted, errNativeAttachmentReplaced)
	default:
	}
	if status := event.GetSessionStatus(); status != nil {
		event = proto.CloneOf(event)
		event.GetSessionStatus().Generation = attachment.epoch
	}
	err := stream.Send(event)
	if isStreamTransportInterruption(err) {
		return errNativeAttachmentGone
	}
	return err
}

func (t *nativeTurn) sendCommitted(attachment *nativeAttachment, stream transcribeStreamTransport, delivered *int) error {
	for {
		segments := t.ledger.CommittedSince(*delivered, 32)
		for _, segment := range segments {
			event := protoNativeCommit(segment, attachment.epoch)
			if err := sendNativeAttachment(attachment, stream, event); err != nil {
				return err
			}
			*delivered++
		}
		if len(segments) < 32 {
			return nil
		}
	}
}

func (t *nativeTurn) receiveAttachment(ctx context.Context, attachment *nativeAttachment, stream transcribeStreamTransport) error {
	for {
		request, err := stream.Receive()
		if err != nil {
			return err
		}
		if err := t.submit(ctx, attachment, request); err != nil {
			return err
		}
		if request.GetEnd() != nil {
			return nil
		}
	}
}

func (t *nativeTurn) submit(ctx context.Context, attachment *nativeAttachment, request *sttv1.TranscribeStreamRequest) error {
	chunk := request.GetAudioChunk()
	end := request.GetEnd() != nil
	if !end && (chunk == nil || chunk.GetStartSample() < 0 || chunk.GetEndSample() <= chunk.GetStartSample() ||
		chunk.GetEndSample()-chunk.GetStartSample() > nativeMaxFrameBytes/2 ||
		int64(len(chunk.GetAudio())) != 2*(chunk.GetEndSample()-chunk.GetStartSample())) {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("invalid canonical PCM stream frame"))
	}
	var frame nativeFrame
	if !end {
		frame = nativeFrame{chunk.GetStartSample(), chunk.GetEndSample(), sha256.Sum256(chunk.GetAudio())}
		if len(chunk.GetSha256()) != 0 && !bytes.Equal(chunk.GetSha256(), frame.digest[:]) {
			return connect.NewError(connect.CodeInvalidArgument, errors.New("invalid PCM digest"))
		}
	}
	for {
		t.mu.Lock()
		if t.attachment != attachment {
			t.mu.Unlock()
			return connect.NewError(connect.CodeAborted, errNativeAttachmentReplaced)
		}
		if t.ending {
			t.mu.Unlock()
			if end {
				return nil
			}
			return connect.NewError(connect.CodeFailedPrecondition, errors.New("native stream input is already ended"))
		}
		if t.ctx.Err() != nil {
			t.mu.Unlock()
			return connect.NewError(connect.CodeUnavailable, errors.New("native stream owner is closing"))
		}
		if !end {
			sequence := chunk.GetSequence()
			if sequence <= uint64(t.received) && t.received >= 0 {
				pending, present := t.pending[sequence]
				matches := (present && pending == frame) || t.ledger.MatchesChunk(sequence, frame.start, frame.end, frame.digest)
				t.mu.Unlock()
				if !matches {
					return connect.NewError(connect.CodeInvalidArgument, session.ErrChunkConflict)
				}
				return nil // An identical retry has already entered this owner.
			}
			if sequence != uint64(t.received+1) || frame.start != t.endSample {
				t.mu.Unlock()
				return connect.NewError(connect.CodeInvalidArgument, session.ErrGap)
			}
		}
		select {
		case t.input <- request:
			if end {
				t.ending = true
			} else {
				for seq, prior := range t.pending {
					if t.ledger.MatchesChunk(seq, prior.start, prior.end, prior.digest) {
						delete(t.pending, seq)
					}
				}
				t.pending[chunk.GetSequence()] = frame
				t.received++
				t.endSample = frame.end
			}
			t.resetTimerLocked(t.idle, attachment)
			t.mu.Unlock()
			return nil
		default:
			t.mu.Unlock()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-attachment.done:
			return connect.NewError(connect.CodeAborted, errNativeAttachmentReplaced)
		case <-t.ctx.Done():
			return t.ctx.Err()
		case <-t.inputSpace:
		}
	}
}

func (t *nativeTurn) Receive() (*sttv1.TranscribeStreamRequest, error) {
	select {
	case request := <-t.input:
		streamidle.Signal(t.inputSpace)
		return request, nil
	case <-t.ctx.Done():
		return nil, errors.Join(errStreamTransportInterrupted, t.ctx.Err())
	}
}

func (t *nativeTurn) Send(event *sttv1.TranscribeStreamEvent) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch {
	case event.GetSessionStatus().GetState() == "accepted":
		t.accepted = event
	case event.GetSessionStatus() != nil:
		t.status = event
	case event.GetAcknowledgement() != nil:
		t.ack = event
	case event.GetPartial() != nil:
		t.partial = event
		if event.GetPartial().GetSegmentLocal() {
			t.partialCommittedCount = t.ledger.MetadataSnapshot().CommittedCount
		}
	case event.GetSegment() != nil:
		if t.partial.GetPartial().GetSegmentLocal() {
			t.partial = nil
		}
	case event.GetDone() != nil:
		t.partial = nil
		t.terminal = event
	case event.GetError() != nil:
		t.partial = nil
		t.failure = event
	}
	// Segments are already in the existing commit ledger. Sending to a
	// detached or stalled client never blocks native event processing.
	t.notifyLocked()
	return nil
}

func (t *nativeTurn) RequestHeader() http.Header { return nil }
