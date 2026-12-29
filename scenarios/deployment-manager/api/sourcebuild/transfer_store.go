package sourcebuild

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/api-core/identity"
)

const stageGrantTTL = time.Hour

type stageActor struct {
	Source  string `json:"source"`
	Subject string `json:"subject"`
	Account string `json:"account,omitempty"`
}

type stageGrant struct {
	SchemaVersion         string     `json:"schema_version"`
	Handle                string     `json:"handle"`
	ExecutionReviewSHA256 string     `json:"execution_review_sha256"`
	ArtifactSHA256        string     `json:"artifact_sha256"`
	ArtifactSizeBytes     int64      `json:"artifact_size_bytes"`
	EntryName             string     `json:"entry_name"`
	EntrySHA256           string     `json:"entry_sha256"`
	UnsignedEntrySHA256   string     `json:"unsigned_entry_sha256"`
	Scenario              string     `json:"scenario"`
	Version               string     `json:"version"`
	Target                string     `json:"target"`
	Platform              string     `json:"platform,omitempty"`
	Commit                string     `json:"commit"`
	ContentManifestSHA256 string     `json:"content_manifest_sha256"`
	ScenarioTreeSHA256    string     `json:"scenario_tree_sha256"`
	TreeSHA256            string     `json:"tree_sha256"`
	StartupProof          bool       `json:"startup_proof"`
	Actor                 stageActor `json:"actor"`
	CreatedAt             string     `json:"created_at"`
	ExpiresAt             string     `json:"expires_at"`
}

func currentStageActor(ctx context.Context) (stageActor, bool) {
	principal, ok := identity.PrincipalFromContext(ctx)
	if !ok || !principal.IsVerified() {
		return stageActor{}, false
	}
	subject := strings.TrimSpace(principal.Subject)
	if subject == "" {
		return stageActor{}, false
	}
	account := strings.TrimSpace(principal.CanonicalSubject)
	if account == "" {
		account = strings.TrimSpace(principal.OwnerSubject())
	}
	return stageActor{Source: string(principal.Source), Subject: subject, Account: account}, true
}

func (a stageActor) empty() bool {
	return strings.TrimSpace(a.Source) == "" && strings.TrimSpace(a.Subject) == "" && strings.TrimSpace(a.Account) == ""
}

func (a stageActor) matches(other stageActor) bool {
	return a == other && !a.empty()
}

