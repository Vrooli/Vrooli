package gitsource

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
)

type reviewRecord struct {
	Handle         string          `json:"handle"`
	Request        ProducerRequest `json:"request"`
	RepositoryKind string          `json:"repository_kind"`
	ReviewSHA256   string          `json:"review_sha256"`
	Requirements   []Requirement   `json:"requirements,omitempty"`
	Trust          string          `json:"trust,omitempty"`
	Isolation      string          `json:"isolation,omitempty"`
	CreatedAt      string          `json:"created_at"`
	ExpiresAt      string          `json:"expires_at"`
	ActorSource    string          `json:"actor_source,omitempty"`
	ActorSubject   string          `json:"actor_subject,omitempty"`
}

type packageRecord struct {
	Handle        string `json:"handle"`
	AppID         string `json:"app_id"`
	Version       string `json:"version"`
	ReviewSHA256  string `json:"review_sha256"`
	ArtifactSHA   string `json:"artifact_sha256"`
	ArtifactSize  int64  `json:"artifact_size"`
	EntryName     string `json:"entry_name"`
	EntrySHA256   string `json:"entry_sha256"`
	StartupProof  bool   `json:"startup_proof"`
	StartupSHA256 string `json:"startup_sha256,omitempty"`
	StageDir      string `json:"stage_dir"`
	CreatedAt     string `json:"created_at"`
	ExpiresAt     string `json:"expires_at"`
	ActorSource   string `json:"actor_source,omitempty"`
	ActorSubject  string `json:"actor_subject,omitempty"`
}

func opaqueID(prefix string) (string, error) {
	raw := make([]byte, 18)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return prefix + base64.RawURLEncoding.EncodeToString(raw), nil
}

func validHandle(handle, prefix string) bool {
	if !strings.HasPrefix(handle, prefix) || len(handle) > 128 {
		return false
	}
	for _, r := range handle[len(prefix):] {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' && r != '_' {
			return false
		}
	}
	return len(handle) > len(prefix)
}

func actorOf(ctx context.Context) (string, string) {
	principal, ok := identity.PrincipalFromContext(ctx)
	if !ok || !principal.IsVerified() || strings.TrimSpace(principal.Subject) == "" {
		return "", ""
	}
	return string(principal.Source), strings.TrimSpace(principal.Subject)
}

func actorMatches(ctx context.Context, source, subject string) bool {
	if strings.TrimSpace(source) == "" && strings.TrimSpace(subject) == "" {
		return true
	}
	currentSource, currentSubject := actorOf(ctx)
	return currentSource == source && currentSubject == subject
}

func (s *Service) stateRoot(ctx context.Context) (string, error) {
	var (
		root string
		err  error
	)
	if s.StateDir != nil {
		root, err = s.StateDir(ctx)
	} else {
		root, err = installation.StateDir(ctx)
	}
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(root) == "" {
		return "", errors.New("source state directory is unavailable")
	}
	return filepath.Join(filepath.Clean(root), "gitsource"), nil
}

func (s *Service) writeJSON(path string, value any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	temp, err := os.CreateTemp(dir, ".tmp-")
	if err != nil {
		return err
	}
	name := temp.Name()
	if err := temp.Chmod(0600); err != nil {
		_ = temp.Close()
		_ = os.Remove(name)
		return err
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := temp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	return os.Rename(name, path)
}

func readJSON[T any](path string) (T, error) {
	var value T
	data, err := os.ReadFile(path)
	if err != nil {
		return value, err
	}
	if err := json.Unmarshal(data, &value); err != nil {
		return value, err
	}
	return value, nil
}

func (s *Service) saveReview(ctx context.Context, record reviewRecord) error {
	root, err := s.stateRoot(ctx)
	if err != nil {
		return err
	}
	return s.writeJSON(filepath.Join(root, "reviews", record.Handle+".json"), record)
}

func (s *Service) loadReview(ctx context.Context, handle string) (reviewRecord, error) {
	if !validHandle(handle, "gitreview-") {
		return reviewRecord{}, refuse("invalid_argument", "That source review is not one we made. Ask for it again.")
	}
	root, err := s.stateRoot(ctx)
	if err != nil {
		return reviewRecord{}, refuse("unavailable", "The source review cannot be read on this computer.")
	}
	record, err := readJSON[reviewRecord](filepath.Join(root, "reviews", handle+".json"))
	if err != nil || record.Handle != handle || record.Request.Scenario == "" {
		return reviewRecord{}, refuse("invalid_argument", "That source review is not one we made. Ask for it again.")
	}
	expires, err := time.Parse(time.RFC3339, record.ExpiresAt)
	if err != nil || !s.now().Before(expires) {
		return reviewRecord{}, refuse("aborted", "That source review has expired. Review the source again.")
	}
	if !actorMatches(ctx, record.ActorSource, record.ActorSubject) {
		return reviewRecord{}, refuse("permission_denied", "That source review belongs to another person. Review it again.")
	}
	return record, nil
}

func (s *Service) savePackage(ctx context.Context, record packageRecord) error {
	root, err := s.stateRoot(ctx)
	if err != nil {
		return err
	}
	return s.writeJSON(filepath.Join(root, "packages", record.Handle+".json"), record)
}

func (s *Service) loadPackage(ctx context.Context, handle string) (packageRecord, error) {
	if !validHandle(handle, "gitpkg-") {
		return packageRecord{}, refuse("invalid_argument", "That built package is not one we made. Build the source again.")
	}
	root, err := s.stateRoot(ctx)
	if err != nil {
		return packageRecord{}, refuse("unavailable", "The built package cannot be read on this computer.")
	}
	record, err := readJSON[packageRecord](filepath.Join(root, "packages", handle+".json"))
	if err != nil || record.Handle != handle || record.AppID == "" || record.StageDir == "" {
		return packageRecord{}, refuse("invalid_argument", "That built package is not one we made. Build the source again.")
	}
	expires, err := time.Parse(time.RFC3339, record.ExpiresAt)
	if err != nil || !s.now().Before(expires) {
		return packageRecord{}, refuse("aborted", "That built package has expired. Build the source again.")
	}
	if !actorMatches(ctx, record.ActorSource, record.ActorSubject) {
		return packageRecord{}, refuse("permission_denied", "That built package belongs to another person. Build the source again.")
	}
	if !storedStageMatches(record.StageDir, record.ArtifactSHA, record.ArtifactSize, record.EntrySHA256, record.StartupProof, record.StartupSHA256) {
		return packageRecord{}, refuse("unavailable", "The verified package stage is no longer available or has changed. Build the source again.")
	}
	return record, nil
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func userError(format string, args ...any) error {
	return refuse("invalid_argument", fmt.Sprintf(format, args...))
}
