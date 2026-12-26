package executionwriter

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func TestBuildResultManifestPayloadUsesStableFallbackWithoutTimeline(t *testing.T) {
	executionID := uuid.New()
	payload, err := buildResultManifestPayload(executionID, &ExecutionResultData{WorkflowID: "workflow-1"}, nil)
	require.NoError(t, err)
	var entry bastimeline.ExecutionTimeline
	require.NoError(t, protojson.Unmarshal(payload, &entry))
	require.Equal(t, executionID.String(), entry.ExecutionId)
	require.Equal(t, "workflow-1", entry.WorkflowId)
}

func TestResultManifestPreservesTimelineWhileOmittingArtifactPayloads(t *testing.T) {
	id := uuid.New()
	source := &executionTimelineData{pb: &bastimeline.ExecutionTimeline{ExecutionId: id.String(), Entries: []*bastimeline.TimelineEntry{{
		Id: "entry", Aggregates: &bastimeline.TimelineEntryAggregates{Artifacts: []*bastimeline.TimelineArtifact{{Id: "durable", Payload: map[string]*commonv1.JsonValue{
			"value": {Kind: &commonv1.JsonValue_StringValue{StringValue: strings.Repeat("capture", 1024)}},
		}}}},
	}}}}
	before := proto.Clone(source.pb)
	encoded, err := buildResultManifestPayload(id, nil, source)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "capture")
	require.NotContains(t, string(encoded), "artifacts")
	require.NotContains(t, string(encoded), "timeline_frames")
	require.Contains(t, string(encoded), "entry")
	require.True(t, proto.Equal(before, source.pb), "manifest projection cannot alter full timeline evidence")
}

func BenchmarkResultManifestProjection(b *testing.B) {
	id := uuid.New()
	timeline := &executionTimelineData{pb: &bastimeline.ExecutionTimeline{ExecutionId: id.String()}}
	for i := 0; i < 10; i++ {
		timeline.pb.Entries = append(timeline.pb.Entries, &bastimeline.TimelineEntry{Id: "entry", Aggregates: &bastimeline.TimelineEntryAggregates{
			Artifacts: []*bastimeline.TimelineArtifact{{Id: "dom", Payload: map[string]*commonv1.JsonValue{
				"html": {Kind: &commonv1.JsonValue_StringValue{StringValue: strings.Repeat("<div>capture</div>", 32768)}},
			}}},
		}})
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := buildResultManifestPayload(id, nil, timeline); err != nil {
			b.Fatal(err)
		}
	}
}