func validStageHandle(handle string) bool {
	if !strings.HasPrefix(handle, "gitstage-") || len(handle) <= len("gitstage-") || len(handle) > 128 {
		return false
	}
	for _, r := range handle[len("gitstage-"):] {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

func newStageHandle() (string, error) {
	raw := make([]byte, 18)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return "gitstage-" + base64.RawURLEncoding.EncodeToString(raw), nil
}

func (s *Service) stageGrantPath(handle string) string {
	return filepath.Join(s.stateDir, "stage-handles", handle+".json")
}

func (s *Service) saveStageGrant(ctx context.Context, grant stageGrant) error {
	if ctx.Err() != nil {
		return newError(CodeBuildFailed, "source stage handoff was cancelled", ctx.Err())
	}
	dir := filepath.Join(s.stateDir, "stage-handles")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return newError(CodeBuildFailed, "create source stage handoff store failed", err)
	}
	grant.SchemaVersion = SchemaVersion
	raw, err := json.MarshalIndent(grant, "", "  ")
	if err != nil {
		return newError(CodeBuildFailed, "encode source stage handoff failed", err)
	}
	temp, err := os.CreateTemp(dir, ".stage-handle-*")
	if err != nil {
		return newError(CodeBuildFailed, "create source stage handoff failed", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0600); err != nil {
		temp.Close()
		return newError(CodeBuildFailed, "secure source stage handoff failed", err)
	}
	if _, err := temp.Write(append(raw, '\n')); err != nil {
		temp.Close()
		return newError(CodeBuildFailed, "write source stage handoff failed", err)
	}
	if err := temp.Close(); err != nil {
		return newError(CodeBuildFailed, "close source stage handoff failed", err)
	}
	if err := os.Rename(tempPath, s.stageGrantPath(grant.Handle)); err != nil {
		return newError(CodeBuildFailed, "publish source stage handoff failed", err)
	}
	return nil
}

func (s *Service) loadStageGrant(handle string) (stageGrant, error) {
	var grant stageGrant
	if !validStageHandle(handle) {
		return grant, newError(CodeInvalidRequest, "source stage handoff handle is invalid", nil)
	}
	usedPath := s.stageGrantPath(handle) + ".used"
	if _, err := os.Lstat(usedPath); err == nil {
		return grant, newError(CodeInvalidRequest, "source stage handoff is no longer available", nil)
	} else if !os.IsNotExist(err) {
		return grant, newError(CodeInvalidRequest, "source stage handoff state cannot be inspected", err)
	}
	raw, err := readRegularSmall(s.stageGrantPath(handle), 64<<10)
	if err != nil {
		if os.IsNotExist(err) {
			return grant, newError(CodeInvalidRequest, "source stage handoff is no longer available", nil)
		}
		return grant, newError(CodeInvalidRequest, "source stage handoff is unavailable", err)
	}
	if err := decodeStrict(raw, &grant); err != nil {
		return grant, newError(CodeInvalidRequest, "source stage handoff is damaged", err)
	}
	if grant.SchemaVersion != SchemaVersion || grant.Handle != handle || grant.ExecutionReviewSHA256 == "" ||
		grant.ArtifactSHA256 == "" || grant.EntryName != SignedEntryFileName || grant.Actor.empty() {
		return grant, newError(CodeInvalidRequest, "source stage handoff is incomplete", nil)
	}
	expires, err := time.Parse(time.RFC3339, grant.ExpiresAt)
	if err != nil || !s.currentTime().Before(expires) {
		return grant, newError(CodeReferenceChanged, "source stage handoff has expired; bind the signed release again", err)
	}
	return grant, nil
}

// claimStageGrant consumes the opaque handle exactly once. The exclusive marker
// makes a replayed transfer fail even when two requests race.
func (s *Service) claimStageGrant(handle string) error {
	path := s.stageGrantPath(handle)
	usedPath := path + ".used"
	file, err := os.OpenFile(usedPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		if os.IsExist(err) {
			return newError(CodeInvalidRequest, "source stage handoff has already been used", nil)
		}
		return newError(CodeInvalidRequest, "source stage handoff cannot be consumed", err)
	}
	closeErr := file.Close()
	removeErr := os.Remove(path)
	if closeErr != nil || removeErr != nil {
		return newError(CodeInvalidRequest, "source stage handoff cannot be consumed", errors.Join(closeErr, removeErr))
	}
	return nil
}

func (s *Service) issueStageGrant(ctx context.Context, actor stageActor, signedEntryDigest string, binding buildBinding, startupProof bool) (string, error) {
	handle, err := newStageHandle()
	if err != nil {
		return "", newError(CodeBuildFailed, "create source stage handoff handle failed", err)
	}
	now := s.currentTime().Truncate(time.Second)
	grant := stageGrant{
		SchemaVersion:         SchemaVersion,
		Handle:                handle,
		ExecutionReviewSHA256: binding.ExecutionReviewSHA256,
		ArtifactSHA256:        binding.ArchiveSHA256,
		ArtifactSizeBytes:     binding.ArchiveSize,
		EntryName:             SignedEntryFileName,
		EntrySHA256:           signedEntryDigest,
		UnsignedEntrySHA256:   binding.EntrySHA256,
		Scenario:              binding.Scenario,
		Version:               binding.Version,
		Target:                binding.Target,
		Platform:              binding.Platform,
		Commit:                binding.Commit,
		ContentManifestSHA256: binding.ContentManifestSHA256,
		ScenarioTreeSHA256:    binding.ScenarioTreeSHA256,
		TreeSHA256:            binding.TreeSHA256,
		StartupProof:          startupProof,
		Actor:                 actor,
		CreatedAt:             now.Format(time.RFC3339),
		ExpiresAt:             now.Add(stageGrantTTL).Format(time.RFC3339),
	}
	if err := s.saveStageGrant(ctx, grant); err != nil {
		return "", err
	}
	return handle, nil
}

func stageGrantMatchesBinding(grant stageGrant, binding buildBinding) bool {
	return grant.ExecutionReviewSHA256 == binding.ExecutionReviewSHA256 &&
		grant.ArtifactSHA256 == binding.ArchiveSHA256 &&
		grant.ArtifactSizeBytes == binding.ArchiveSize &&
		grant.UnsignedEntrySHA256 == binding.EntrySHA256 &&
		grant.Scenario == binding.Scenario &&
		grant.Version == binding.Version &&
		grant.Target == binding.Target &&
		grant.Platform == binding.Platform &&
		grant.Commit == binding.Commit &&
		grant.ContentManifestSHA256 == binding.ContentManifestSHA256 &&
		grant.ScenarioTreeSHA256 == binding.ScenarioTreeSHA256 &&
		grant.TreeSHA256 == binding.TreeSHA256 &&
		grant.StartupProof == binding.StartupProof
}
