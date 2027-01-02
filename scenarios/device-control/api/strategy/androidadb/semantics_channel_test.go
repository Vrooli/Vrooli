package androidadb

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func attachSemanticTestStream(t *testing.T, adapter *Adapter, snapshot strategy.SemanticSnapshot, received time.Time) (net.Conn, *semanticEventStream) {
	t.Helper()
	deviceSide, hostSide := net.Pipe()
	stream := newSemanticEventStream(hostSide, "43210")
	stream.latestMu.Lock()
	stream.latestSnapshot = snapshot
	stream.latestReceived = received
	stream.latestMu.Unlock()
	adapter.semanticChannel.stream = stream
	adapter.semanticChannel.forwardPort = "43210"
	t.Cleanup(func() {
		stream.close()
		_ = deviceSide.Close()
	})
	return deviceSide, stream
}

func TestSemanticChannelStateIsSharedByScopesForOneVerifiedDevice(t *testing.T) {
	base := NewWithRunner(&scriptedRunner{}, "serial-1")
	first := base.ForDevice("serial-1").(*Adapter)
	second := base.ForDevice("serial-1").(*Adapter)
	other := base.ForDevice("serial-2").(*Adapter)
	restoredWireless := base.RestoreWireless("192.0.2.20:5555").(*Adapter)

	require.Same(t, first.semanticChannel, second.semanticChannel, "short-lived operation scopes for the same verified serial must reuse the persistent stream")
	require.Same(t, first.semanticChannel, restoredWireless.semanticChannel, "transport scopes for one hardware serial must retain the same semantic channel")
	require.NotSame(t, first.semanticChannel, other.semanticChannel, "a different device must never inherit another device's stream or cache")
}

func TestCloseSemanticChannelReleasesEveryIdentityWithItsOriginalSelector(t *testing.T) {
	runner := &scriptedRunner{}
	base := NewWithRunner(runner, "")
	first := base.ForDevice("serial-1").(*Adapter)
	second := base.ForDevice("serial-2").(*Adapter)
	first.semanticChannel.forwardPort = "41001"
	first.semanticChannel.forwardRemoveArgs = first.args("forward", "--remove", "tcp:41001")
	second.semanticChannel.forwardPort = "41002"
	second.semanticChannel.forwardRemoveArgs = second.args("forward", "--remove", "tcp:41002")

	require.NoError(t, base.CloseSemanticChannel(context.Background()))
	require.Equal(t, 1, countCalls(runner, "adb -s serial-1 forward --remove tcp:41001"))
	require.Equal(t, 1, countCalls(runner, "adb -s serial-2 forward --remove tcp:41002"))
}

func TestObserveSemanticsFreshRequiresCorrelatedPostRequestSample(t *testing.T) {
	adapter := NewWithRunner(&scriptedRunner{}, "serial-1")
	deviceSide, stream := attachSemanticTestStream(t, adapter, strategy.SemanticSnapshot{
		Elements: []strategy.SemanticElement{{Text: "Before action", Clickable: true, Enabled: true}},
	}, time.Now())
	defer deviceSide.Close()
	stream.latestMu.Lock()
	stream.lastChangeID = 1
	stream.latestMu.Unlock()
	request := make(chan int64, 1)
	go func() {
		line, err := bufio.NewReader(deviceSide).ReadString('\n')
		if err != nil {
			return
		}
		fields := strings.Fields(line)
		if len(fields) != 2 || fields[0] != "snapshot" {
			return
		}
		id, parseErr := strconv.ParseInt(fields[1], 10, 64)
		if parseErr != nil {
			return
		}
		request <- id
		// A duplicate without the request correlation must not satisfy the
		// post-action barrier or renew the host receipt time.
		_, _ = deviceSide.Write([]byte(`{"kind":"semantic_snapshot","change_id":1,"elements":[{"text":"Before action"}],"freshness_ms":0}` + "\n"))
		_, _ = deviceSide.Write([]byte(`{"kind":"semantic_snapshot","change_id":1,"request_id":99,"elements":[{"text":"Wrong request"}],"freshness_ms":0}` + "\n"))
		time.Sleep(20 * time.Millisecond)
		_, _ = deviceSide.Write([]byte(fmt.Sprintf(`{"kind":"semantic_snapshot","change_id":1,"request_id":%d,"elements":[{"text":"After action"}],"freshness_ms":0}`+"\n", id)))
	}()

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	snapshot, err := adapter.ObserveSemanticsFresh(ctx)
	require.NoError(t, err)
	require.Equal(t, "After action", snapshot.Elements[0].Text)
	require.Equal(t, "accessibility_event_channel", snapshot.Source)
	var requestID int64
	select {
	case requestID = <-request:
	case <-ctx.Done():
		t.Fatal("fresh semantic request was not issued")
	}
	require.True(t, stream.snapshotRequestSatisfied(requestID))
}

