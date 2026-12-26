package storage

import (
	"strings"

	"image-tools/internal/quarantine"
)

// Uploads have one destination. Jobs already queued with an older key
// still need the same protection and must finish without moving user data.
const InputDir = "inputs"
const InputPrefix = InputDir + "/"
const VideoPrefix = InputPrefix + "video-"

func HasVideoPrefix(key, prefix string) bool {
	legacy := "input/" + strings.TrimPrefix(prefix, InputPrefix)
	return strings.HasPrefix(key, prefix) || strings.HasPrefix(key, legacy)
}

// CanReadArtifact is shared by downloads and tool inputs. Only the review
// service may read held results. Staged video sources belong to the job.
func CanReadArtifact(key string) bool {
	normalized := strings.ToLower(key)
	return validateKey(key) == nil && !quarantine.IsKey(normalized) &&
		!HasVideoPrefix(normalized, VideoPrefix) && !strings.HasSuffix(normalized, ".meta")
}
