package googlecast

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"sync/atomic"
	"time"

	wirev1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/wire"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"

	"google.golang.org/protobuf/proto"
)

const (
	connectionNS            = "urn:x-cast:com.google.cast.tp.connection"
	receiverNS              = "urn:x-cast:com.google.cast.receiver"
	mediaNS                 = "urn:x-cast:com.google.cast.media"
	heartbeatNS             = "urn:x-cast:com.google.cast.tp.heartbeat"
	frameLimit              = 8 << 20
	defaultHeartbeatTimeout = 15 * time.Second
)

type castMessage struct {
	ProtocolVersion int    `json:"protocol_version"`
	SourceID        string `json:"source_id"`
	DestinationID   string `json:"destination_id"`
	Namespace       string `json:"namespace"`
	PayloadUTF8     string `json:"payload_utf8,omitempty"`
	PayloadBinary   []byte `json:"-"`
}

// Cast application payloads are JSON over the binary channel envelope. These
// typed shapes replace generic map walking while preserving absent-vs-zero
// presence for receiver volume and mute.
type castRequest struct {
	Type      string         `json:"type"`
	RequestID uint64         `json:"requestId,omitempty"`
	Volume    *castVolumeSet `json:"volume,omitempty"`
	AppID     string         `json:"appId,omitempty"`
}

type castVolumeSet struct {
	Level *float64 `json:"level,omitempty"`
	Muted *bool    `json:"muted,omitempty"`
}

type castWirePayload struct {
	Type             string                `json:"type"`
	RequestID        uint64                `json:"requestId,omitempty"`
	Status           json.RawMessage       `json:"status,omitempty"`
	PlayerState      string                `json:"playerState,omitempty"`
	MediaInformation *castMediaInformation `json:"mediaInformation,omitempty"`
}

type castReceiverStatus struct {
	Applications []castApplication `json:"applications,omitempty"`
	Volume       *castVolume       `json:"volume,omitempty"`
	PlayerState  string            `json:"playerState,omitempty"`
}

type castApplication struct {
	AppID       string `json:"appId,omitempty"`
	TransportID string `json:"transportId,omitempty"`
	SessionID   string `json:"sessionId,omitempty"`
}

type castVolume struct {
	ControlType string   `json:"controlType,omitempty"`
	Level       *float64 `json:"level,omitempty"`
	Muted       *bool    `json:"muted,omitempty"`
}

type castMediaStatus struct {
	PlayerState string     `json:"playerState,omitempty"`
	Media       *castMedia `json:"media,omitempty"`
}

type castMedia struct {
	Metadata *castMetadata `json:"metadata,omitempty"`
}

type castMetadata struct {
	Title  string `json:"title,omitempty"`
	Artist string `json:"artist,omitempty"`
}

type castMediaInformation struct {
	Metadata *castMetadata `json:"metadata,omitempty"`
}
type wireClient struct {
	endpoint          string
	expectedKey       string
	recordKey         func(string)
	dialer            func(context.Context) (net.Conn, error)
	heartbeatInterval time.Duration
	heartbeatTimeout  time.Duration
}

func (c *wireClient) dial(ctx context.Context) (net.Conn, error) {
	if c.dialer != nil {
		return c.dialer(ctx)
	}
	if c.expectedKey == "" && c.recordKey == nil {
		return nil, errReceiverProof
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	raw, err := (&net.Dialer{}).DialContext(ctx, "tcp", c.endpoint)
	if err != nil {
		return nil, err
	}
	deadline, _ := ctx.Deadline()
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	defer stop()
	_ = raw.SetDeadline(deadline)
	// Cast uses an ephemeral self-signed TLS certificate. The receiver
	// proves its device key against these exact TLS bytes before CONNECT.
	conn := tls.Client(raw, &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}) // #nosec G402 -- authenticated by receiverProof
	if err = conn.HandshakeContext(ctx); err != nil {
		raw.Close()
		return nil, err
	}
	key, err := receiverProof(conn)
	if err != nil || (c.expectedKey != "" && key != c.expectedKey) {
		raw.Close()
		return nil, errReceiverProof
	}
	if c.recordKey != nil {
		c.recordKey(key)
	}
	return conn, nil
}