func TestObserveSemanticsUsesPersistentFreshChannelWithoutDump(t *testing.T) {
	runner := &scriptedRunner{}
	adapter := NewWithRunner(runner, "serial-1")
	deviceSide, stream := attachSemanticTestStream(t, adapter, strategy.SemanticSnapshot{
		Elements: []strategy.SemanticElement{{Text: "Settings", Clickable: true, Enabled: true}}, Source: "accessibility_event_channel",
	}, time.Now())
	defer deviceSide.Close()

	initial, err := adapter.ObserveSemantics(context.Background())
	require.NoError(t, err)
	require.Equal(t, "accessibility_event_channel", initial.Source)
	require.Equal(t, "Settings", initial.Elements[0].Text)

	_, err = deviceSide.Write([]byte("{\"kind\":\"semantic_snapshot\",\"change_id\":1,\"elements\":[{\"text\":\"Fresh Settings page\",\"bounds\":[0,0,40,40],\"clickable\":true,\"enabled\":true}],\"freshness_ms\":0}\n"))
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		snapshot, ok := stream.latest()
		return ok && len(snapshot.Elements) == 1 && snapshot.Elements[0].Text == "Fresh Settings page"
	}, time.Second, time.Millisecond, "the persistent stream should publish the post-action screen update")
	updated, err := adapter.ObserveSemantics(context.Background())
	require.NoError(t, err)
	require.Equal(t, "accessibility_event_channel", updated.Source)
	require.Equal(t, "Fresh Settings page", updated.Elements[0].Text)
	require.Empty(t, runner.calls, "fresh persistent semantics should avoid forwarding setup and per-step UIAutomator dumps")
}

