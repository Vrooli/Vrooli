package integrations

import (
	"context"
	"testing"

	"agent-inbox/domain"
)

// Tool arguments are JSON objects. A JSON null value is valid JSON, but it is
// not a usable argument object and must not reach a scenario handler.
func TestExecuteTool_RejectsNullArgumentsBeforeDispatch(t *testing.T) {
	handler := newTestHandler("scenario", "my-tool")
	executor := NewToolExecutorWithHandlers(handler)

	record, err := executor.ExecuteTool(context.Background(), "chat", "call", "my-tool", "null")
	if err == nil {
		t.Fatal("expected null arguments to be rejected")
	}
	if handler.callCount() != 0 {
		t.Fatalf("handler called %d times with non-object arguments", handler.callCount())
	}
	if record == nil || record.Status != domain.StatusFailed {
		t.Fatalf("expected failed tool record, got %#v", record)
	}
}
