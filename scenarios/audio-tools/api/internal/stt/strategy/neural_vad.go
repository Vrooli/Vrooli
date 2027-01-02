package strategy

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

const (
	speechActivityFrameSamples = 512
	speechActivityMaxFrames    = 8
)

// DefaultSpeechActivityThreshold is the stable neural VAD probability cutoff
// used by product strategies unless an experiment explicitly overrides it.
const DefaultSpeechActivityThreshold = 0.5

const speechActivityThreshold = DefaultSpeechActivityThreshold

type activityScore struct {
	start       int64
	end         int64
	probability float64
}

type activityMessage struct {
	Type       string  `json:"type"`
	Protocol   int     `json:"protocol_version,omitempty"`
	SampleRate int     `json:"sample_rate,omitempty"`
	Format     string  `json:"format,omitempty"`
	Sequence   *uint32 `json:"sequence,omitempty"`
	WireScores []struct {
		Start       int64   `json:"start_sample"`
		End         int64   `json:"end_sample"`
		Probability float64 `json:"probability"`
	} `json:"scores,omitempty"`
	SessionID        string `json:"session_id,omitempty"`
	FrameSamples     int    `json:"frame_samples,omitempty"`
	FrameMs          int    `json:"frame_ms,omitempty"`
	MaxFrames        int    `json:"max_frames_per_message,omitempty"`
	SampleCursor     int64  `json:"sample_cursor,omitempty"`
	DiscardedSamples int64  `json:"discarded_samples,omitempty"`
	AcceptedStart    int64  `json:"accepted_start_sample,omitempty"`
	AcceptedEnd      int64  `json:"accepted_end_sample,omitempty"`
}

// neuralVADSession is intentionally per Run invocation: the resource's
// recurrent model state belongs to exactly one WebSocket connection.
type neuralVADSession struct {
	conn           *websocket.Conn
	sequence       uint32
	maxFrames      int
	sampleOffset   int64
	inputBytes     []byte
	inputNext      int64
	hasInput       bool
	resourceCursor int64
	acceptedCursor int64
	scores         []activityScore
}

func speechActivityEndpoint(base string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("invalid speech-activity URL")
	}
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	case "ws", "wss":
	default:
		return "", fmt.Errorf("unsupported speech-activity URL scheme %q", u.Scheme)
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/v1/stream"
	return u.String(), nil
}

func openNeuralVAD(ctx context.Context, base string) (*neuralVADSession, error) {
	endpoint, err := speechActivityEndpoint(base)
	if err != nil {
		return nil, err
	}
	dialer := websocket.Dialer{HandshakeTimeout: 2 * time.Second}
	conn, _, err := dialer.DialContext(ctx, endpoint, http.Header{})
	if err != nil {
		return nil, err
	}
	s := &neuralVADSession{conn: conn}
	clear := s.withDeadline(ctx)
	err = conn.WriteJSON(map[string]any{"type": "start", "protocol_version": 1, "sample_rate": 16000, "format": "pcm_s16le"})
	clear()
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	var ready activityMessage
	if err := s.readJSON(ctx, &ready); err != nil {
		_ = conn.Close()
		return nil, err
	}
	// The start request fixes pcm_s16le and the resource rejects any other
	// format before sending ready. The ready contract does not echo `format`,
	// so compatibility is established from the accepted protocol/sample rate
	// plus the required session/frame bounds.
	if ready.Type != "ready" || ready.Protocol != 1 || ready.SampleRate != 16000 || ready.SessionID == "" || ready.FrameSamples != speechActivityFrameSamples || ready.FrameMs != 32 || ready.MaxFrames < 1 || ready.MaxFrames > speechActivityMaxFrames {
		_ = conn.Close()
		return nil, fmt.Errorf("speech-activity returned incompatible ready response")
	}
	s.maxFrames = ready.MaxFrames
	return s, nil
}

func (s *neuralVADSession) withDeadline(ctx context.Context) func() {
	deadline := time.Now().Add(1500 * time.Millisecond)
	setDeadline := func(value time.Time) {
		_ = s.conn.SetReadDeadline(value)
		_ = s.conn.SetWriteDeadline(value)
	}
	setDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { setDeadline(time.Now()) })
	return func() { stop(); setDeadline(time.Time{}) }
}

func (s *neuralVADSession) readJSON(ctx context.Context, target any) error {
	clear := s.withDeadline(ctx)
	defer clear()
	_, data, err := s.conn.ReadMessage()
	if err != nil {
		return err
	}
	if len(data) > 64*1024 {
		return fmt.Errorf("speech-activity response exceeds 64 KiB")
	}
	return json.Unmarshal(data, target)
}

func (s *neuralVADSession) writeRead(ctx context.Context, value any, target any) error {
	clear := s.withDeadline(ctx)
	defer clear()
	if err := s.conn.WriteJSON(value); err != nil {
		return err
	}
	_, data, err := s.conn.ReadMessage()
	if err != nil {
		return err
	}
	if len(data) > 64*1024 {
		return fmt.Errorf("speech-activity response exceeds 64 KiB")
	}
	return json.Unmarshal(data, target)
}

