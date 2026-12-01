package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/gorilla/websocket"
	"google.golang.org/protobuf/proto"

	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	sttconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt/stt_v1connect"
)

type voiceProxyResolver struct {
	url string
	err error
}

func (r voiceProxyResolver) Resolve() (string, error) { return r.url, r.err }

func TestVoiceConnectProxyForwardsBidiMessagesAndEnvelope(t *testing.T) {
	upstreamHandler := connect.NewBidiStreamHandler(
		sttconnect.STTServiceTranscribeStreamProcedure,
		func(_ context.Context, stream *connect.BidiStream[sttv1.TranscribeStreamRequest, sttv1.TranscribeStreamEvent]) error {
			if got := stream.RequestHeader().Get("X-Audio-User-Identity"); got != "voice-user" {
				t.Errorf("forwarded user identity = %q", got)
			}
			start, err := stream.Receive()
			if err != nil || start.GetStart().SessionId != "proxy-session" {
				t.Errorf("start = %#v, error = %v", start, err)
				return err
			}
			chunk, err := stream.Receive()
			if err != nil || chunk.GetAudioChunk().Sequence != 0 || string(chunk.GetAudioChunk().Audio) != "pcm" {
				t.Errorf("audio chunk = %#v, error = %v", chunk, err)
				return err
			}
			if err := stream.Send(&sttv1.TranscribeStreamEvent{Event: &sttv1.TranscribeStreamEvent_Partial{Partial: &sttv1.StreamPartial{Text: "heard"}}}); err != nil {
				return err
			}
			end, err := stream.Receive()
			if err != nil || end.GetEnd() == nil {
				t.Errorf("end = %#v, error = %v", end, err)
				return err
			}
			return stream.Send(&sttv1.TranscribeStreamEvent{Event: &sttv1.TranscribeStreamEvent_Done{Done: &sttv1.StreamDone{FinalText: "complete"}}})
		},
	)
	upstream := httptest.NewUnstartedServer(upstreamHandler)
	upstream.EnableHTTP2 = true
	upstream.StartTLS()
	defer upstream.Close()

	proxyHandler := connect.NewBidiStreamHandler(
		sttconnect.STTServiceTranscribeStreamProcedure,
		(&voiceConnectProxy{resolver: voiceProxyResolver{url: upstream.URL}, http: upstream.Client()}).transcribeStream,
	)
	proxy := httptest.NewUnstartedServer(proxyHandler)
	proxy.EnableHTTP2 = true
	proxy.StartTLS()
	defer proxy.Close()
	client := sttconnect.NewSTTServiceClient(proxy.Client(), proxy.URL)
	stream := client.TranscribeStream(context.Background())
	stream.RequestHeader().Set("X-Audio-User-Identity", "voice-user")
	if err := stream.Send(&sttv1.TranscribeStreamRequest{Payload: &sttv1.TranscribeStreamRequest_Start{Start: &sttv1.StreamStart{ProtocolVersion: 2, SessionId: "proxy-session", ResumeToken: "resume"}}}); err != nil {
		t.Fatal(err)
	}
	if err := stream.Send(&sttv1.TranscribeStreamRequest{Payload: &sttv1.TranscribeStreamRequest_AudioChunk{AudioChunk: &sttv1.StreamAudioChunk{Audio: []byte("pcm"), Sequence: 0}}}); err != nil {
		t.Fatal(err)
	}
	if err := stream.Send(&sttv1.TranscribeStreamRequest{Payload: &sttv1.TranscribeStreamRequest_End{End: &sttv1.StreamEnd{}}}); err != nil {
		t.Fatal(err)
	}
	if err := stream.CloseRequest(); err != nil {
		t.Fatal(err)
	}

	var events []string
	for {
		event, err := stream.Receive()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if partial := event.GetPartial(); partial != nil {
			events = append(events, partial.Text)
		}
		if done := event.GetDone(); done != nil {
			events = append(events, done.FinalText)
		}
	}
	if len(events) != 2 || events[0] != "heard" || events[1] != "complete" {
		t.Fatalf("events = %v", events)
	}
}

