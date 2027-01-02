package lifecycle

import (
	"context"
	"fmt"
	"runtime"
	"strings"

	vrooliruntime "github.com/vrooli/vrooli/internal/runtime"
	"github.com/vrooli/vrooli/internal/scenario"
)

const portableMediaPathEnv = "VROOLI_INTERNAL_PORTABLE_MEDIA_PATH"

var (
	resolvePortableMediaForApp = vrooliruntime.ResolvePortableMedia
	portableMediaPlatform      = func() (string, string) { return runtime.GOOS, runtime.GOARCH }
)

// applyPortableMediaEnvironment resolves an app's explicit generic ffmpeg or
// ffprobe declarations once for this launch and gives only this app's process
// environment the verified portable bin directory. It never changes the host
// PATH or process-global environment. A required declared tool without either a
// configured system tool or the verified portable pair blocks the launch.
func (r *Runner) applyPortableMediaEnvironment(ctx context.Context, item scenario.Scenario, env map[string]string) error {
	whens := []string{"develop"}
	if carriesBuilds(item) {
		whens = []string{"start"}
	}
	goos, goarch := portableMediaPlatform()
	resolution, err := resolvePortableMediaForApp(ctx, vrooliruntime.PortableMediaRequest{
		Home:         r.Home,
		OS:           goos,
		Arch:         goarch,
		Environment:  r.environmentProfile(),
		When:         whens,
		Declarations: item.Manifest.HostTools,
		SystemTool:   vrooliruntime.SystemToolLookup(item.Manifest.Environment),
	})
	if err != nil {
		return fmt.Errorf("resolve portable media for scenario %s: %w", item.Slug, err)
	}
	if len(resolution.RequiredUnsatisfied) > 0 {
		return fmt.Errorf("scenario %s declares required media tools that neither a configured system tool nor the verified portable Windows FFmpeg pair provides: %s", item.Slug, strings.Join(resolution.RequiredUnsatisfied, ", "))
	}
	if resolution.UsesPortable() {
		if env == nil {
			return fmt.Errorf("scenario %s has no environment for verified portable FFmpeg", item.Slug)
		}
		env[portableMediaPathEnv] = resolution.BinDir
	}
	return nil
}
