package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"web-console/internal/wireproto"
)

func TestManagedCodexMessagesStagesMultilineAndSubmitsOnEnter(t *testing.T) {
	for _, test := range []struct {
		name   string
		intent string
		enter  string
		retry  bool
	}{
		{name: "Messages toolbar", intent: wireproto.StdinIntentTyping, enter: "\r"},
		{name: "named Enter", intent: wireproto.StdinIntentNamedKey, enter: "\r"},
		{name: "legacy newline", enter: "\n"},
		{name: "retry refused Enter", intent: wireproto.StdinIntentTyping, enter: "\r", retry: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			responses := `{"jsonrpc":"2.0","id":1,"result":{"turn":{"id":"turn-1"}}}` + "\n"
			if test.retry {
				responses = `{"jsonrpc":"2.0","id":1,"error":{"code":-32000,"message":"turn unavailable"}}` + "\n" +
					`{"jsonrpc":"2.0","id":2,"result":{"turn":{"id":"turn-1"}}}` + "\n"
			}
			server, owner, meta, writer := managedObservationFixture(t, responses)
			closed := make(chan struct{})
			httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				defer close(closed)
				server.handleManagedCodexWS(w, r, meta.ID, owner)
			}))
			defer httpServer.Close()
			conn := dialSessionWS(t, httpServer, meta.ID)
			defer conn.Close()

			var offset int64
			send := func(data, intent string, accepted bool) {
				t.Helper()
				if err := conn.WriteJSON(TerminalMessage{Type: MsgTypeStdin, Data: data, Intent: intent, Offset: offset}); err != nil {
					t.Fatal(err)
				}
				if accepted {
					offset += int64(len(data))
				}
				if ack := readUntilType(t, conn, MsgTypeStdinAck); ack.Ok != accepted || ack.AcceptedThrough != offset {
					t.Fatalf("stdin ack = %+v, want success %t through %d", ack, accepted, offset)
				}
			}
			const prompt = "First line\nSecond line\né"
			send(prompt+"\n", wireproto.StdinIntentBulkText, true)
			if got := owner.ActiveTurnID(); got != "" {
				t.Fatalf("bulk text started a turn before Enter: %q", got)
			}
			attempts := 1
			if test.retry {
				send(test.enter, test.intent, false)
				attempts++
			}
			send(test.enter, test.intent, true)
			if got := owner.ActiveTurnID(); got != "turn-1" {
				t.Fatalf("Enter produced turn %q, want turn-1", got)
			}
			send(test.enter, test.intent, true)
			_ = conn.Close()
			<-closed

			decoder := json.NewDecoder(strings.NewReader(writer.String()))
			for i := 0; i < attempts; i++ {
				var call struct {
					Method string
					Params struct {
						ThreadID string
						Input    []struct{ Text string }
					}
				}
				if err := decoder.Decode(&call); err != nil {
					t.Fatalf("read provider request %d: %v", i+1, err)
				}
				if call.Method != "turn/start" || call.Params.ThreadID != meta.NativeThreadID || len(call.Params.Input) != 1 || call.Params.Input[0].Text != prompt {
					t.Fatalf("incorrect native submit: %+v", call)
				}
			}
			if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
				t.Fatalf("expected no provider request after empty Enter: %v", err)
			}
		})
	}
}
