package androidadb

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func (a *Adapter) ResolveSemantic(ctx context.Context, target string) (strategy.SemanticResult, error) {
	tree, err := a.runner.Run(ctx, "adb", a.args("exec-out", "uiautomator", "dump", "/dev/stdout")...)
	if err != nil {
		return strategy.SemanticResult{}, err
	}
	values, err := findSemanticNode(tree, target)
	if err != nil {
		return strategy.SemanticResult{}, err
	}
	left, top, right, bottom, err := semanticBoundsRect(values, target)
	if err != nil {
		return strategy.SemanticResult{}, err
	}
	frame, err := a.Observe(ctx)
	if err != nil || frame.Width <= 0 || frame.Height <= 0 {
		if err == nil {
			err = fmt.Errorf("semantic resolution requires positive display dimensions")
		}
		return strategy.SemanticResult{}, err
	}
	return strategy.SemanticResult{
		Bounds:     []float64{float64(left) / float64(frame.Width), float64(top) / float64(frame.Height), float64(right) / float64(frame.Width), float64(bottom) / float64(frame.Height)},
		Confidence: 1,
	}, nil
}

// ResolveSemanticSnapshot maps one exact accessibility snapshot to device
// bounds. Agent and flow callers can pass a fresh streamed snapshot here to
// avoid taking another UIAutomator dump and screenshot at the actuation edge.
func (a *Adapter) ResolveSemanticSnapshot(_ context.Context, target string, snapshot strategy.SemanticSnapshot) ([4]int, error) {
	if strings.TrimSpace(target) == "" {
		return [4]int{}, fmt.Errorf("accessibility target is required")
	}
	if snapshot.Truncated || len(snapshot.Elements) == 0 {
		return [4]int{}, fmt.Errorf("semantic snapshot is empty or truncated")
	}
	var matched *strategy.SemanticElement
	for i := range snapshot.Elements {
		element := &snapshot.Elements[i]
		values := map[string]string{"resource-id": element.ResourceID, "text": element.Text, "content-desc": element.Description}
		if !semanticValueMatches(values, target) {
			continue
		}
		if matched != nil {
			return [4]int{}, fmt.Errorf("accessibility target %q is ambiguous in the semantic snapshot", target)
		}
		matched = element
	}
	if matched == nil {
		return [4]int{}, fmt.Errorf("accessibility target %q was not found in the semantic snapshot", target)
	}
	bounds := matched.Bounds
	if bounds[0] < 0 || bounds[1] < 0 || bounds[2] <= bounds[0] || bounds[3] <= bounds[1] {
		return [4]int{}, fmt.Errorf("accessibility target %q has invalid bounds", target)
	}
	return bounds, nil
}

var boundsPattern = regexp.MustCompile(`^\[(\d+),(\d+)\]\[(\d+),(\d+)\]$`)

const maxSemanticSnapshotNodes = 200

const maxSemanticLabelRunes = 160

const maxSemanticChannelAge = 500 * time.Millisecond

