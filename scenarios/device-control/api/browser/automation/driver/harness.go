package driver

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/vrooli/api-core/browserinteraction"
)

// HarnessCall deliberately has no owner, URL for callbacks, credentials or
// session ID. The broker holds all authority in the calling request's context.
type HarnessCall struct {
	Adapter string          `json:"adapter"`
	Method  string          `json:"method"`
	Name    string          `json:"name,omitempty"`
	Input   json.RawMessage `json:"input,omitempty"`
}

type HarnessCommand struct {
	Task  *browserinteraction.Task `json:"task,omitempty"`
	Draft json.RawMessage          `json:"draft,omitempty"`
}

type HarnessDispatch func(HarnessCommand) (any, error)

const maxHarnessFrame = 2 << 20

var errHarnessProtocol = &Error{Op: "harness", Status: http.StatusBadGateway, Message: "invalid response from the browser harness"}

// InvokeHarness exchanges one request and at most one typed operation over the
// private sidecar's existing HTTP connection. No secondary listener, remote
// callback or replay is involved. Closing the body also wakes a blocked writer.
func (c *Client) InvokeHarness(ctx context.Context, call HarnessCall, dispatch HarnessDispatch) (json.RawMessage, error) {
	if c == nil || c.transportKey == "" || dispatch == nil {
		return nil, &Error{Op: "harness", Status: http.StatusBadGateway, Message: "private browser harness unavailable"}
	}
	first, err := json.Marshal(call)
	if err != nil || len(first) >= maxHarnessFrame {
		return nil, errors.New("invalid harness request")
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	reader, writer := io.Pipe()
	defer writer.Close()
	body := struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(append(first, '\n')), reader), reader}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/agent/harness", body)
	if err != nil {
		return nil, errHarnessProtocol
	}
	req.Header.Set("Content-Type", "application/x-ndjson")
	response, err := c.httpClient.Do(req)
	if err != nil {
		return nil, &Error{Op: "harness", Status: http.StatusBadGateway, Message: "browser harness connection unavailable"}
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, errHarnessProtocol
	}
	scanner := bufio.NewScanner(response.Body)
	scanner.Buffer(make([]byte, 4096), maxHarnessFrame)
	for turn := 0; turn < 2 && scanner.Scan(); turn++ {
		var frame struct {
			HarnessCommand
			Result json.RawMessage `json:"result,omitempty"`
		}
		decoder := json.NewDecoder(bytes.NewReader(scanner.Bytes()))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&frame) != nil || decoder.Decode(new(any)) != io.EOF {
			return nil, errHarnessProtocol
		}
		task, draft := frame.Task != nil, len(frame.Draft) != 0
		if len(frame.Result) != 0 {
			if task || draft || frame.Result[0] != '{' {
				return nil, errHarnessProtocol
			}
			// A tool can reject invalid arguments without calling the broker.
			// Only the broker can accept an operation.
			if call.Method == "tools/call" {
				var result struct {
					IsError bool `json:"isError"`
					Content []struct {
						Type string `json:"type"`
						Text string `json:"text"`
					} `json:"content"`
				}
				if json.Unmarshal(frame.Result, &result) != nil || (turn == 0 && !result.IsError) ||
					len(result.Content) != 1 || result.Content[0].Type != "text" || result.Content[0].Text == "" {
					return nil, errHarnessProtocol
				}
			}
			return frame.Result, nil
		}
		if turn != 0 || task == draft || call.Method != "tools/call" || ctx.Err() != nil {
			return nil, errHarnessProtocol
		}
		value, err := dispatch(frame.HarnessCommand)
		if err != nil {
			return nil, err
		}
		reply, err := json.Marshal(struct {
			OK    bool `json:"ok"`
			Value any  `json:"value"`
		}{true, value})
		if err != nil || len(reply) >= maxHarnessFrame {
			return nil, &Error{Op: "harness", Status: http.StatusBadGateway, Message: "browser result exceeded the harness limit"}
		}
		if _, err := writer.Write(append(reply, '\n')); err != nil {
			return nil, errHarnessProtocol
		}
		_ = writer.Close()
	}
	return nil, errHarnessProtocol
}
