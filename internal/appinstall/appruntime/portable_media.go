package appruntime

import (
	"context"
	goruntime "runtime"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/internal/hostreq"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	vrooliruntime "github.com/vrooli/vrooli/internal/runtime"
	"github.com/vrooli/vrooli/internal/scenario"
)

var (
	resolvePortableMediaForApp = vrooliruntime.ResolvePortableMedia
	portableMediaPlatform      = func() (string, string) { return goruntime.GOOS, goruntime.GOARCH }
)

// applyPortableMedia narrows an app's declared host requirements when its
// explicit generic ffmpeg/ffprobe declarations are satisfied by a configured
// system tool or the verified portable Windows pair. It never installs and
// never changes an unrelated app's requirements.
func (r runtime) applyPortableMedia(ctx context.Context, app scenario.Scenario, declared hostreq.Resolution) (hostreq.Resolution, error) {
	goos, goarch := portableMediaPlatform()
	resolution, err := resolvePortableMediaForApp(ctx, vrooliruntime.PortableMediaRequest{
		Home:         r.home,
		OS:           goos,
		Arch:         goarch,
		Environment:  "",
		When:         []string{"develop", "start"},
		Declarations: app.Manifest.HostTools,
		SystemTool:   vrooliruntime.SystemToolLookup(app.Manifest.Environment),
	})
	if err != nil {
		return declared, err
	}
	satisfied := resolution.SatisfiedTools()
	if len(satisfied) == 0 {
		return declared, nil
	}
	filtered := declared
	filtered.Tools = make([]hostreqspec.ResolvedRequirement, 0, len(declared.Tools))
	for _, tool := range declared.Tools {
		if tool.Kind == hostreqspec.KindTool && slices.Contains(satisfied, strings.ToLower(strings.TrimSpace(tool.Name))) {
			continue
		}
		filtered.Tools = append(filtered.Tools, tool)
	}
	return filtered, nil
}
