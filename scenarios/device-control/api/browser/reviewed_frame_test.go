package browser

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	domain "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/domain"
	manifest "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/evidence"
	execution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	timeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/evidence"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/workflow"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/storage"
	"google.golang.org/protobuf/proto"
)

type frameSource struct {
	workflow.ExecutionService
	index  *database.ExecutionIndex
	pack   *manifest.ReplayPackage
	images []*execution.ExecutionScreenshot
}

type committedIndex struct{ index *database.ExecutionIndex }

func (f committedIndex) GetExecution(context.Context, uuid.UUID) (*database.ExecutionIndex, error) {
	return f.index, nil
}
func (f *frameSource) GetExecutionReplayPackage(context.Context, uuid.UUID) (*manifest.ReplayPackage, error) {
	return f.pack, nil
}
func (f *frameSource) GetExecutionScreenshots(context.Context, uuid.UUID) ([]*execution.ExecutionScreenshot, error) {
	return f.images, nil
}

func TestReviewedFrameRequiresUniqueLocalUnmodifiedEvidence(t *testing.T) {
	ctx := t.Context()
	local, err := storage.NewFileStorage(t.TempDir(), nil)
	require.NoError(t, err)
	id, artifact := uuid.New(), uuid.NewString()
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 64, 32))))
	shot, err := local.StoreScreenshot(ctx, id, "open", b.Bytes(), "image/png")
	require.NoError(t, err)
	d := evidence.Describe("screenshot", "image/png", b.Bytes(), nil)
	img := &domain.TimelineScreenshot{ArtifactId: artifact, Width: 64, Height: 32}
	pack, err := evidence.BuildReplayPackage(id.String(), "", nil, []evidence.ArtifactInput{{ID: artifact, Kind: "screenshot", MediaType: "image/png", SizeBytes: int64(b.Len()), SHA256: d.SHA256}},
		[]*timeline.TimelineEntry{{NodeId: proto.String("open"), Telemetry: &domain.ActionTelemetry{Screenshot: img}}}, evidence.ReplayPresentationInput{}, time.Now())
	require.NoError(t, err)
	img.Url = shot.URL
	fixture := &frameSource{index: &database.ExecutionIndex{ID: id, Status: database.ExecutionStatusCompleted}, pack: pack, images: []*execution.ExecutionScreenshot{{NodeId: "open", Screenshot: img}}}
	// Only the writer index is callable. Joining the public runner here
	// would block on this same review callback.
	owner := &StudioPrograms{ExecutionService: fixture, screenshots: local, frameIndex: committedIndex{fixture.index}}
	frame, err := owner.ReviewedFrame(ctx, id, "open")
	require.NoError(t, err)
	require.Equal(t, &evidence.ReviewedFrame{Bytes: b.Bytes(), Width: 64, Height: 32, ArtifactID: artifact, SHA256: d.SHA256}, frame)
	raw, err := json.Marshal(frame)
	require.NoError(t, err)
	require.JSONEq(t, "{}", string(raw))
	denied := func() {
		t.Helper()
		got, err := owner.ReviewedFrame(ctx, id, "open")
		require.ErrorIs(t, err, unavailableFrame)
		require.Nil(t, got)
	}
	owner.screenshots = nil
	denied()
	owner.screenshots = local
	fixture.index.Status = database.ExecutionStatusFailed
	denied()
	fixture.index.Status = database.ExecutionStatusCompleted
	fixture.index.AdhocProjectID = &id
	denied()
	fixture.index.AdhocProjectID = nil
	pack.Timeline = append(pack.Timeline, pack.Timeline[0])
	denied()
	pack.Timeline = pack.Timeline[:1]
	saved := pack.Evidence.Artifacts[0]
	saved.Classification = manifest.ContentClassification_CONTENT_CLASSIFICATION_SENSITIVE
	denied()
	saved.Classification = manifest.ContentClassification_CONTENT_CLASSIFICATION_INTERNAL
	saved.Sha256 = strings.Repeat("0", 64)
	denied()
	saved.Sha256 = d.SHA256
	img.Url = "https://private.invalid/remote.png"
	denied()
	img.Url = strings.Replace(shot.URL, id.String(), uuid.NewString(), 1)
	denied()
	img.Url = shot.URL
	require.NoError(t, os.Remove(shot.Path))
	denied()
}
