package main

import (
	"bufio"
	"io"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

func TestWorkspaceActivityDisclosesOnlyAuthorizedGeometry(t *testing.T) {
	const click = `{"kind":"click","at":{"x":7,"y":5},"size":{"width":80,"height":60}}`
	const prefix = `{"type":"agent_activity","session_id":"selected","activity":`
	for _, input := range []string{click, `{"kind":"typing"}`, `{"kind":"navigate"}`} {
		wire := []byte(prefix + input + "}")
		if !allowedBrowserHubOutput(websocket.TextMessage, wire, "selected") ||
			allowedBrowserHubOutput(websocket.TextMessage, wire, "other") || allowedBrowserHubInput(wire, "selected") {
			t.Fatal("activity must reach only the authorized observer from its own broker")
		}
		output, err := rewriteBrowserHubSessionID(websocket.TextMessage, wire, "selected", "pane")
		if err != nil || strings.Contains(string(output), "selected") || !strings.Contains(string(output), input) {
			t.Fatalf("incorrect activity projection: %s, %v", output, err)
		}
	}
	for _, input := range []string{
		`{"kind":"typing","value":"hidden"}`, `{"kind":"click","at":{"x":4,"y":10,"url":"hidden"}}`,
		`{"kind":"tap","at":{"x":-1,"y":1}}`, `{"kind":"navigate","url":"hidden"}`, `{"kind":"hidden"}`,
		`{"kind":"key","count":4}`, `{"kind":"typing"}{}`, strings.Repeat("x", 1024),
	} {
		if allowedBrowserHubOutput(websocket.TextMessage, []byte(prefix+input+"}"), "selected") {
			t.Fatal("accepted untrusted presentation fields")
		}
		stream := activityReader{bufio.NewReaderSize(strings.NewReader("\n"+click+"\n"+input+"\n"), 514)}
		data, err := io.ReadAll(stream)
		if err == nil || string(data) != "\n"+click+"\n" {
			t.Fatalf("invalid presentation should end a stream without forwarding provider data: %q, %v", data, err)
		}
	}
}
