package localmodel

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const llamaProbeMaxResponse = 2 << 20

type LlamaProbeEvidence struct {
	Endpoint      string `json:"endpoint"`
	Model         string `json:"model"`
	Health        bool   `json:"health"`
	ModelListed   bool   `json:"model_listed"`
	StreamChunks  int    `json:"stream_chunks"`
	ToolName      string `json:"tool_name"`
	ToolArguments string `json:"tool_arguments"`
	FollowupText  string `json:"followup_text"`
}

type LlamaProbe struct {
	Client   *http.Client
	Endpoint string
	Model    string
}

// ProbeOpenAICompatibleLlama checks the real loopback server protocol without
// relying on HTTP health alone: exact model listing, streamed structured tool
// call, and a second response after a tool result. It is intended for the
// managed preparation transaction; unit tests use a local fake server.
func (p LlamaProbe) ProbeOpenAICompatibleLlama(ctx context.Context) (LlamaProbeEvidence, error) {
	evidence := LlamaProbeEvidence{Endpoint: strings.TrimRight(strings.TrimSpace(p.Endpoint), "/"), Model: strings.TrimSpace(p.Model)}
	if ctx == nil {
		ctx = context.Background()
	}
	if evidence.Model == "" || loopbackHTTPEndpoint(evidence.Endpoint) != nil {
		return evidence, errors.New("llama probe requires a model and plain loopback HTTP origin")
	}
	client := p.Client
	if client == nil {
		client = &http.Client{Timeout: 2 * time.Minute}
	}
	if err := llamaGet(ctx, client, evidence.Endpoint+"/health", nil); err != nil {
		return evidence, fmt.Errorf("llama server health: %w", err)
	}
	evidence.Health = true
	var listed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := llamaGet(ctx, client, evidence.Endpoint+"/v1/models", &listed); err != nil {
		return evidence, fmt.Errorf("llama server model list: %w", err)
	}
	for _, item := range listed.Data {
		if strings.TrimSpace(item.ID) == evidence.Model {
			evidence.ModelListed = true
			break
		}
	}
	if !evidence.ModelListed {
		return evidence, fmt.Errorf("healthy llama endpoint does not list expected model %q", evidence.Model)
	}

	tool := map[string]any{"type": "function", "function": map[string]any{
		"name": "lookup_fixture", "description": "Return the fixed test value for a city.",
		"parameters": map[string]any{"type": "object", "properties": map[string]any{"city": map[string]any{"type": "string"}}, "required": []string{"city"}, "additionalProperties": false},
	}}
	firstBody := map[string]any{
		"model": evidence.Model, "stream": true, "temperature": 0, "max_tokens": 64,
		"messages": []map[string]string{{"role": "user", "content": "Call lookup_fixture for the city Oslo."}},
		"tools":    []any{tool}, "tool_choice": "required",
	}
	var first streamAccumulator
	if err := llamaPostStream(ctx, client, evidence.Endpoint+"/v1/chat/completions", evidence.Model, firstBody, &first); err != nil {
		return evidence, fmt.Errorf("llama streamed structured-tool request: %w", err)
	}
	evidence.StreamChunks = first.chunks
	call, err := first.singleToolCall()
	if err != nil {
		return evidence, err
	}
	if call.name != "lookup_fixture" {
		return evidence, fmt.Errorf("llama requested unexpected tool %q", call.name)
	}
	var args struct {
		City string `json:"city"`
	}
	if err := json.Unmarshal([]byte(call.arguments), &args); err != nil || !strings.EqualFold(strings.TrimSpace(args.City), "Oslo") {
		return evidence, fmt.Errorf("llama tool arguments do not identify the requested city Oslo")
	}
	evidence.ToolName, evidence.ToolArguments = call.name, call.arguments

	secondBody := map[string]any{
		"model": evidence.Model, "stream": true, "temperature": 0, "max_tokens": 64,
		"messages": []any{
			map[string]any{"role": "user", "content": "Call lookup_fixture for the city Oslo."},
			map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"id": call.id, "type": "function", "function": map[string]string{"name": call.name, "arguments": call.arguments}}}},
			map[string]string{"role": "tool", "tool_call_id": call.id, "content": `{"city":"Oslo","fixture_value":"runtime-ready"}`},
		},
	}
	var second streamAccumulator
	if err := llamaPostStream(ctx, client, evidence.Endpoint+"/v1/chat/completions", evidence.Model, secondBody, &second); err != nil {
		return evidence, fmt.Errorf("llama tool-result follow-up request: %w", err)
	}
	evidence.FollowupText = strings.TrimSpace(second.text.String())
	if !strings.Contains(strings.ToLower(evidence.FollowupText), "runtime-ready") {
		return evidence, fmt.Errorf("llama follow-up did not use the tool result")
	}
	return evidence, nil
}

func llamaGet(ctx context.Context, client *http.Client, endpoint string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if out == nil {
		_, err = io.Copy(io.Discard, io.LimitReader(resp.Body, llamaProbeMaxResponse))
		return err
	}
	return json.NewDecoder(io.LimitReader(resp.Body, llamaProbeMaxResponse)).Decode(out)
}

type toolCallFragment struct {
	id        string
	name      string
	arguments strings.Builder
}

type streamAccumulator struct {
	chunks int
	text   strings.Builder
	tools  map[int]*toolCallFragment
}

func llamaPostStream(ctx context.Context, client *http.Client, endpoint, expectedModel string, body any, got *streamAccumulator) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if got.tools == nil {
		got.tools = map[int]*toolCallFragment{}
	}
	scanner := bufio.NewScanner(io.LimitReader(resp.Body, llamaProbeMaxResponse))
	scanner.Buffer(make([]byte, 4096), 256<<10)
	seenDone := false
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			seenDone = true
			break
		}
		var event struct {
			Model   string `json:"model"`
			Choices []struct {
				Delta struct {
					Content   string `json:"content"`
					ToolCalls []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if err := json.Unmarshal([]byte(data), &event); err != nil {
			return fmt.Errorf("decode streamed chat event: %w", err)
		}
		if event.Model != "" && event.Model != expectedModel {
			return fmt.Errorf("stream served unexpected model %q, want %q", event.Model, expectedModel)
		}
		got.chunks++
		for _, choice := range event.Choices {
			got.text.WriteString(choice.Delta.Content)
			for _, part := range choice.Delta.ToolCalls {
				frag := got.tools[part.Index]
				if frag == nil {
					frag = &toolCallFragment{}
					got.tools[part.Index] = frag
				}
				if part.ID != "" {
					frag.id = part.ID
				}
				if part.Function.Name != "" {
					frag.name = part.Function.Name
				}
				frag.arguments.WriteString(part.Function.Arguments)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if !seenDone {
		return errors.New("stream ended before [DONE]")
	}
	if got.chunks == 0 {
		return errors.New("stream contained no completion events")
	}
	return nil
}

type completeToolCall struct{ id, name, arguments string }

func (s streamAccumulator) singleToolCall() (completeToolCall, error) {
	if len(s.tools) != 1 {
		return completeToolCall{}, fmt.Errorf("stream returned %d structured tool calls, want exactly one", len(s.tools))
	}
	var call *toolCallFragment
	for _, item := range s.tools {
		call = item
	}
	if call == nil || strings.TrimSpace(call.id) == "" || strings.TrimSpace(call.name) == "" || call.arguments.Len() == 0 {
		return completeToolCall{}, errors.New("stream returned an incomplete structured tool call")
	}
	return completeToolCall{id: call.id, name: call.name, arguments: call.arguments.String()}, nil
}
