package localmodel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLlamaProbeChecksIdentityStreamingAndMultiTurnToolProtocol(t *testing.T) {
	const model = "sensenova-loop-9b-q4_k_m"
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			w.WriteHeader(http.StatusOK)
		case "/v1/models":
			_, _ = fmt.Fprintf(w, `{"data":[{"id":%q}]}`, model)
		case "/v1/chat/completions":
			requests++
			var body struct {
				Model    string            `json:"model"`
				Stream   bool              `json:"stream"`
				Tools    []json.RawMessage `json:"tools"`
				Messages []map[string]any  `json:"messages"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode body: %v", err)
			}
			if body.Model != model || !body.Stream || (requests == 1 && len(body.Tools) != 1) || (requests == 2 && len(body.Tools) != 0) {
				t.Errorf("first/second request model/stream/tools = %s/%v/%d", body.Model, body.Stream, len(body.Tools))
			}
			w.Header().Set("Content-Type", "text/event-stream")
			sendEvent := func(event map[string]any) {
				data, _ := json.Marshal(event)
				_, _ = fmt.Fprintf(w, "data: %s\n\n", data)
			}
			if requests == 1 {
				if body.Messages[0]["role"] != "user" {
					t.Errorf("first messages = %#v", body.Messages)
				}
				sendEvent(map[string]any{"model": model, "choices": []any{map[string]any{"delta": map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "call-1", "type": "function", "function": map[string]string{"name": "lookup_fixture", "arguments": `{"city":"Os`}}}}}}})
				sendEvent(map[string]any{"model": model, "choices": []any{map[string]any{"delta": map[string]any{"tool_calls": []any{map[string]any{"index": 0, "function": map[string]string{"arguments": `lo"}`}}}}}}})
			} else {
				if len(body.Messages) != 3 || body.Messages[2]["role"] != "tool" || !strings.Contains(body.Messages[2]["content"].(string), "runtime-ready") {
					t.Errorf("follow-up messages = %#v", body.Messages)
				}
				sendEvent(map[string]any{"model": model, "choices": []any{map[string]any{"delta": map[string]string{"content": "The fixture value is "}}}})
				sendEvent(map[string]any{"model": model, "choices": []any{map[string]any{"delta": map[string]string{"content": "runtime-ready"}}}})
			}
			_, _ = fmt.Fprintln(w, "data: [DONE]")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	evidence, err := (LlamaProbe{Client: server.Client(), Endpoint: server.URL, Model: model}).ProbeOpenAICompatibleLlama(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !evidence.Health || !evidence.ModelListed || evidence.StreamChunks != 2 || evidence.ToolName != "lookup_fixture" || evidence.ToolArguments != `{"city":"Oslo"}` || !strings.Contains(evidence.FollowupText, "runtime-ready") || requests != 2 {
		t.Fatalf("evidence=%+v requests=%d", evidence, requests)
	}
}

func TestLlamaProbeRejectsHealthyWrongModelAndUnfinishedStream(t *testing.T) {
	for _, tc := range []struct {
		name      string
		models    string
		stream    string
		wantError string
	}{
		{"healthy endpoint wrong model", `{"data":[{"id":"another-model"}]}`, "", "does not list expected model"},
		{"stream truncation", `{"data":[{"id":"expected"}]}`, `data: {"model":"expected","choices":[{"delta":{"content":"partial"}}]}` + "\n\n", "before [DONE]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/health":
					w.WriteHeader(http.StatusOK)
				case "/v1/models":
					_, _ = w.Write([]byte(tc.models))
				case "/v1/chat/completions":
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = w.Write([]byte(tc.stream))
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			_, err := (LlamaProbe{Client: server.Client(), Endpoint: server.URL, Model: "expected"}).ProbeOpenAICompatibleLlama(context.Background())
			if err == nil || !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("error = %v, want substring %q", err, tc.wantError)
			}
		})
	}
}

func TestLlamaProbeHonorsCallerDisconnectDuringStream(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			w.WriteHeader(http.StatusOK)
		case "/v1/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"expected"}]}`))
		case "/v1/chat/completions":
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			w.(http.Flusher).Flush()
			close(started)
			<-r.Context().Done()
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finished := make(chan error, 1)
	go func() {
		_, err := (LlamaProbe{Client: server.Client(), Endpoint: server.URL, Model: "expected"}).ProbeOpenAICompatibleLlama(ctx)
		finished <- err
	}()
	<-started
	cancel()
	err := <-finished
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("probe error = %v, want caller cancellation", err)
	}
}
