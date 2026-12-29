package delivery

import (
	"errors"
	"github.com/vrooli/api-core/desktopupdate"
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
	download := artifact.SHA512
	identity := map[string]any{"applicationKey": appKey, "channel": channel, "platform": artifact.Platform}
	if artifact.Platform == "windows" && artifact.ReleaseID != "" {
		receipt, err := artifact.WindowsPackage()
		if err != nil {
			return nil, err
		}
		if trialID != 0 || artifact.AppKey != appKey || artifact.Metadata["channel"] != channel {
			return nil, errors.New("Windows manifest differs from the approved destination")
		}
		download, err = desktopupdate.ElectronSHA512(download)
		if err != nil {
			return nil, err
		}
		inventory, err := receipt.Inventory(download)
		if err != nil {
			return nil, err
		}
		identity["releaseId"] = artifact.ReleaseID
		identity["candidateId"] = artifact.Metadata["candidate_id"]
		identity["targetId"] = receipt.TargetID
		identity["inventory"] = inventory
	}
	identity["artifactRef"] = "sha512:" + download
	if architecture, _ := artifact.Metadata["architecture"].(string); strings.TrimSpace(architecture) != "" {
		identity["architecture"] = strings.TrimSpace(architecture)
	}
	filename := artifact.OriginalFilename
	if trialID > 0 {
		id := strconv.FormatInt(trialID, 10)
		identity["trialId"] = id
		filename = "trial-" + id + "-" + filename
	}
	manifest := map[string]any{
		"version": artifact.ReleaseVersion, "path": filename, "sha512": download,
		"releaseDate": artifact.UpdatedAt.UTC().Truncate(time.Second), "vrooli": identity,
		"files": []map[string]any{{"url": filename, "sha512": download, "size": artifact.SizeBytes}},
	}
	if releaseNotes != "" {
		manifest["releaseNotes"] = releaseNotes
	}
	return yaml.Marshal(manifest)
}