// parseSemanticSnapshot returns a compact, bounded view without retaining raw
// accessibility XML. Editable values and password descriptions are omitted.
func parseSemanticSnapshot(tree []byte) (strategy.SemanticSnapshot, error) {
	result := strategy.SemanticSnapshot{Elements: []strategy.SemanticElement{}, Source: "uiautomator_dump"}
	label := func(value string) string {
		runes := []rune(strings.TrimSpace(value))
		if len(runes) > maxSemanticLabelRunes {
			result.Truncated = true
			runes = runes[:maxSemanticLabelRunes]
		}
		return string(runes)
	}
	optionalBool := func(value string) *bool {
		switch value {
		case "true":
			v := true
			return &v
		case "false":
			v := false
			return &v
		default:
			return nil
		}
	}
	decoder := xml.NewDecoder(bytes.NewReader(tree))
	depth, root := 0, false
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return result, fmt.Errorf("parse accessibility hierarchy: %w", err)
		}
		switch element := token.(type) {
		case xml.StartElement:
			if depth == 0 {
				if root || element.Name.Local != "hierarchy" {
					return result, errors.New("accessibility hierarchy root unavailable")
				}
				root = true
			}
			depth++
			if element.Name.Local != "node" {
				continue
			}
			attrs := make(map[string]string, len(element.Attr))
			for _, attr := range element.Attr {
				attrs[attr.Name.Local] = attr.Value
			}
			x0, y0, x1, y1, err := semanticBoundsRect(attrs, "node")
			if err != nil || x1 <= x0 || y1 <= y0 {
				continue
			}
			editable := attrs["password"] == "true" || attrs["editable"] == "true" || strings.HasSuffix(attrs["class"], ".EditText")
			node := strategy.SemanticElement{ResourceID: label(attrs["resource-id"]), Class: label(attrs["class"]), Bounds: [4]int{x0, y0, x1, y1}, Clickable: attrs["clickable"] == "true", Focusable: attrs["focusable"] == "true", Focused: attrs["focused"] == "true", Scrollable: attrs["scrollable"] == "true", Enabled: attrs["enabled"] == "true", Editable: editable}
			node.Selected = optionalBool(attrs["selected"])
			if attrs["checkable"] == "true" {
				node.Checked = optionalBool(attrs["checked"])
			}
			if editable {
				node.TextRedacted = attrs["text"] != "" || attrs["content-desc"] != ""
			} else {
				node.Text, node.Description = label(attrs["text"]), label(attrs["content-desc"])
			}
			if node.ResourceID == "" && node.Text == "" && node.Description == "" && !node.Clickable && !node.Focusable && !node.Scrollable && !node.Editable {
				continue
			}
			if len(result.Elements) >= maxSemanticSnapshotNodes {
				result.Truncated = true
				continue
			}
			result.Elements = append(result.Elements, node)
		case xml.EndElement:
			depth--
		}
	}
	if !root || depth != 0 {
		return result, errors.New("accessibility hierarchy is unavailable or incomplete")
	}
	result.ObservedAt = time.Now().UTC()
	return result, nil
}

func (a *Adapter) ObserveSemantics(ctx context.Context) (strategy.SemanticSnapshot, error) {
	return a.observeSemantics(ctx, false)
}

// ObserveSemanticsFresh asks the persistent on-device channel to sample the
// current tree after this call began. It is for post-action verification, where
// a recently cached pre-action tree is not sufficient evidence. A bounded
// UIAutomator dump remains the fallback when the channel cannot answer.
func (a *Adapter) ObserveSemanticsFresh(ctx context.Context) (strategy.SemanticSnapshot, error) {
	return a.observeSemantics(ctx, true)
}

func (a *Adapter) observeSemantics(ctx context.Context, requireFreshSample bool) (strategy.SemanticSnapshot, error) {
	snapshot, channelErr := a.observeSemanticChannel(ctx, requireFreshSample)
	if channelErr == nil && len(snapshot.Elements) > 0 && snapshot.FreshnessMS <= maxSemanticChannelAge.Milliseconds() {
		return snapshot, nil
	}
	bounded, ok := a.runner.(boundedRunner)
	if !ok {
		if channelErr != nil {
			return strategy.SemanticSnapshot{}, fmt.Errorf("semantic channel unavailable and bounded accessibility observation is unavailable: %w", channelErr)
		}
		return strategy.SemanticSnapshot{}, errors.New("semantic channel returned no usable snapshot and bounded accessibility observation is unavailable")
	}
	data, err := bounded.RunBounded(ctx, "adb", 2*1024*1024, a.semanticDumpArgs()...)
	if err != nil {
		return strategy.SemanticSnapshot{}, fmt.Errorf("capture accessibility hierarchy: %w", err)
	}
	parsed, err := parseSemanticSnapshot(data)
	if err == nil && a.compressedSemanticDump {
		parsed.Source = "uiautomator_dump_compressed"
	}
	return parsed, err
}

func (a *Adapter) semanticDumpArgs() []string {
	args := []string{"exec-out", "uiautomator", "dump"}
	if a.compressedSemanticDump {
		args = append(args, "--compressed")
	}
	return a.args(append(args, "/dev/stdout")...)
}

