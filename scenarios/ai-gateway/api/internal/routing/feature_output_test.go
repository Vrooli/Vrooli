package routing

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFeatureOutputRequiresCompleteValidStream(t *testing.T) {
	const delta = "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\n"
	const usage = "data: {\"choices\":[],\"usage\":{\"cost\":0.000002}}\n\n"
	const done = "data: [DONE]\n\n"
	for _, tc := range []struct {
		name, stream string
		valid        bool
	}{
		{"complete", delta + usage + done, true},
		{"truncated", delta + usage, false},
		{"malformed", delta + "data: {\n\n" + usage + done, false},
		{"not-a-terminator", delta + usage + "data: [DONE]invalid\n\n", false},
		{"output-after-terminator", delta + usage + done + delta, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := httptest.NewRecorder()
			_, _ = source.WriteString(tc.stream)
			response := source.Result()
			defer response.Body.Close()
			output := &featureOutput{header: http.Header{}}
			receipt := streamUpstreamResponse(response, PrivateReceipt{}, 1000000, 1024, output)
			if !receipt.CostKnown || receipt.Credits != 200 {
				t.Fatalf("lost measured usage: %+v", receipt)
			}
			got, err := output.content(json.RawMessage(`{"type":"string","minLength":1}`))
			if tc.valid {
				if receipt.State != "completed" || err != nil || got != "ok" {
					t.Fatalf("state=%s content=%q err=%v", receipt.State, got, err)
				}
			} else if err == nil || got != "" {
				t.Fatalf("invalid stream exposed content %q", got)
			}
		})
	}
}
