package storage

import (
	"fmt"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
)

// ArtifactInfo represents stored artifact information.
type ArtifactInfo struct {
	URL         string
	SizeBytes   int64
	SHA256      string
	ContentType string
	ObjectName  string
	Path        string
}

func artifactObjectName(executionID uuid.UUID, label string, ext string) string {
	safeLabel := filename(label, "artifact")
	if ext == "" {
		ext = ".bin"
	}
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	return fmt.Sprintf("artifacts/%s/%s-%s%s", executionID.String(), safeLabel, uuid.New().String(), ext)
}

func filename(value, fallback string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' {
			return r
		}
		return '-'
	}, value)
}

func artifactURL(objectName string) string {
	return artifactPrefix + objectName
}

// artifactType uses an explicit fallback first, then the path
// extension, and finally a bounded prefix sniff. Callers that need content
// type inference over file-backed artifacts share this policy.
func artifactType(filePath, fallback string, reader io.Reader) string {
	if fallback != "" {
		return fallback
	}
	ext := filepath.Ext(filePath)
	if ext != "" {
		if contentType := mime.TypeByExtension(ext); contentType != "" {
			return contentType
		}
	}
	return SniffContentType(reader)
}

// SniffContentType matches net/http's content-type detection using at most its
// documented 512-byte sample from the caller's stream.
func SniffContentType(reader io.Reader) string {
	header := make([]byte, 512)
	n, _ := reader.Read(header)
	if n == 0 {
		return ""
	}
	return http.DetectContentType(header[:n])
}

const artifactPrefix = "/api/v1/browser/artifacts/"

// LocalArtifactURL identifies a receipt the local retention owner can resolve.
func LocalArtifactURL(value string) bool {
	key, ok := strings.CutPrefix(value, artifactPrefix)
	return ok && readableObject(key, false)
}