// observeSemanticChannel subscribes to one event stream during active agent
// turns. Changes arrive asynchronously over a persistent connection; a stale
// snapshot asks the device service for one current tree. Idle streams close
// after a short grace period so the service does not observe the screen when
// Device Control has no active observer.
func (a *Adapter) observeSemanticChannel(ctx context.Context, requireFreshSample bool) (strategy.SemanticSnapshot, error) {
	a.semanticChannel.observeMu.Lock()
	defer a.semanticChannel.observeMu.Unlock()
	stream, port, err := a.activeSemanticStream(ctx)
	if err != nil {
		return strategy.SemanticSnapshot{}, err
	}
	requestID := int64(0)
	if snapshot, ok := stream.latest(); ok && !requireFreshSample {
		if snapshot.FreshnessMS <= maxSemanticChannelAge.Milliseconds() {
			a.touchSemanticStream(stream)
			return snapshot, nil
		}
		drainSemanticUpdates(stream.updates)
		var err error
		requestID, err = stream.requestSnapshot(ctx)
		if err != nil {
			a.discardSemanticStream(stream)
			a.invalidateSemanticForward(port)
			return strategy.SemanticSnapshot{}, err
		}
	} else if requireFreshSample {
		var err error
		requestID, err = stream.requestSnapshot(ctx)
		if err != nil {
			a.discardSemanticStream(stream)
			a.invalidateSemanticForward(port)
			return strategy.SemanticSnapshot{}, err
		}
	}
	a.touchSemanticStream(stream)
	deadline := time.NewTimer(350 * time.Millisecond)
	defer deadline.Stop()
	for {
		select {
		case <-stream.updates:
			snapshot, fresh := stream.latest()
			if fresh && snapshot.FreshnessMS <= maxSemanticChannelAge.Milliseconds() && (requestID == 0 || stream.snapshotRequestSatisfied(requestID)) {
				return snapshot, nil
			}
			if requestID == 0 {
				var err error
				requestID, err = stream.requestSnapshot(ctx)
				if err != nil {
					a.discardSemanticStream(stream)
					a.invalidateSemanticForward(port)
					return strategy.SemanticSnapshot{}, err
				}
			}
		case err := <-stream.failures:
			a.discardSemanticStream(stream)
			a.invalidateSemanticForward(port)
			return strategy.SemanticSnapshot{}, err
		case <-stream.closed:
			a.discardSemanticStream(stream)
			a.invalidateSemanticForward(port)
			return strategy.SemanticSnapshot{}, errors.New("semantic event channel closed")
		case <-deadline.C:
			a.discardSemanticStream(stream)
			// A registered forward with no current snapshot is a stale or
			// unavailable channel. Remove it and back off before trying again;
			// otherwise every fallback observation pays the full channel wait.
			a.invalidateSemanticForward(port)
			return strategy.SemanticSnapshot{}, errors.New("semantic event channel did not deliver a fresh snapshot")
		case <-ctx.Done():
			a.touchSemanticStream(stream)
			return strategy.SemanticSnapshot{}, ctx.Err()
		}
	}
}

type semanticEventStream struct {
	conn             net.Conn
	port             string
	updates          chan strategy.SemanticSnapshot
	failures         chan error
	closed           chan struct{}
	closeOnce        sync.Once
	writeMu          sync.Mutex
	latestMu         sync.Mutex
	latestSnapshot   strategy.SemanticSnapshot
	latestReceived   time.Time
	lastChangeID     int64
	lastRequestID    int64
	nextRequestID    int64
	pendingRequestID int64
}

func newSemanticEventStream(conn net.Conn, port string) *semanticEventStream {
	stream := &semanticEventStream{conn: conn, port: port, updates: make(chan strategy.SemanticSnapshot, 1), failures: make(chan error, 1), closed: make(chan struct{})}
	go stream.readLoop()
	return stream
}