func (c *wireClient) connect(ctx context.Context) (net.Conn, error) {
	conn, err := c.dial(ctx)
	if err != nil {
		return nil, err
	}
	if err := writeCast(conn, castMessage{ProtocolVersion: 0, SourceID: "sender-0", DestinationID: "receiver-0", Namespace: connectionNS, PayloadUTF8: `{"type":"CONNECT","origin":{}}`}); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

func (c *wireClient) request(ctx context.Context, namespace string, payload castRequest, destination string) (castWirePayload, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, err := c.connect(ctx)
	if err != nil {
		return castWirePayload{}, fmt.Errorf("Cast %s connect: %w", namespace, err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	if destination != "receiver-0" {
		if err := writeCast(conn, castMessage{ProtocolVersion: 0, SourceID: "sender-0", DestinationID: destination, Namespace: connectionNS, PayloadUTF8: `{"type":"CONNECT","origin":{}}`}); err != nil {
			return castWirePayload{}, err
		}
	}
	requestID := nextRequestID()
	payload.RequestID = requestID
	body, err := json.Marshal(payload)
	if err != nil {
		return castWirePayload{}, err
	}
	if err := writeCast(conn, castMessage{ProtocolVersion: 0, SourceID: "sender-0", DestinationID: destination, Namespace: namespace, PayloadUTF8: string(body)}); err != nil {
		return castWirePayload{}, err
	}
	for {
		msg, err := readCast(conn)
		if err != nil {
			return castWirePayload{}, fmt.Errorf("Cast %s response: %w", namespace, err)
		}
		if msg.PayloadUTF8 == "" {
			continue
		}
		if msg.Namespace == heartbeatNS {
			var heartbeat struct {
				Type string `json:"type"`
			}
			if json.Unmarshal([]byte(msg.PayloadUTF8), &heartbeat) == nil && heartbeat.Type == "PING" {
				if err := writeCast(conn, castMessage{ProtocolVersion: 0, SourceID: "sender-0", DestinationID: "receiver-0", Namespace: heartbeatNS, PayloadUTF8: `{"type":"PONG"}`}); err != nil {
					return castWirePayload{}, err
				}
			}
			continue
		}
		if msg.SourceID != destination || msg.DestinationID != "sender-0" && msg.DestinationID != "*" {
			continue
		}
		if msg.Namespace == connectionNS {
			var event struct {
				Type string `json:"type"`
			}
			if json.Unmarshal([]byte(msg.PayloadUTF8), &event) == nil && event.Type == "CLOSE" {
				return castWirePayload{}, fmt.Errorf("Cast receiver closed the route")
			}
			continue
		}
		var result castWirePayload
		if msg.Namespace != namespace || json.Unmarshal([]byte(msg.PayloadUTF8), &result) != nil {
			continue
		}
		if result.RequestID != requestID {
			continue
		}
		if (namespace == receiverNS && result.Type != "RECEIVER_STATUS") || (namespace == mediaNS && result.Type != "MEDIA_STATUS") || len(result.Status) == 0 {
			return castWirePayload{}, fmt.Errorf("Cast receiver rejected the request")
		}
		return result, nil
	}
}

func (c *wireClient) Status(ctx context.Context) (ReceiverStatus, error) {
	result, err := c.request(ctx, receiverNS, castRequest{Type: "GET_STATUS"}, "receiver-0")
	if err != nil {
		return ReceiverStatus{}, err
	}
	status := receiverStatusFromPayload(result)
	if status.Application != "" && status.TransportID != "" {
		mediaResult, mediaErr := c.request(ctx, mediaNS, castRequest{Type: "GET_STATUS"}, status.TransportID)
		if mediaErr == nil {
			media := receiverStatusFromPayload(mediaResult)
			if media.PlayerState != "" {
				status.PlayerState = media.PlayerState
			}
			if media.MediaTitle != "" {
				status.MediaTitle = media.MediaTitle
			}
			if media.MediaArtist != "" {
				status.MediaArtist = media.MediaArtist
			}
		}
	}
	return status, nil
}

func (c *wireClient) SetVolume(ctx context.Context, value float64) error {
	_, err := c.request(ctx, receiverNS, castRequest{Type: "SET_VOLUME", Volume: &castVolumeSet{Level: &value}}, "receiver-0")
	return err
}

func (c *wireClient) SetMuted(ctx context.Context, muted bool) error {
	_, err := c.request(ctx, receiverNS, castRequest{Type: "SET_VOLUME", Volume: &castVolumeSet{Muted: &muted}}, "receiver-0")
	return err
}

func (c *wireClient) Launch(ctx context.Context, app string) error {
	_, err := c.request(ctx, receiverNS, castRequest{Type: "LAUNCH", AppID: app}, "receiver-0")
	return err
}

func (c *wireClient) Observe(ctx context.Context, sink Observer) (err error) {
	defer func() {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
	}()
	conn, err := c.connect(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	_ = conn.SetDeadline(time.Time{})
	if err := writeCast(conn, castMessage{ProtocolVersion: 0, SourceID: "sender-0", DestinationID: "receiver-0", Namespace: receiverNS, PayloadUTF8: `{"type":"GET_STATUS","requestId":1}`}); err != nil {
		return err
	}
	heartbeatInterval := c.heartbeatInterval
	if heartbeatInterval <= 0 {
		heartbeatInterval = 5 * time.Second
	}
	heartbeatTimeout := c.heartbeatTimeout
	if heartbeatTimeout <= 0 {
		heartbeatTimeout = defaultHeartbeatTimeout
	}
	var previous *ReceiverStatus
	lastPeerHeartbeat := time.Now()
	nextHeartbeat := time.Now().Add(heartbeatInterval)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		now := time.Now()
		if !now.Before(nextHeartbeat) {
			if err := writeCast(conn, castMessage{ProtocolVersion: 0, SourceID: "sender-0", DestinationID: "receiver-0", Namespace: heartbeatNS, PayloadUTF8: `{"type":"PING"}`}); err != nil {
				return err
			}
			nextHeartbeat = now.Add(heartbeatInterval)
		}
		readDeadline := now.Add(250 * time.Millisecond)
		if nextHeartbeat.Before(readDeadline) {
			readDeadline = nextHeartbeat
		}
		_ = conn.SetReadDeadline(readDeadline)
		msg, readErr := readCast(conn)
		if readErr != nil {
			if e, ok := readErr.(net.Error); ok && e.Timeout() {
				if time.Since(lastPeerHeartbeat) > heartbeatTimeout {
					return fmt.Errorf("Cast heartbeat timed out")
				}
				continue
			}
			return readErr
		}
		if msg.Namespace == heartbeatNS {
			var heartbeat struct {
				Type string `json:"type"`
			}
			if json.Unmarshal([]byte(msg.PayloadUTF8), &heartbeat) == nil {
				switch heartbeat.Type {
				case "PING":
					lastPeerHeartbeat = time.Now()
					if err := writeCast(conn, castMessage{ProtocolVersion: 0, SourceID: "sender-0", DestinationID: "receiver-0", Namespace: heartbeatNS, PayloadUTF8: `{"type":"PONG"}`}); err != nil {
						return err
					}
				case "PONG":
					// The observer sends PING frames as well as answering peer
					// PINGs. A receiver's PONG is proof that the long-lived
					// connection is healthy and must refresh the deadline.
					lastPeerHeartbeat = time.Now()
				}
			}
			continue
		}
		if msg.Namespace != receiverNS && msg.Namespace != mediaNS {
			continue
		}
		var payload castWirePayload
		if json.Unmarshal([]byte(msg.PayloadUTF8), &payload) != nil {
			continue
		}
		current := receiverStatusFromPayload(payload)
		if previous != nil {
			emitStatusDiff(*previous, current, sink)
		}
		previous = &current
	}
}
func (c *wireClient) Close() error { return nil }

var requestCounter uint64

func nextRequestID() uint64 { return atomic.AddUint64(&requestCounter, 1) }
func writeCast(w io.Writer, message castMessage) error {
	payload := marshalCastMessage(message)
	if len(payload) > frameLimit {
		return fmt.Errorf("Cast frame exceeds %d bytes", frameLimit)
	}
	var prefix [4]byte
	binary.BigEndian.PutUint32(prefix[:], uint32(len(payload)))
	if err := writeAll(w, prefix[:]); err != nil {
		return err
	}
	return writeAll(w, payload)
}

func writeAll(w io.Writer, payload []byte) error {
	for len(payload) > 0 {
		written, err := w.Write(payload)
		if err != nil {
			return err
		}
		if written == 0 {
			return io.ErrShortWrite
		}
		payload = payload[written:]
	}
	return nil
}

func readCast(r io.Reader) (castMessage, error) {
	var prefix [4]byte
	if _, err := io.ReadFull(r, prefix[:]); err != nil {
		return castMessage{}, err
	}
	length := binary.BigEndian.Uint32(prefix[:])
	if length > frameLimit {
		return castMessage{}, fmt.Errorf("Cast frame exceeds %d bytes", frameLimit)
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(r, payload); err != nil {
		return castMessage{}, err
	}
	return unmarshalCastMessage(payload)
}

func marshalCastMessage(message castMessage) []byte {
	payload := &wirev1.CastMessage{
		ProtocolVersion: int32(message.ProtocolVersion),
		SourceId:        message.SourceID,
		DestinationId:   message.DestinationID,
		Namespace:       message.Namespace,
	}
	if message.PayloadBinary != nil {
		payload.PayloadType = wirev1.CastMessage_BINARY
		payload.PayloadBinary = append([]byte(nil), message.PayloadBinary...)
	} else {
		payload.PayloadType = wirev1.CastMessage_STRING
		text := message.PayloadUTF8
		payload.PayloadUtf8 = &text
	}
	encoded, err := proto.Marshal(payload)
	if err != nil {
		return nil
	}
	return encoded
}

func unmarshalCastMessage(payload []byte) (castMessage, error) {
	var wire wirev1.CastMessage
	if err := proto.Unmarshal(payload, &wire); err != nil {
		return castMessage{}, err
	}
	return castMessage{
		ProtocolVersion: int(wire.GetProtocolVersion()),
		SourceID:        wire.GetSourceId(),
		DestinationID:   wire.GetDestinationId(),
		Namespace:       wire.GetNamespace(),
		PayloadUTF8:     wire.GetPayloadUtf8(),
		PayloadBinary:   wire.GetPayloadBinary(),
	}, nil
}

func receiverStatusFromPayload(payload castWirePayload) ReceiverStatus {
	status, mediaStatuses := decodeCastStatus(payload.Status)
	receiver := ReceiverStatus{}
	if len(status.Applications) > 0 {
		receiver.Application = status.Applications[0].AppID
		receiver.TransportID = status.Applications[0].TransportID
		if receiver.TransportID == "" {
			receiver.TransportID = status.Applications[0].SessionID
		}
	}
	if status.Volume != nil {
		receiver.VolumeControlType = status.Volume.ControlType
		if status.Volume.Level != nil {
			receiver.Volume = *status.Volume.Level
			receiver.VolumePresent = true
		}
		if status.Volume.Muted != nil {
			receiver.Muted = *status.Volume.Muted
			receiver.MutedPresent = true
		}
	}
	if payload.PlayerState != "" {
		receiver.PlayerState = payload.PlayerState
	}
	if status.PlayerState != "" {
		receiver.PlayerState = status.PlayerState
	}
	if len(mediaStatuses) > 0 {
		if mediaStatuses[0].PlayerState != "" {
			receiver.PlayerState = mediaStatuses[0].PlayerState
		}
		if mediaStatuses[0].Media != nil && mediaStatuses[0].Media.Metadata != nil {
			receiver.MediaTitle = mediaStatuses[0].Media.Metadata.Title
			receiver.MediaArtist = mediaStatuses[0].Media.Metadata.Artist
		}
	}
	if payload.MediaInformation != nil && payload.MediaInformation.Metadata != nil {
		receiver.MediaTitle = payload.MediaInformation.Metadata.Title
		receiver.MediaArtist = payload.MediaInformation.Metadata.Artist
	}
	return receiver
}

func decodeCastStatus(raw json.RawMessage) (castReceiverStatus, []castMediaStatus) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return castReceiverStatus{}, nil
	}
	if trimmed[0] == '[' {
		var statuses []castMediaStatus
		if json.Unmarshal(trimmed, &statuses) != nil {
			return castReceiverStatus{}, nil
		}
		return castReceiverStatus{}, statuses
	}
	var status castReceiverStatus
	if json.Unmarshal(trimmed, &status) != nil {
		return castReceiverStatus{}, nil
	}
	return status, nil
}

func emitStatusDiff(old, current ReceiverStatus, sink Observer) {
	if old.Volume != current.Volume {
		sink(strategy.StateChangeEvent{Transport: "google-cast", Attribute: "volume", OldValue: old.Volume, NewValue: current.Volume, CausationID: "", StateClass: strategy.StateBearing})
	}
	if old.Muted != current.Muted {
		sink(strategy.StateChangeEvent{Transport: "google-cast", Attribute: "muted", OldValue: old.Muted, NewValue: current.Muted, StateClass: strategy.StateBearing})
	}
	if old.Application != current.Application {
		sink(strategy.StateChangeEvent{Transport: "google-cast", Attribute: "application", OldValue: old.Application, NewValue: current.Application, StateClass: strategy.StateBearing})
	}
	if old.PlayerState != current.PlayerState {
		sink(strategy.StateChangeEvent{Transport: "google-cast", Attribute: "player_state", OldValue: old.PlayerState, NewValue: current.PlayerState, StateClass: strategy.StateBearing})
	}
}
