package rendererprofile

import (
	blenderrenderer "github.com/vrooli/vrooli/internal/tools/blender-renderer"
	ffmpegvideo "github.com/vrooli/vrooli/internal/tools/ffmpeg-video"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

// PinnedDeclaration exposes the finite package identity to release builders.
// It is derived from the same owners used by Resolve; callers cannot provide
// their own profile hashes or install paths.
func PinnedDeclaration(selector string) (resourcedeployment.ToolProfilePackage, string, bool) {
	switch selector {
	case resourcedeployment.BlenderToolID:
		artifact := blenderrenderer.PinnedArtifact()
		return resourcedeployment.ToolProfilePackage{ToolID: resourcedeployment.BlenderToolID, ProfileID: artifact.ProfileID, OS: "linux", Architecture: "amd64", TreeSHA256: artifact.TreeSHA256}, blenderrenderer.ToolName, true
	case resourcedeployment.FFmpegToolID:
		artifact := ffmpegvideo.PinnedArtifact()
		return resourcedeployment.ToolProfilePackage{ToolID: resourcedeployment.FFmpegToolID, ProfileID: artifact.ProfileID, OS: "linux", Architecture: "amd64", TreeSHA256: ffmpegvideo.TreeSHA256}, resourcedeployment.FFmpegToolID, true
	default:
		return resourcedeployment.ToolProfilePackage{}, "", false
	}
}