func (s *semanticEventStream) readLoop() {
	defer close(s.closed)
	reader := bufio.NewReaderSize(s.conn, 64*1024)
	for {
		line, err := readSemanticLine(reader, 2*1024*1024)
		if err != nil {
			select {
			case s.failures <- err:
			default:
			}
			return
		}
		changeID, requestID, err := decodeSemanticEventSequence(line)
		if err != nil {
			select {
			case s.failures <- err:
			default:
			}
			return
		}
		s.latestMu.Lock()
		// The device service repeats its latest tree when Android reports an
		// unchanged screen. Do not let a duplicate (or delayed older) message
		// renew the local freshness clock or replace newer semantics.
		if changeID <= s.lastChangeID && (requestID == 0 || requestID != s.pendingRequestID) {
			s.latestMu.Unlock()
			if !json.Valid(line) {
				select {
				case s.failures <- errors.New("semantic event channel returned malformed duplicate JSON"):
				default:
				}
				return
			}
			continue
		}
		s.latestMu.Unlock()
		snapshot, decodedChangeID, decodedRequestID, err := decodeSemanticEvent(line)
		if err != nil {
			select {
			case s.failures <- err:
			default:
			}
			return
		}
		if decodedChangeID != changeID {
			select {
			case s.failures <- errors.New("semantic event sequence changed while decoding"):
			default:
			}
			return
		}
		if decodedRequestID != requestID {
			select {
			case s.failures <- errors.New("semantic event request correlation changed while decoding"):
			default:
			}
			return
		}
		s.latestMu.Lock()
		if changeID <= s.lastChangeID && (requestID == 0 || requestID != s.pendingRequestID) {
			s.latestMu.Unlock()
			continue
		}
		if changeID > s.lastChangeID {
			s.lastChangeID = changeID
		}
		if decodedRequestID != 0 && decodedRequestID == s.pendingRequestID {
			s.lastRequestID = decodedRequestID
			s.pendingRequestID = 0
		}
		s.latestSnapshot, s.latestReceived = snapshot, time.Now()
		s.latestMu.Unlock()
		select {
		case s.updates <- snapshot:
		default:
			select {
			case <-s.updates:
			default:
			}
			select {
			case s.updates <- snapshot:
			default:
			}
		}
	}
}

func decodeSemanticEventSequence(line []byte) (int64, int64, error) {
	// SemanticAccessibilityService constructs snapshots with these first two
	// fields in this order. This allocation-free common path lets duplicate
	// trees be discarded before decoding their Elements array; valid payloads
	// from a producer with different field ordering use the compatibility path.
	const prefix = `{"kind":"semantic_snapshot","change_id":`
	trimmed := bytes.TrimSpace(line)
	if bytes.HasPrefix(trimmed, []byte(prefix)) {
		rest := trimmed[len(prefix):]
		end := bytes.IndexByte(rest, ',')
		if end > 0 {
			id, ok := parsePositiveSequence(rest[:end])
			if ok {
				const requestMarker = `"request_id":`
				if marker := bytes.Index(trimmed, []byte(requestMarker)); marker >= 0 {
					raw := trimmed[marker+len(requestMarker):]
					finish := bytes.IndexAny(raw, ",}")
					if finish < 0 {
						return 0, 0, errors.New("semantic event request correlation is malformed")
					}
					requestID, valid := parsePositiveSequence(raw[:finish])
					if !valid {
						return 0, 0, errors.New("semantic event request correlation is invalid")
					}
					return id, requestID, nil
				}
				return id, 0, nil
			}
		}
	}
	var header struct {
		Kind      string `json:"kind"`
		ChangeID  int64  `json:"change_id"`
		RequestID int64  `json:"request_id"`
	}
	if err := json.Unmarshal(line, &header); err != nil {
		return 0, 0, fmt.Errorf("decode semantic event sequence: %w", err)
	}
	if header.Kind != "semantic_snapshot" || header.ChangeID < 1 {
		return 0, 0, errors.New("semantic event channel returned an invalid sequence")
	}
	return header.ChangeID, header.RequestID, nil
}

func parsePositiveSequence(raw []byte) (int64, bool) {
	if len(raw) == 0 {
		return 0, false
	}
	var value int64
	const maxInt64 = int64(^uint64(0) >> 1)
	for _, char := range raw {
		if char < '0' || char > '9' {
			return 0, false
		}
		digit := int64(char - '0')
		if value > (maxInt64-digit)/10 {
			return 0, false
		}
		value = value*10 + digit
	}
	return value, value > 0
}

