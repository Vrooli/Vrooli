package screenrecording

import (
	"context"
	"os/exec"

	"github.com/vrooli/api-core/windowsevidence"
)

// MediaInspection is the shared producer-side integrity record for a video.
type MediaInspection = windowsevidence.MediaInspection

// mediaCommand is a seam for deterministic tests without replacing ffmpeg in
// production. It is intentionally package-local: callers use InspectVideo.
var mediaCommand = exec.CommandContext

// InspectVideo validates that path is a decodable, non-empty MP4 recording and
// rejects the blank/static desktop regression through a bounded frame sample.
func InspectVideo(ctx context.Context, path string) (MediaInspection, error) {
	return windowsevidence.InspectVideoWith(ctx, path, mediaCommand)
}

func usefulFrames(output string) bool { return windowsevidence.UsefulFrames(output) }
