package apihttp

import (
	"fmt"
	"strings"
	"testing"
)

type failureLogCapture struct{ line string }

func (c *failureLogCapture) Printf(format string, args ...any) {
	c.line = fmt.Sprintf(format, args...)
}

func TestLogAPIFailureIncludesClientEventAndResourceIDs(t *testing.T) {
	logger := &failureLogCapture{}
	LogAPIFailure(logger, APIFailure{Operation: "browser.action", ResourceID: "session-42", ClientEventID: "event-42"})
	if !strings.Contains(logger.line, `resource_id="session-42"`) {
		t.Fatalf("missing resource ID: %s", logger.line)
	}
	if !strings.Contains(logger.line, `client_event_id="event-42"`) {
		t.Fatalf("failure log missing client event ID: %s", logger.line)
	}
}