func readSemanticLine(reader *bufio.Reader, limit int) ([]byte, error) {
	line := make([]byte, 0, 4096)
	for {
		part, err := reader.ReadSlice('\n')
		line = append(line, part...)
		if len(line) > limit {
			return nil, errors.New("semantic event channel payload exceeded 2 MiB")
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if err != nil {
			return nil, err
		}
		return line, nil
	}
}

func drainSemanticUpdates(updates <-chan strategy.SemanticSnapshot) {
	for {
		select {
		case <-updates:
		default:
			return
		}
	}
}

func decodeSemanticEvent(line []byte) (strategy.SemanticSnapshot, int64, int64, error) {
	var wire struct {
		Kind        string                     `json:"kind"`
		ChangeID    int64                      `json:"change_id"`
		Elements    []strategy.SemanticElement `json:"elements"`
		Truncated   bool                       `json:"truncated"`
		FreshnessMS int64                      `json:"freshness_ms"`
		RequestID   int64                      `json:"request_id"`
	}
	if err := json.Unmarshal(line, &wire); err != nil {
		return strategy.SemanticSnapshot{}, 0, 0, fmt.Errorf("decode semantic event channel: %w", err)
	}
	if wire.Kind != "semantic_snapshot" || wire.ChangeID < 1 || len(wire.Elements) > maxSemanticSnapshotNodes || wire.FreshnessMS < 0 {
		return strategy.SemanticSnapshot{}, 0, 0, errors.New("semantic event channel returned an invalid snapshot")
	}
	truncated := wire.Truncated
	for i := range wire.Elements {
		element := &wire.Elements[i]
		class := strings.TrimSpace(strings.ToLower(element.Class))
		private := element.Editable || element.TextRedacted || strings.HasSuffix(class, ".edittext") || class == "edittext"
		if private {
			if element.Text != "" || element.Description != "" {
				element.TextRedacted = true
			}
			element.Text, element.Description = "", ""
			continue
		}
		for _, value := range []*string{&element.Text, &element.Description} {
			runes := []rune(*value)
			if len(runes) > maxSemanticLabelRunes {
				*value = string(runes[:maxSemanticLabelRunes])
				truncated = true
			}
		}
	}
	return strategy.SemanticSnapshot{Elements: wire.Elements, Truncated: truncated, ObservedAt: time.Now().UTC(), Source: "accessibility_event_channel", FreshnessMS: wire.FreshnessMS}, wire.ChangeID, wire.RequestID, nil
}

func (s *semanticEventStream) latest() (strategy.SemanticSnapshot, bool) {
	s.latestMu.Lock()
	defer s.latestMu.Unlock()
	if s.latestReceived.IsZero() {
		return strategy.SemanticSnapshot{}, false
	}
	snapshot := s.latestSnapshot
	snapshot.FreshnessMS += time.Since(s.latestReceived).Milliseconds()
	return snapshot, true
}

func (s *semanticEventStream) requestSnapshot(ctx context.Context) (int64, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.latestMu.Lock()
	s.nextRequestID++
	if s.nextRequestID < 1 {
		s.nextRequestID = 1
	}
	requestID := s.nextRequestID
	s.pendingRequestID = requestID
	s.latestMu.Unlock()
	if deadline, ok := ctx.Deadline(); ok {
		_ = s.conn.SetWriteDeadline(deadline)
	} else {
		_ = s.conn.SetWriteDeadline(time.Time{})
	}
	defer s.conn.SetWriteDeadline(time.Time{})
	_, err := fmt.Fprintf(s.conn, "snapshot %d\n", requestID)
	return requestID, err
}

func (s *semanticEventStream) snapshotRequestSatisfied(requestID int64) bool {
	s.latestMu.Lock()
	defer s.latestMu.Unlock()
	return requestID > 0 && s.lastRequestID == requestID
}

func (s *semanticEventStream) close() {
	s.closeOnce.Do(func() { _ = s.conn.Close() })
}

func (a *Adapter) activeSemanticStream(ctx context.Context) (*semanticEventStream, string, error) {
	a.semanticChannel.streamMu.Lock()
	stream := a.semanticChannel.stream
	if stream != nil {
		select {
		case <-stream.closed:
			a.semanticChannel.stream = nil
			stream = nil
		default:
		}
	}
	a.semanticChannel.streamMu.Unlock()
	if stream != nil {
		return stream, stream.port, nil
	}
	port, err := a.semanticForward(ctx)
	if err != nil {
		return nil, "", err
	}
	dialer := net.Dialer{Timeout: 250 * time.Millisecond}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		a.invalidateSemanticForward(port)
		return nil, port, err
	}
	stream = newSemanticEventStream(conn, port)
	a.semanticChannel.streamMu.Lock()
	if a.semanticChannel.stream == nil {
		a.semanticChannel.stream = stream
	} else {
		existing := a.semanticChannel.stream
		stream.close()
		stream = existing
	}
	a.semanticChannel.streamUsed = time.Now()
	a.semanticChannel.streamMu.Unlock()
	go a.expireSemanticStream(stream)
	return stream, port, nil
}

