package driver

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestHarnessRoundTripBindsOneSignedDriverExchange(t *testing.T) {
	var connections atomic.Int32
	sidecar := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connections.Add(1)
		if r.URL.Path != "/agent/harness" || r.Method != "POST" || r.Header.Get(commandHeader) != "private-channel" || r.Header.Get("X-Agent-Identity-Token") != "" || r.Header.Get("X-Vrooli-Browser-Grant-Receipt") != "" {
			t.Error("harness escaped the private driver channel")
		}
		controller := http.NewResponseController(w)
		if err := controller.EnableFullDuplex(); err != nil {
			t.Error(err)
			return
		}
		stream := bufio.NewScanner(r.Body)
		if !stream.Scan() || stream.Text() != `{"adapter":"playwright-mcp","method":"tools/call","name":"browser_click","input":{"target":"e7"}}` {
			t.Error("unexpected invocation envelope")
			return
		}
		_, _ = fmt.Fprintln(w, `{"task":{"operation":"click","ref":"e7"}}`)
		if err := controller.Flush(); err != nil {
			t.Error(err)
			return
		}
		if !stream.Scan() || stream.Text() != `{"ok":true,"value":{"accepted":true}}` {
			t.Error("missing typed reply")
			return
		}
		_, _ = fmt.Fprintln(w, `{"result":{"content":[{"type":"text","text":"ok"}]}}`)
	}))
	defer sidecar.Close()
	client, err := NewClientWithURL(sidecar.URL, WithTransportKey("private-channel"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	call := HarnessCall{Adapter: "playwright-mcp", Method: "tools/call", Name: "browser_click", Input: json.RawMessage(`{"target":"e7"}`)}
	dispatched := 0
	answer, err := client.InvokeHarness(ctx, call, func(c HarnessCommand) (any, error) {
		dispatched++
		if c.Task == nil || c.Task.Operation != "click" || c.Task.Ref != "e7" || len(c.Draft) > 0 {
			return nil, errors.New("unexpected task")
		}
		return map[string]bool{"accepted": true}, nil
	})
	if err != nil || dispatched != 1 || connections.Load() != 1 || string(answer) != `{"content":[{"type":"text","text":"ok"}]}` {
		t.Fatalf("dispatch=%d answer=%s err=%v", dispatched, answer, err)
	}
}

func TestHarnessRejectsBadOrExtraCommandsWithoutReplaying(t *testing.T) {
	task := `{"task":{"operation":"read"}}`
	for _, tc := range []struct {
		name, method, frame string
		calls               int
	}{
		{"command during discovery", "tools/list", task, 0},
		{"multiple tasks", "tools/call", task + "\n" + task, 1},
		{"unknown task field", "tools/call", `{"task":{"operation":"click","session":"another-session"}}`, 0},
		{"ambiguous task", "tools/call", `{"task":{"operation":"read"},"draft":{}}`, 0},
		{"outcome and task", "tools/call", `{"task":{"operation":"read"},"result":{}}`, 0},
		{"invented success", "tools/call", `{"result":{"content":[{"type":"text","text":"ok"}]}}`, 0},
		{"missing result", "tools/call", task + "\n" + `{"result":{"content":[]}}`, 1},
		{"malformed", "tools/call", `{"task":{}}{}`, 0},
		{"oversize", "tools/call", strings.Repeat("a", maxHarnessFrame+1), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sidecar := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				controller := http.NewResponseController(w)
				if err := controller.EnableFullDuplex(); err != nil {
					t.Error(err)
					return
				}
				_, _ = bufio.NewReader(r.Body).ReadString('\n')
				_, _ = fmt.Fprintln(w, tc.frame)
				_ = controller.Flush()
				_, _ = io.Copy(io.Discard, r.Body)
			}))
			defer sidecar.Close()
			client, err := NewClientWithURL(sidecar.URL, WithTransportKey("test"))
			if err != nil {
				t.Fatal(err)
			}
			count := 0
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			_, err = client.InvokeHarness(ctx, HarnessCall{Method: tc.method}, func(HarnessCommand) (any, error) { count++; return nil, nil })
			if !errors.Is(err, errHarnessProtocol) || count != tc.calls {
				t.Errorf("count=%d error=%v", count, err)
			}
		})
	}
}
