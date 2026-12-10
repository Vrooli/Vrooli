package execution

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	basdomain "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/domain"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

func TestConsoleCaptureVerdict(t *testing.T) {
	quiet := &bastimeline.ExecutionTimeline{Entries: []*bastimeline.TimelineEntry{{
		NodeId: protoString("open-week"),
		Telemetry: &basdomain.ActionTelemetry{ConsoleLogArtifact: &basdomain.TelemetryArtifact{
			ArtifactId: "quiet-capture", ContentType: "application/json", SizeBytes: protoInt64(2),
		}},
	}}}

	t.Run("explicit quiet capture passes", func(t *testing.T) {
		require.Empty(t, consoleCaptureFinding(quiet))
	})

	t.Run("console error fails with step context without copying page text", func(t *testing.T) {
		timeline := protoCloneTimeline(quiet)
		timeline.Entries[0].Aggregates = &bastimeline.TimelineEntryAggregates{Artifacts: []*bastimeline.TimelineArtifact{{
			Type: basbase.ArtifactType_ARTIFACT_TYPE_CONSOLE_LOG,
			Payload: map[string]*commonv1.JsonValue{
				"level": {Kind: &commonv1.JsonValue_StringValue{StringValue: "error"}},
				"text":  {Kind: &commonv1.JsonValue_StringValue{StringValue: "private page data should remain in the artifact"}},
			},
		}}}
		finding := consoleCaptureFinding(timeline)
		require.Contains(t, finding, "browser console error")
		require.Contains(t, finding, `step "open-week"`)
		require.NotContains(t, finding, "private page data")
	})

	t.Run("missing per-step receipt fails closed", func(t *testing.T) {
		timeline := &bastimeline.ExecutionTimeline{Entries: []*bastimeline.TimelineEntry{{NodeId: protoString("unobserved-step")}}}
		finding := consoleCaptureFinding(timeline)
		require.Contains(t, finding, "receipt missing")
		require.Contains(t, finding, `step "unobserved-step"`)
	})

	t.Run("warnings are not console errors", func(t *testing.T) {
		timeline := protoCloneTimeline(quiet)
		timeline.Entries[0].Aggregates = &bastimeline.TimelineEntryAggregates{Artifacts: []*bastimeline.TimelineArtifact{{
			Type: basbase.ArtifactType_ARTIFACT_TYPE_CONSOLE_LOG,
			Payload: map[string]*commonv1.JsonValue{
				"level": {Kind: &commonv1.JsonValue_StringValue{StringValue: "warning"}},
			},
		}}}
		require.Empty(t, consoleCaptureFinding(timeline))
	})

	t.Run("no steps is not treated as quiet", func(t *testing.T) {
		require.True(t, strings.Contains(consoleCaptureFinding(&bastimeline.ExecutionTimeline{}), "no timeline steps"))
	})
}

