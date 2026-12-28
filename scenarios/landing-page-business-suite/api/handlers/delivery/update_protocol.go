package delivery

import (
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
	internal "landing-page-business-suite-api/internal/delivery"
)

func ManifestFilenameToPlatform(filename string) string {
	switch filename {
	case "latest.yml":
		return "windows"
	case "latest-mac.yml":
		return "mac"
	case "latest-linux.yml":
		return "linux"
	default:
		return ""
	}
}

func ChannelToVariantKey(channel string) string {
	if channel == "stable" || channel == "" {
		return "default"
	}
	return channel
}

func BuildElectronManifest(artifact *internal.Artifact, releaseNotes string, binding ...string) ([]byte, error) {
	return buildManifest(artifact, releaseNotes, 0, binding...)
}
func buildManifest(artifact *internal.Artifact, releaseNotes string, trialID int64, binding ...string) ([]byte, error) {
	channel, appKey := "stable", artifact.AppKey
	if len(binding) > 0 && binding[0] != "" {
		channel = binding[0]
	}
	if len(binding) > 1 && binding[1] != "" {
		appKey = binding[1]
	}
	identity := map[string]string{"applicationKey": appKey, "channel": channel, "platform": artifact.Platform, "artifactRef": "sha512:" + artifact.SHA512}
	if architecture, _ := artifact.Metadata["architecture"].(string); strings.TrimSpace(architecture) != "" {
		identity["architecture"] = strings.TrimSpace(architecture)
	}
	filename := artifact.OriginalFilename
	if trialID > 0 {
		identity["trialId"] = strconv.FormatInt(trialID, 10)
		filename = "trial-" + identity["trialId"] + "-" + filename
	}
	manifest := map[string]any{
		"version": artifact.ReleaseVersion, "path": filename, "sha512": artifact.SHA512,
		"releaseDate": artifact.UpdatedAt.UTC().Truncate(time.Second), "vrooli": identity,
		"files": []map[string]any{{"url": filename, "sha512": artifact.SHA512, "size": artifact.SizeBytes}},
	}
	if releaseNotes != "" {
		manifest["releaseNotes"] = releaseNotes
	}
	return yaml.Marshal(manifest)
}