func TestObserveSemanticsRequestsFreshSnapshotFromStalePersistentChannel(t *testing.T) {
	runner := &scriptedRunner{}
	adapter := NewWithRunner(runner, "serial-1")
	deviceSide, _ := attachSemanticTestStream(t, adapter, strategy.SemanticSnapshot{
		Elements: []strategy.SemanticElement{{Text: "Old screen", Clickable: true, Enabled: true}},
	}, time.Now().Add(-time.Second))
	response := make(chan error, 1)
	go func() {
		line, err := bufio.NewReader(deviceSide).ReadString('\n')
		if err != nil {
			response <- err
			return
		}
		fields := strings.Fields(line)
		if len(fields) != 2 || fields[0] != "snapshot" {
			response <- &unexpectedSnapshotRequest{line: line}
			return
		}
		_, err = deviceSide.Write([]byte(fmt.Sprintf("{\"kind\":\"semantic_snapshot\",\"change_id\":1,\"request_id\":%s,\"elements\":[{\"text\":\"Fresh screen\",\"bounds\":[0,0,10,10],\"clickable\":true,\"enabled\":true}],\"freshness_ms\":0}\n", fields[1])))
		response <- err
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	snapshot, err := adapter.ObserveSemantics(ctx)
	require.NoError(t, err)
	require.Equal(t, "accessibility_event_channel", snapshot.Source)
	require.Equal(t, "Fresh screen", snapshot.Elements[0].Text)
	select {
	case err := <-response:
		require.NoError(t, err)
	case <-ctx.Done():
		t.Fatal("persistent semantic service did not answer the freshness request")
	}
	require.Empty(t, runner.calls, "freshening a live event stream should not fall back to UIAutomator")
}

func TestObserveSemanticsFallsBackToDumpAndBacksOffBrokenChannel(t *testing.T) {
	const forward = "adb -s serial-1 forward tcp:0 localabstract:device-control-semantic-v1"
	const dump = "adb -s serial-1 exec-out uiautomator dump /dev/stdout"
	runner := &boundedSemanticTestRunner{scriptedRunner: &scriptedRunner{
		responses: map[string][]byte{forward: []byte("ADB: unable to forward"), dump: []byte(`<hierarchy><node text="Settings" class="android.widget.Button" bounds="[0,0][40,40]" clickable="true" enabled="true"/></hierarchy>`)},
		errors:    map[string]error{forward: errors.New("service is unavailable")},
	}}
	adapter := NewWithRunner(runner, "serial-1")
	for i := 0; i < 2; i++ {
		snapshot, err := adapter.ObserveSemantics(context.Background())
		require.NoError(t, err)
		require.Equal(t, "uiautomator_dump", snapshot.Source)
		require.Equal(t, "Settings", snapshot.Elements[0].Text)
	}
	require.Equal(t, 1, countCalls(runner.scriptedRunner, forward), "a failed channel forward should back off instead of retrying on every observation")
	require.Equal(t, 2, countCalls(runner.scriptedRunner, dump), "the current bounded UIAutomator fallback should stay available")
}

func TestDecodeSemanticEventRedactsEditableContentAndBoundsLabels(t *testing.T) {
	event, err := json.Marshal(map[string]any{
		"kind":         "semantic_snapshot",
		"change_id":    1,
		"freshness_ms": 0,
		"elements": []strategy.SemanticElement{
			{Class: "android.widget.EditText", Text: "typed secret", Description: "private hint", Editable: true},
			{Class: "android.widget.Button", Text: strings.Repeat("é", maxSemanticLabelRunes+1)},
		},
	})
	require.NoError(t, err)
	snapshot, _, _, err := decodeSemanticEvent(event)
	require.NoError(t, err)
	require.Len(t, snapshot.Elements, 2)
	require.Empty(t, snapshot.Elements[0].Text)
	require.Empty(t, snapshot.Elements[0].Description)
	require.True(t, snapshot.Elements[0].TextRedacted)
	require.Len(t, []rune(snapshot.Elements[1].Text), maxSemanticLabelRunes)
	require.True(t, snapshot.Truncated)
	decoded, err := json.Marshal(snapshot)
	require.NoError(t, err)
	require.NotContains(t, string(decoded), "typed secret")
	require.NotContains(t, string(decoded), "private hint")
}

func TestSemanticStreamIgnoresDuplicateAndOutOfOrderChanges(t *testing.T) {
	deviceSide, hostSide := net.Pipe()
	stream := newSemanticEventStream(hostSide, "43210")
	t.Cleanup(func() { stream.close(); _ = deviceSide.Close() })
	write := func(id int, label string, freshness int) {
		t.Helper()
		body, err := json.Marshal(struct {
			Kind        string                     `json:"kind"`
			ChangeID    int                        `json:"change_id"`
			FreshnessMS int                        `json:"freshness_ms"`
			Elements    []strategy.SemanticElement `json:"elements"`
		}{"semantic_snapshot", id, freshness, []strategy.SemanticElement{{Text: label, Clickable: true, Enabled: true}}})
		require.NoError(t, err)
		_, err = deviceSide.Write(append(body, '\n'))
		require.NoError(t, err)
	}
	write(4, "new screen", 20)
	require.Eventually(t, func() bool {
		snapshot, ok := stream.latest()
		return ok && snapshot.Elements[0].Text == "new screen"
	}, time.Second, time.Millisecond)
	stream.latestMu.Lock()
	received := stream.latestReceived
	stream.latestMu.Unlock()
	write(4, "duplicate stale screen", 0)
	write(3, "out of order screen", 0)
	time.Sleep(25 * time.Millisecond)
	snapshot, ok := stream.latest()
	require.True(t, ok)
	require.Equal(t, "new screen", snapshot.Elements[0].Text)
	require.GreaterOrEqual(t, snapshot.FreshnessMS, int64(40), "duplicates must not make an old observation appear fresh")
	stream.latestMu.Lock()
	require.Equal(t, received, stream.latestReceived, "ignored messages must not renew receipt time")
	stream.latestMu.Unlock()
}

func TestDecodeSemanticEventSequenceSupportsReorderedJSONFields(t *testing.T) {
	sequence, requestID, err := decodeSemanticEventSequence([]byte(`{"elements":[],"change_id":17,"kind":"semantic_snapshot"}`))
	require.NoError(t, err)
	require.Equal(t, int64(17), sequence)
	require.Zero(t, requestID)
}

func TestParsePositiveSequenceRejectsMalformedAndOverflowValues(t *testing.T) {
	for _, raw := range [][]byte{nil, []byte("0"), []byte("-1"), []byte("1.0"), []byte("9223372036854775808")} {
		_, ok := parsePositiveSequence(raw)
		require.False(t, ok, "accepted invalid sequence %q", raw)
	}
	sequence, ok := parsePositiveSequence([]byte("9223372036854775807"))
	require.True(t, ok)
	require.Equal(t, int64(9223372036854775807), sequence)
}

func TestReconnectStartsWithoutPreviousScreenCache(t *testing.T) {
	adapter := NewWithRunner(&scriptedRunner{}, "serial-1")
	oldDevice, oldStream := attachSemanticTestStream(t, adapter, strategy.SemanticSnapshot{
		Elements: []strategy.SemanticElement{{Text: "previous screen"}}, Source: "accessibility_event_channel",
	}, time.Now())
	defer oldDevice.Close()
	oldStream.close()
	select {
	case <-oldStream.closed:
	case <-time.After(time.Second):
		t.Fatal("old stream did not observe disconnect")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer listener.Close()
	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr == nil {
			defer conn.Close()
			_, _ = bufio.NewReader(conn).ReadString('\n')
		}
	}()
	_, port, err := net.SplitHostPort(listener.Addr().String())
	require.NoError(t, err)
	adapter.semanticChannel.forwardPort = port
	stream, _, err := adapter.activeSemanticStream(context.Background())
	require.NoError(t, err)
	require.NotSame(t, oldStream, stream)
	_, ok := stream.latest()
	require.False(t, ok, "a newly connected stream must await its own current snapshot")
}

func TestStaleChannelExpiryFallsBackToUIAutomator(t *testing.T) {
	const dump = "adb -s serial-1 exec-out uiautomator dump /dev/stdout"
	runner := &boundedSemanticTestRunner{scriptedRunner: &scriptedRunner{responses: map[string][]byte{
		dump: []byte(`<hierarchy><node text="Fallback screen" class="android.widget.Button" bounds="[0,0][40,40]" clickable="true" enabled="true"/></hierarchy>`),
	}}}
	adapter := NewWithRunner(runner, "serial-1")
	deviceSide, stream := attachSemanticTestStream(t, adapter, strategy.SemanticSnapshot{
		Elements: []strategy.SemanticElement{{Text: "expired screen"}}, Source: "accessibility_event_channel",
	}, time.Now().Add(-time.Second))
	defer deviceSide.Close()
	go func() { _, _ = bufio.NewReader(deviceSide).ReadString('\n') }()
	snapshot, err := adapter.ObserveSemantics(context.Background())
	require.NoError(t, err)
	require.Equal(t, "uiautomator_dump", snapshot.Source)
	require.Equal(t, "Fallback screen", snapshot.Elements[0].Text)
	require.Nil(t, adapter.semanticChannel.stream)
	_, cached := stream.latest()
	require.True(t, cached, "the discarded object may retain data, but it must no longer be reachable as the active stream")
	require.Equal(t, 1, countCalls(runner.scriptedRunner, dump))
}

type boundedSemanticTestRunner struct{ *scriptedRunner }

func (r *boundedSemanticTestRunner) RunBounded(ctx context.Context, name string, _ int, args ...string) ([]byte, error) {
	return r.Run(ctx, name, args...)
}

type unexpectedSnapshotRequest struct{ line string }

func (e *unexpectedSnapshotRequest) Error() string {
	return "unexpected semantic channel request: " + e.line
}