func (a *Adapter) touchSemanticStream(stream *semanticEventStream) {
	a.semanticChannel.streamMu.Lock()
	if a.semanticChannel.stream == stream {
		a.semanticChannel.streamUsed = time.Now()
	}
	a.semanticChannel.streamMu.Unlock()
}

func (a *Adapter) discardSemanticStream(stream *semanticEventStream) {
	a.semanticChannel.streamMu.Lock()
	if a.semanticChannel.stream == stream {
		a.semanticChannel.stream = nil
	}
	a.semanticChannel.streamMu.Unlock()
	stream.close()
}

func (a *Adapter) expireSemanticStream(stream *semanticEventStream) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-stream.closed:
			return
		case <-ticker.C:
			a.semanticChannel.streamMu.Lock()
			idle := a.semanticChannel.stream == stream && time.Since(a.semanticChannel.streamUsed) >= 5*time.Second
			if idle {
				a.semanticChannel.stream = nil
			}
			a.semanticChannel.streamMu.Unlock()
			if idle {
				stream.close()
				return
			}
		}
	}
}

func (a *Adapter) semanticForward(ctx context.Context) (string, error) {
	a.semanticChannel.forwardMu.Lock()
	defer a.semanticChannel.forwardMu.Unlock()
	if a.semanticChannel.forwardPort != "" {
		return a.semanticChannel.forwardPort, nil
	}
	if time.Now().Before(a.semanticChannel.retryAfter) {
		return "", errors.New("semantic channel forwarding is in retry backoff")
	}
	output, err := a.runner.Run(ctx, "adb", a.args("forward", "tcp:0", "localabstract:device-control-semantic-v1")...)
	if err != nil {
		a.semanticChannel.retryAfter = time.Now().Add(5 * time.Second)
		return "", fmt.Errorf("forward the local semantic event channel: %w", err)
	}
	value := strings.TrimSpace(string(output))
	if strings.HasPrefix(value, "tcp:") {
		value = strings.TrimPrefix(value, "tcp:")
	}
	port, err := strconv.Atoi(value)
	if err != nil || port < 1 || port > 65535 {
		a.semanticChannel.retryAfter = time.Now().Add(5 * time.Second)
		return "", fmt.Errorf("ADB returned an invalid semantic channel port")
	}
	a.semanticChannel.forwardPort = strconv.Itoa(port)
	a.semanticChannel.forwardRemoveArgs = a.args("forward", "--remove", "tcp:"+a.semanticChannel.forwardPort)
	return a.semanticChannel.forwardPort, nil
}

func (a *Adapter) invalidateSemanticForward(port string) {
	a.semanticChannel.forwardMu.Lock()
	if a.semanticChannel.forwardPort != port {
		a.semanticChannel.forwardMu.Unlock()
		return
	}
	a.semanticChannel.forwardPort = ""
	a.semanticChannel.retryAfter = time.Now().Add(5 * time.Second)
	removeArgs := append([]string(nil), a.semanticChannel.forwardRemoveArgs...)
	a.semanticChannel.forwardRemoveArgs = nil
	a.semanticChannel.forwardMu.Unlock()
	cleanupCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if len(removeArgs) == 0 {
		removeArgs = a.args("forward", "--remove", "tcp:"+port)
	}
	_, _ = a.runner.Run(cleanupCtx, "adb", removeArgs...)
}

