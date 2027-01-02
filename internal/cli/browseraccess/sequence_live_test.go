package browseraccess

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestSequenceLive measures the installed CLI and real managed driver. Open,
// observation and close are outside the timed interval. The page itself checks
// the complete event order, independently of the broker receipts.
func TestSequenceLive(t *testing.T) {
	if os.Getenv("VROOLI_TEST_MANAGED_BROWSER") != "1" {
		t.Skip("requires a signed run and local managed browser")
	}
	var floor float64
	if v := os.Getenv("VROOLI_BROWSER_MIN_BATCH_APS"); v != "" {
		value, err := strconv.ParseFloat(v, 64)
		if err != nil || !(value > 0) || math.IsInf(value, 0) {
			t.Fatal("VROOLI_BROWSER_MIN_BATCH_APS must be finite and positive")
		}
		floor = value
	}
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<title>Ready</title><button id="a">One</button><button id="b">Two</button>
 <script>
 let events = "";
 document.addEventListener(location.search.slice(1), e => {
   if (e.target.tagName === "BUTTON") document.title = events += e.target.id;
 }, true);
 </script>`)
	}))
	defer page.Close()
	for _, op := range []string{"click", "focus"} {
		t.Run(op, func(t *testing.T) {
			invoke := func(input any, args ...string) []byte {
				t.Helper()
				ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
				defer cancel()
				cmd := exec.CommandContext(ctx, "vrooli", append([]string{"browser"}, args...)...)
				cmd.Stderr = os.Stderr
				if input != nil {
					data, err := json.Marshal(input)
					if err != nil {
						t.Fatal(err)
					}
					cmd.Stdin = bytes.NewReader(data)
				}
				data, err := cmd.Output()
				if err != nil {
					t.Fatalf("%s failed: %v", args[0], err)
				}
				return data
			}
			var session struct {
				ID string `json:"session_id"`
			}
			if json.Unmarshal(invoke(nil, "open", "--backend", "managed", "--start-url", page.URL+"/?"+op), &session) != nil || session.ID == "" {
				t.Fatal("missing session")
			}
			defer invoke(nil, "close", session.ID)
			const order = "ababababab"
			var actions []any
			for _, id := range order {
				actions = append(actions, map[string]string{"operation": op, "selector": "button#" + string(id)})
			}
			var batchTime time.Duration
			var verified int
			for i, batch := range []bool{false, true, true, false} {
				inputs := actions
				if batch {
					inputs = []any{actions}
				}
				var outputs [][]byte
				var size int
				start := time.Now()
				for _, input := range inputs {
					data := invoke(input, "task", session.ID)
					outputs = append(outputs, data)
					size += len(data)
				}
				elapsed := time.Since(start)
				var view struct{ Title string }
				if json.Unmarshal(invoke(nil, "observe", session.ID), &view) != nil || view.Title != strings.Repeat(order, i+1) {
					t.Fatalf("event order mismatch after block %d", i+1)
				}
				var stages json.RawMessage
				if batch {
					var receipt struct {
						Completed bool
						Steps     []json.RawMessage
						Timing    json.RawMessage
						Warnings  int `json:"evidence_warnings"`
					}
					if json.Unmarshal(outputs[0], &receipt) != nil || !receipt.Completed || len(receipt.Steps) != len(order) || receipt.Warnings != 0 {
						t.Fatal("incomplete receipt or missing evidence")
					}
					if len(receipt.Timing) == 0 || string(receipt.Timing) == "null" {
						t.Fatal("missing stage timings")
					}
					stages = receipt.Timing
					batchTime += elapsed
					verified += len(order)
				}
				t.Logf("batch=%t verified=%d elapsed_ms=%d actions_per_second=%.2f stdout_bytes=%d stages=%s", batch, len(order), elapsed.Milliseconds(), float64(len(order))/elapsed.Seconds(), size, stages)
			}
			rate := float64(verified) / batchTime.Seconds()
			t.Logf("operation=%s verified_batch_actions=%d batch_actions_per_second=%.2f", op, verified, rate)
			if rate < floor {
				t.Errorf("%s verified %.2f batched actions/s below requested %.2f", op, rate, floor)
			}
		})
	}
}
