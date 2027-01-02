package persistence

import (
	"encoding/json"
	"errors"

	base "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	domain "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/domain"
	timeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/compiler"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Read pre-protobuf history without exposing old page metadata or reinterpreting
// a malformed modern entry. The row supplies the immutable ownership fields.
func readHistoricalAction(data string, row *UnifiedTimelineEntry) (*timeline.TimelineEntry, error) {
	var old struct {
		Action     json.RawMessage
		ActionType string
		URL        string
		Selector   struct{ Primary string }
		Payload    map[string]any
	}
	if json.Unmarshal([]byte(data), &old) != nil || old.Action != nil || old.ActionType == "" {
		return nil, errors.New("invalid recorded action")
	}
	if old.Payload == nil {
		old.Payload = make(map[string]any)
	}
	if old.Selector.Primary != "" {
		old.Payload["selector"] = old.Selector.Primary
	}
	switch old.ActionType {
	case "reload", "goBack", "goForward", "navigate":
		old.ActionType = "navigate"
		old.Payload["url"] = old.URL
	case "input", "type":
		old.ActionType = "input"
		delete(old.Payload, "value")
		delete(old.Payload, "text")
	}
	action, err := compiler.BuildActionDefinition(old.ActionType, old.Payload)
	if err != nil {
		return nil, errors.New("invalid historical action")
	}
	action.Metadata = nil
	entry := &timeline.TimelineEntry{
		Id: row.ID.String(), SequenceNum: int32(row.Sequence), Timestamp: timestamppb.New(row.Timestamp),
		Action: action, Telemetry: &domain.ActionTelemetry{Url: old.URL},
		Context: &base.EventContext{Origin: &base.EventContext_SessionId{SessionId: row.SessionID}, NeedsConfirmation: proto.Bool(true)},
	}
	return entry, driver.PrepareRecordedEntry(entry, row.SessionID)
}
