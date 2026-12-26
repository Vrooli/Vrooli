package rendererprofile

import (
	"github.com/vrooli/vrooli/packages/resource-deployment"
	"testing"
)

func TestRendererPackageIdentity(t *testing.T) {
	var profiles []resourcedeployment.ToolProfilePackage
	for selector, name := range map[string]string{"blender": "blender-renderer", "ffmpeg-video": "ffmpeg-video"} {
		p, owner, ok := PinnedDeclaration(selector)
		if !ok || p.ToolID != selector || owner != name || p.OS != "linux" || p.Architecture != "amd64" {
			t.Fatalf("invalid package %+v, owner %q", p, owner)
		}
		profiles = append(profiles, p)
	}
	if err := resourcedeployment.ValidateToolProfiles(profiles); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := PinnedDeclaration("../blender"); ok {
		t.Fatal("accepted path selector")
	}
}