func TestNetworkCaptureVerdict(t *testing.T) {
	quiet := &bastimeline.ExecutionTimeline{Entries: []*bastimeline.TimelineEntry{{
		NodeId: protoString("open-week"),
		Telemetry: &basdomain.ActionTelemetry{NetworkEventArtifact: &basdomain.TelemetryArtifact{
			ArtifactId: "quiet-capture", ContentType: "application/json", SizeBytes: protoInt64(2),
		}},
	}}}

	t.Run("explicit quiet capture passes", func(t *testing.T) {
		require.Empty(t, networkCaptureFinding(quiet))
	})

	t.Run("unsuccessful response includes safe step, method, path and status", func(t *testing.T) {
		timeline := protoCloneTimeline(quiet)
		timeline.Entries[0].Aggregates = &bastimeline.TimelineEntryAggregates{Artifacts: []*bastimeline.TimelineArtifact{{
			Type: basbase.ArtifactType_ARTIFACT_TYPE_NETWORK_EVENT,
			Payload: map[string]*commonv1.JsonValue{
				"type":   {Kind: &commonv1.JsonValue_StringValue{StringValue: "response"}},
				"method": {Kind: &commonv1.JsonValue_StringValue{StringValue: "GET"}},
				"url":    {Kind: &commonv1.JsonValue_StringValue{StringValue: "http://localhost:5173/api/v1/rpc/canary?token=private"}},
				"status": {Kind: &commonv1.JsonValue_IntValue{IntValue: 404}},
				"ok":     {Kind: &commonv1.JsonValue_BoolValue{BoolValue: false}},
			},
		}}}
		finding := networkCaptureFinding(timeline)
		require.Contains(t, finding, "unsuccessful network event")
		require.Contains(t, finding, `step "open-week"`)
		require.Contains(t, finding, "GET /api/v1/rpc/canary (HTTP 404)")
		require.NotContains(t, finding, "token=private")
	})

	t.Run("failed request is detected and successful response is ignored", func(t *testing.T) {
		timeline := protoCloneTimeline(quiet)
		timeline.Entries[0].Aggregates = &bastimeline.TimelineEntryAggregates{Artifacts: []*bastimeline.TimelineArtifact{{
			Type: basbase.ArtifactType_ARTIFACT_TYPE_NETWORK_EVENT,
			Payload: map[string]*commonv1.JsonValue{
				"type":   {Kind: &commonv1.JsonValue_StringValue{StringValue: "response"}},
				"url":    {Kind: &commonv1.JsonValue_StringValue{StringValue: "https://nooch.local/api/v1/rpc/ok"}},
				"status": {Kind: &commonv1.JsonValue_IntValue{IntValue: 204}},
				"ok":     {Kind: &commonv1.JsonValue_BoolValue{BoolValue: true}},
			},
		}, {
			Type: basbase.ArtifactType_ARTIFACT_TYPE_NETWORK_EVENT,
			Payload: map[string]*commonv1.JsonValue{
				"type":    {Kind: &commonv1.JsonValue_StringValue{StringValue: "failure"}},
				"method":  {Kind: &commonv1.JsonValue_StringValue{StringValue: "POST"}},
				"url":     {Kind: &commonv1.JsonValue_StringValue{StringValue: "https://nooch.local/api/v1/rpc/interrupted"}},
				"failure": {Kind: &commonv1.JsonValue_StringValue{StringValue: "private low-level detail"}},
			},
		}}}
		finding := networkCaptureFinding(timeline)
		require.Contains(t, finding, "POST /api/v1/rpc/interrupted (request failed)")
		require.NotContains(t, finding, "private low-level detail")
	})

	t.Run("missing per-step receipt fails closed", func(t *testing.T) {
		timeline := &bastimeline.ExecutionTimeline{Entries: []*bastimeline.TimelineEntry{{NodeId: protoString("unobserved-step")}}}
		finding := networkCaptureFinding(timeline)
		require.Contains(t, finding, "receipt missing")
		require.Contains(t, finding, `step "unobserved-step"`)
	})

	t.Run("no steps is not treated as quiet", func(t *testing.T) {
		require.Contains(t, networkCaptureFinding(&bastimeline.ExecutionTimeline{}), "no timeline steps")
	})
}

func protoString(value string) *string { return &value }
func protoInt64(value int64) *int64    { return &value }

func protoCloneTimeline(timeline *bastimeline.ExecutionTimeline) *bastimeline.ExecutionTimeline {
	cloned := &bastimeline.ExecutionTimeline{Entries: make([]*bastimeline.TimelineEntry, 0, len(timeline.GetEntries()))}
	for _, entry := range timeline.GetEntries() {
		copy := *entry
		if entry.Telemetry != nil {
			telemetry := *entry.Telemetry
			copy.Telemetry = &telemetry
		}
		cloned.Entries = append(cloned.Entries, &copy)
	}
	return cloned
}