// CloseSemanticChannel closes all host ADB forwards owned by this adapter's
// identity registry. Device Control calls it during lifecycle cleanup; it
// does not disable the on-device AccessibilityService.
func (a *Adapter) CloseSemanticChannel(ctx context.Context) error {
	states := []*semanticChannelState{}
	if a.semanticChannels != nil {
		states = a.semanticChannels.allStates()
	}
	if a.semanticChannel != nil {
		found := false
		for _, state := range states {
			if state == a.semanticChannel {
				found = true
				break
			}
		}
		if !found {
			states = append(states, a.semanticChannel)
		}
	}
	var failures []error
	for _, state := range states {
		if err := a.closeSemanticChannelState(ctx, state); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func (a *Adapter) closeSemanticChannelState(ctx context.Context, state *semanticChannelState) error {
	if state == nil {
		return nil
	}
	state.streamMu.Lock()
	stream := state.stream
	state.stream = nil
	state.streamMu.Unlock()
	if stream != nil {
		stream.close()
	}
	state.forwardMu.Lock()
	port := state.forwardPort
	removeArgs := append([]string(nil), state.forwardRemoveArgs...)
	state.forwardPort = ""
	state.forwardRemoveArgs = nil
	state.retryAfter = time.Time{}
	state.forwardMu.Unlock()
	if port == "" {
		return nil
	}
	if len(removeArgs) == 0 {
		removeArgs = a.args("forward", "--remove", "tcp:"+port)
	}
	_, err := a.runner.Run(ctx, "adb", removeArgs...)
	if err != nil {
		return fmt.Errorf("remove local semantic-channel forward tcp:%s: %w", port, err)
	}
	return nil
}

// findSemanticNode resolves a stable Android accessibility identifier. The XML
// is device-owned input; only matched attributes and numeric bounds are used.
func findSemanticNode(tree []byte, target string) (map[string]string, error) {
	if strings.TrimSpace(target) == "" {
		return nil, fmt.Errorf("accessibility target is required")
	}
	decoder := xml.NewDecoder(bytes.NewReader(tree))
	var match map[string]string
	for {
		token, err := decoder.Token()
		if err != nil {
			if err == io.EOF {
				break
			}
			return nil, fmt.Errorf("parse accessibility hierarchy: %w", err)
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "node" {
			continue
		}
		values := make(map[string]string, len(start.Attr))
		for _, attr := range start.Attr {
			values[attr.Name.Local] = attr.Value
		}
		if !semanticValueMatches(values, target) {
			continue
		}
		if match != nil {
			return nil, fmt.Errorf("accessibility target %q is ambiguous in the view hierarchy", target)
		}
		match = values
	}
	if match != nil {
		return match, nil
	}
	return nil, fmt.Errorf("accessibility target %q was not found in the view hierarchy", target)
}

func semanticBounds(values map[string]string, target string) (int, int, error) {
	x0, y0, x1, y1, err := semanticBoundsRect(values, target)
	if err != nil {
		return 0, 0, err
	}
	return (x0 + x1) / 2, (y0 + y1) / 2, nil
}

func semanticBoundsRect(values map[string]string, target string) (int, int, int, int, error) {
	match := boundsPattern.FindStringSubmatch(values["bounds"])
	if len(match) != 5 {
		return 0, 0, 0, 0, fmt.Errorf("accessibility target %q has invalid bounds", target)
	}
	x0, _ := strconv.Atoi(match[1])
	y0, _ := strconv.Atoi(match[2])
	x1, _ := strconv.Atoi(match[3])
	y1, _ := strconv.Atoi(match[4])
	return x0, y0, x1, y1, nil
}

func semanticValueMatches(values map[string]string, target string) bool {
	for _, key := range []string{"resource-id", "text", "content-desc", "hint-text"} {
		value := values[key]
		if value == target || strings.HasSuffix(value, "/"+target) || strings.HasSuffix(value, ":"+target) {
			return true
		}
	}
	return false
}
