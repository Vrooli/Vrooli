package resources

import (
	"context"
	"io"

	resourceenv "github.com/vrooli/vrooli/internal/resources/env"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
)

// settleCutOffPasswordChange finishes a change of password that was cut off,
// once the service is up. The resource's own CLI does it, with the function and
// the lock it uses for the change itself. A start never fails for it.
func settleCutOffPasswordChange(ctx context.Context, controller *Controller, manifest ResourceManifest, stderr io.Writer) {
	if _, ok := manifestpkg.GeneratedServicePassword(manifest); !ok {
		return
	}
	// A store that cannot be read holds nothing anybody could settle now.
	if pending, err := resourceenv.PendingServicePassword(manifest); err != nil || pending == "" {
		return
	}
	command, err := controller.commandForResourceContext(ctx, manifest.Name, "content", "settle-password")
	if err == nil {
		// The owner handles the credentials. Keep its output out of service logs.
		err = command.Run()
	}
	if err != nil {
		_, _ = io.WriteString(stderr, "warning: "+manifest.Name+": a change of password was cut off and is not settled yet; run `resource-"+manifest.Name+" content settle-password`: "+err.Error()+"\n")
	}
}
