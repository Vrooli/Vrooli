package core

import (
	"context"
	"fmt"
	"os"
	"testing"

	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/domain"

	"github.com/google/uuid"
)

// SYNTHETIC provider envelopes: actual limit captures remain operator-owned.
func TestCodingLimitIsTakenOnlyFromCurrentStructuredStream(t *testing.T) {
	for _, durable := range []bool{false, true} {
		for _, tc := range []struct {
			name, output string
			want         bool
		}{
			{"explicit", `{"type":"error","error":{"code":"usage_limit_reached"}}` + "\n", true},
			{"assistant-text", `{"type":"message","content":"usage_limit_reached"}` + "\n", false},
			{"transient", `{"type":"error","error":{"code":"rate_limit_error"}}` + "\n", false},
		} {
			t.Run(fmt.Sprintf("durable=%v/%s", durable, tc.name), func(t *testing.T) {
				codec := newFakeCodec()
				codec.rt = domain.RunnerTypeCodex
				r := newRunnerForTest(t, codec, &fakeLauncher{stdout: tc.output})
				req := newExecuteRequest(uuid.New(), "test", &recordingSink{})
				if durable {
					stdout, err := os.CreateTemp(t.TempDir(), "transcript-*.ndjson")
					if err != nil {
						t.Fatal(err)
					}
					defer stdout.Close()
					// An older limit in the same file must not trigger this invocation.
					if _, err := stdout.WriteString(`{"type":"error","error":{"code":"usage_limit_reached"}}` + "\n"); err != nil {
						t.Fatal(err)
					}
					req.Transcript = &runner.TranscriptConfig{TranscriptPath: stdout.Name(), StdoutFile: stdout}
				}
				result, err := r.Execute(context.Background(), req)
				if err != nil {
					t.Fatal(err)
				}
				if got := result.CodingLimit != nil; got != tc.want {
					t.Fatalf("limit present = %v, want %v", got, tc.want)
				}
			})
		}
	}
}