func TestBrowserVoiceRouteRelaysBinaryFrames(t *testing.T) {
	upstreamHits := make(chan struct{}, 2)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits <- struct{}{}
		if r.URL.Path != "/ws/stt/transcribe-stream-v2" || r.URL.RawQuery != "" {
			t.Errorf("upstream request URL = %s", r.URL)
		}
		for _, name := range []string{"Origin", "Cookie", "Authorization", "X-Audio-BYOK-Key", "X-Audio-User-Identity"} {
			if r.Header.Get(name) != "" {
				t.Errorf("%s crossed the scenario boundary", name)
			}
		}
		upgrader := websocket.Upgrader{}
		socket, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer socket.Close()
		if err := socket.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
			t.Error(err)
			return
		}
		kind, data, err := socket.ReadMessage()
		start := new(sttv1.TranscribeStreamRequest)
		if err != nil || kind != websocket.BinaryMessage || proto.Unmarshal(data, start) != nil {
			t.Errorf("read binary stream start: kind=%d err=%v", kind, err)
			return
		}
		if start.GetStart().GetSessionId() != "browser-session" || start.GetStart().GetResumeToken() != "retained-turn" {
			t.Errorf("upstream session start = %v", start)
		}
		response := &sttv1.TranscribeStreamEvent{
			Event: &sttv1.TranscribeStreamEvent_Partial{Partial: &sttv1.StreamPartial{Text: "heard"}},
		}
		data, err = proto.Marshal(response)
		if err == nil {
			err = socket.WriteMessage(websocket.BinaryMessage, data)
		}
		if err != nil {
			t.Error(err)
		}
	}))
	defer upstream.Close()

	server := &Server{router: mux.NewRouter(), audioToolsResolver: voiceProxyResolver{url: upstream.URL}}
	server.registerAudioRoutes()
	consumer := httptest.NewServer(server.Handler())
	defer consumer.Close()
	url := "ws" + strings.TrimPrefix(consumer.URL, "http") + "/api/v1/voice/transcribe-stream-v2?discard=this"
	dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second}

	denied, response, err := dialer.Dial(url, http.Header{"Origin": {"https://other.example"}})
	if denied != nil {
		denied.Close()
	}
	if response != nil {
		defer response.Body.Close()
	}
	if err == nil || response == nil || response.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign origin = %v, %v", response, err)
	}
	select {
	case <-upstreamHits:
		t.Fatal("foreign origin reached upstream")
	default:
	}

	headers := http.Header{
		"Origin":                {"https://swarm.example"},
		"X-Forwarded-Host":      {"swarm.example"},
		"Cookie":                {"session=browser-only"},
		"Authorization":         {"Bearer browser-only"},
		"X-Audio-Byok-Key":      {"browser-only"},
		"X-Audio-User-Identity": {"browser-only"},
	}
	socket, _, err := dialer.Dial(url, headers)
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	if err := socket.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	start := &sttv1.TranscribeStreamRequest{
		Payload: &sttv1.TranscribeStreamRequest_Start{Start: &sttv1.StreamStart{
			SessionId: "browser-session", ResumeToken: "retained-turn", ProtocolVersion: 2,
		}},
	}
	frame, err := proto.Marshal(start)
	if err != nil {
		t.Fatal(err)
	}
	if err := socket.WriteMessage(websocket.BinaryMessage, frame); err != nil {
		t.Fatal(err)
	}
	kind, frame, err := socket.ReadMessage()
	if err != nil {
		t.Fatal(err)
	}
	event := new(sttv1.TranscribeStreamEvent)
	if kind != websocket.BinaryMessage || proto.Unmarshal(frame, event) != nil || event.GetPartial().GetText() != "heard" {
		t.Fatalf("browser event = %v, kind = %d", event, kind)
	}
}