// add appends ordered PCM and sends complete 512-sample model frames in
// bounded batches. Incomplete input remains session-local until more arrives.
func (s *neuralVADSession) add(ctx context.Context, pcm []byte, absoluteStart int64) error {
	if len(pcm)%2 != 0 {
		return fmt.Errorf("speech-activity input has odd PCM byte count")
	}
	if len(pcm) == 0 {
		return nil
	}
	if !s.hasInput {
		s.inputNext = absoluteStart
		s.hasInput = true
		if s.sequence == 0 && len(s.scores) == 0 {
			s.sampleOffset = absoluteStart
		}
	} else if absoluteStart != s.inputNext {
		clear := s.withDeadline(ctx)
		err := s.conn.WriteJSON(map[string]string{"type": "reset"})
		if err == nil {
			var ack activityMessage
			var data []byte
			_, data, err = s.conn.ReadMessage()
			if err == nil {
				if len(data) > 64*1024 {
					err = fmt.Errorf("speech-activity reset response exceeds 64 KiB")
				} else {
					err = json.Unmarshal(data, &ack)
				}
				if err == nil && ack.Type != "reset" {
					err = fmt.Errorf("speech-activity reset acknowledgement expected")
				}
			}
			if err == nil {
				s.sampleOffset = absoluteStart - ack.SampleCursor
				s.resourceCursor = ack.SampleCursor
				s.acceptedCursor = ack.SampleCursor
			}
		}
		clear()
		if err != nil {
			return err
		}
		s.inputBytes = nil
		s.inputNext = absoluteStart
	}
	s.inputBytes = append(s.inputBytes, pcm...)
	s.inputNext += int64(len(pcm) / 2)
	for len(s.inputBytes) >= speechActivityFrameSamples*2 {
		frames := len(s.inputBytes) / (speechActivityFrameSamples * 2)
		if frames > s.maxFrames {
			frames = s.maxFrames
		}
		payloadLen := frames * speechActivityFrameSamples * 2
		msg := make([]byte, 4+payloadLen)
		binary.BigEndian.PutUint32(msg[:4], s.sequence)
		copy(msg[4:], s.inputBytes[:payloadLen])
		clear := s.withDeadline(ctx)
		if err := s.conn.WriteMessage(websocket.BinaryMessage, msg); err != nil {
			clear()
			return err
		}
		_, data, err := s.conn.ReadMessage()
		clear()
		if err != nil {
			return err
		}
		if len(data) > 64*1024 {
			return fmt.Errorf("speech-activity response exceeds 64 KiB")
		}
		var response activityMessage
		if err := json.Unmarshal(data, &response); err != nil {
			return err
		}
		if response.Type != "scores" || response.Sequence == nil || *response.Sequence != s.sequence {
			if response.Sequence == nil {
				return fmt.Errorf("speech-activity response omitted sequence; want %d", s.sequence)
			}
			return fmt.Errorf("speech-activity sequence mismatch: got %d, want %d", *response.Sequence, s.sequence)
		}
		acceptedEnd := s.acceptedCursor + int64(payloadLen/2)
		if response.AcceptedStart != s.acceptedCursor || response.AcceptedEnd != acceptedEnd || len(response.WireScores) != frames {
			return fmt.Errorf("speech-activity returned incomplete sample coverage: accepted [%d,%d) with %d scores, want [%d,%d) with %d scores", response.AcceptedStart, response.AcceptedEnd, len(response.WireScores), s.acceptedCursor, acceptedEnd, frames)
		}
		expectedSample := s.resourceCursor
		for _, score := range response.WireScores {
			if score.Start != expectedSample || score.End != score.Start+speechActivityFrameSamples || math.IsNaN(score.Probability) || math.IsInf(score.Probability, 0) || score.Probability < 0 || score.Probability > 1 {
				return fmt.Errorf("speech-activity returned invalid score interval")
			}
			s.scores = append(s.scores, activityScore{start: s.sampleOffset + score.Start, end: s.sampleOffset + score.End, probability: score.Probability})
			expectedSample = score.End
		}
		s.resourceCursor += int64(frames * speechActivityFrameSamples)
		s.acceptedCursor = acceptedEnd
		s.sequence++
		copy(s.inputBytes, s.inputBytes[payloadLen:])
		s.inputBytes = s.inputBytes[:len(s.inputBytes)-payloadLen]
	}
	return nil
}

// probability returns a duration-weighted likelihood only when every sample
// in the 20 ms decision interval is covered by scored 32 ms model intervals.
func (s *neuralVADSession) probability(start, end int64) (float64, bool) {
	if end <= start {
		return 0, false
	}
	cursor, weighted := start, 0.0
	for _, score := range s.scores {
		if score.end <= cursor || score.start >= end {
			continue
		}
		if score.start > cursor {
			return 0, false
		}
		coveredEnd := score.end
		if coveredEnd > end {
			coveredEnd = end
		}
		weighted += float64(coveredEnd-cursor) * score.probability
		cursor = coveredEnd
		if cursor == end {
			return weighted / float64(end-start), true
		}
	}
	return 0, false
}

func (s *neuralVADSession) discardBefore(sample int64) {
	first := 0
	for first < len(s.scores) && s.scores[first].end <= sample {
		first++
	}
	if first > 0 {
		copy(s.scores, s.scores[first:])
		s.scores = s.scores[:len(s.scores)-first]
	}
}

func (s *neuralVADSession) close(ctx context.Context) int64 {
	if s == nil || s.conn == nil {
		return 0
	}
	defer s.conn.Close()
	var ack activityMessage
	if err := s.writeRead(ctx, map[string]string{"type": "close"}, &ack); err != nil || ack.Type != "closed" {
		return 0
	}
	return ack.DiscardedSamples
}

// finish scores the buffered suffix once on normal end of input. Only
// the resource sees the extra zeros. Retain scores through the real end.
func (s *neuralVADSession) finish(ctx context.Context) error {
	if len(s.inputBytes) == 0 {
		return nil
	}
	end := s.inputNext
	if err := s.add(ctx, make([]byte, speechActivityFrameSamples*2-len(s.inputBytes)), end); err != nil {
		return err
	}
	s.scores[len(s.scores)-1].end = end
	return nil
}
