package windowsevidence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	defaultMaxManifestBytes  = 1 << 20
	defaultMaxRecordingBytes = int64(8) << 30
	mediaDurationToleranceMs = int64(2000)
)

var (
	scenarioPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,63}$`)
	runIDPattern         = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,63}$`)
	recordingIDPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,63}$`)
	rolePattern          = regexp.MustCompile(`^[a-z][a-z0-9_]{1,39}$`)
	recordingPathPattern = regexp.MustCompile(`^recordings/[a-z0-9][a-z0-9._-]{0,95}\.mp4$`)
	sha256Pattern        = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
	buildPattern         = regexp.MustCompile(`^[0-9]{4,6}$`)
)

// ValidScenario reports whether value is an accepted lowercase scenario id.
func ValidScenario(value string) bool { return scenarioPattern.MatchString(value) }

// ValidRunID reports whether value is an accepted lowercase pack run id.
func ValidRunID(value string) bool { return runIDPattern.MatchString(value) }

// ValidRecordingPath reports whether name is an allowlisted pack member path.
func ValidRecordingPath(name string) bool { return recordingPathPattern.MatchString(name) }

// DecodePack strictly decodes and validates evidence.json bytes. Callers still
// need Verifier.VerifyDir for file hashes and measured media.
func DecodePack(raw []byte) (Pack, error) {
	var pack Pack
	if err := DecodeStrictJSONLimit(raw, int(defaultMaxManifestBytes), &pack); err != nil {
		return Pack{}, fmt.Errorf("decode evidence.json: %w", err)
	}
	if err := validatePack(&pack); err != nil {
		return Pack{}, err
	}
	return pack, nil
}

// Inspector matches InspectVideo and is injectable so media failures can be
// tested without replacing production ffprobe checks.
type Inspector func(context.Context, string) (MediaInspection, error)

// Verifier checks a pack directory before any capture is persisted.
type Verifier struct {
	Inspect           Inspector
	MaxManifestBytes  int64
	MaxRecordingBytes int64
}

// DefaultVerifier uses the same ffprobe/sampled-frame integrity owner as the
// rest of scenario-to-desktop's video evidence.
func DefaultVerifier() Verifier {
	return Verifier{
		Inspect:           InspectVideo,
		MaxManifestBytes:  defaultMaxManifestBytes,
		MaxRecordingBytes: defaultMaxRecordingBytes,
	}
}

func (v Verifier) withDefaults() Verifier {
	if v.Inspect == nil {
		v.Inspect = InspectVideo
	}
	if v.MaxManifestBytes <= 0 {
		v.MaxManifestBytes = defaultMaxManifestBytes
	}
	if v.MaxRecordingBytes <= 0 {
		v.MaxRecordingBytes = defaultMaxRecordingBytes
	}
	return v
}

// VerifiedRecording is a recording that passed manifest, file-hash and media
// checks. SourcePath stays controller-local and is never persisted in evidence.
type VerifiedRecording struct {
	Recording  Recording
	Media      MediaInspection
	SourcePath string
}

// Verification is the complete checked pack plus measured media.
type Verification struct {
	Pack       Pack
	PackSHA256 string
	Recordings []VerifiedRecording
}

// VerifyDir validates evidence.json and each referenced recording in dir.
func (v Verifier) VerifyDir(ctx context.Context, dir string) (*Verification, error) {
	v = v.withDefaults()
	if strings.TrimSpace(dir) == "" {
		return nil, fmt.Errorf("evidence pack directory is required")
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("evidence pack directory is not readable")
	}
	manifestPath := filepath.Join(dir, "evidence.json")
	manifestInfo, err := os.Lstat(manifestPath)
	if err != nil || !manifestInfo.Mode().IsRegular() || manifestInfo.Size() <= 0 || manifestInfo.Size() > v.MaxManifestBytes {
		return nil, fmt.Errorf("evidence.json must be a bounded regular file")
	}
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("read evidence.json: %w", err)
	}
	pack, err := DecodePack(raw)
	if err != nil {
		return nil, err
	}

	packDigest := fmt.Sprintf("sha256:%x", sha256.Sum256(raw))
	seenIDs := make(map[string]struct{}, len(pack.Recordings))
	seenPaths := make(map[string]struct{}, len(pack.Recordings))
	seenHashes := make(map[string]struct{}, len(pack.Recordings))
	seenKinds := make(map[string]struct{}, len(pack.Recordings))
	hasInstall := false
	verified := make([]VerifiedRecording, 0, len(pack.Recordings))
	for _, recording := range pack.Recordings {
		if _, exists := seenIDs[recording.ID]; exists {
			return nil, fmt.Errorf("recording id %q is duplicated", recording.ID)
		}
		seenIDs[recording.ID] = struct{}{}
		if _, exists := seenKinds[recording.Kind]; exists {
			return nil, fmt.Errorf("recording kind %q is duplicated; use one recording per lifecycle phase", recording.Kind)
		}
		seenKinds[recording.Kind] = struct{}{}
		if _, exists := seenPaths[recording.Path]; exists {
			return nil, fmt.Errorf("recording path %q is duplicated", recording.Path)
		}
		seenPaths[recording.Path] = struct{}{}
		if recording.Kind == KindInstall {
			hasInstall = true
		}
		sourcePath, err := v.verifyRecording(ctx, dir, recording, seenHashes)
		if err != nil {
			return nil, err
		}
		media, err := v.Inspect(ctx, sourcePath)
		if err != nil {
			return nil, fmt.Errorf("recording %q media verification failed: %w", recording.ID, err)
		}
		if media.Width != recording.Width || media.Height != recording.Height {
			return nil, fmt.Errorf("recording %q dimensions differ from measured media", recording.ID)
		}
		if !media.UsefulFrame {
			return nil, fmt.Errorf("recording %q has no useful application frames", recording.ID)
		}
		if !strings.Contains(strings.ToLower(media.Container), "mp4") {
			return nil, fmt.Errorf("recording %q container is not MP4", recording.ID)
		}
		if media.DurationMs <= 0 || absInt64(media.DurationMs-recording.DurationMs) > mediaDurationToleranceMs {
			return nil, fmt.Errorf("recording %q duration differs from measured media", recording.ID)
		}
		verified = append(verified, VerifiedRecording{Recording: recording, Media: media, SourcePath: sourcePath})
	}
	if !hasInstall {
		return nil, fmt.Errorf("a continuous install recording is required")
	}
	return &Verification{Pack: pack, PackSHA256: packDigest, Recordings: verified}, nil
}

func (v Verifier) verifyRecording(ctx context.Context, dir string, recording Recording, seenHashes map[string]struct{}) (string, error) {
	if err := validateRecording(recording); err != nil {
		return "", err
	}
	rel := filepath.FromSlash(recording.Path)
	if !filepath.IsLocal(rel) || filepath.Clean(rel) != rel {
		return "", fmt.Errorf("recording %q path is not a clean pack-relative path", recording.ID)
	}
	path := filepath.Join(dir, rel)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("recording %q must be a regular file", recording.ID)
	}
	if info.Size() <= 0 || info.Size() > v.MaxRecordingBytes || info.Size() != recording.Bytes {
		return "", fmt.Errorf("recording %q byte count differs from the manifest", recording.ID)
	}
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open recording %q: %w", recording.ID, err)
	}
	hash := sha256.New()
	_, copyErr := io.Copy(hash, file)
	closeErr := file.Close()
	if copyErr != nil || closeErr != nil {
		return "", fmt.Errorf("hash recording %q: %v", recording.ID, copyErr)
	}
	actual := "sha256:" + hex.EncodeToString(hash.Sum(nil))
	if actual != recording.SHA256 {
		return "", fmt.Errorf("recording %q checksum does not match the manifest", recording.ID)
	}
	if _, duplicate := seenHashes[actual]; duplicate {
		return "", fmt.Errorf("recording %q reuses video bytes from another recording", recording.ID)
	}
	seenHashes[actual] = struct{}{}
	_ = ctx
	return path, nil
}

func validatePack(pack *Pack) error {
	if pack.SchemaVersion != SchemaVersion {
		return fmt.Errorf("unsupported schema_version %q", pack.SchemaVersion)
	}
	if !runIDPattern.MatchString(pack.RunID) {
		return fmt.Errorf("run_id must be a lowercase identifier of at most 64 characters")
	}
	if !scenarioPattern.MatchString(pack.Scenario) {
		return fmt.Errorf("scenario must be a lowercase identifier")
	}
	if !scenarioPattern.MatchString(pack.SyntheticProfile) {
		return fmt.Errorf("synthetic_profile must be an explicit lowercase profile label")
	}
	if !pack.Consent.OptIn || !pack.Consent.SyntheticProfileAcknowledged || !pack.Consent.NoSecretsAttested ||
		!pack.Consent.InteractiveSessionAttested || !pack.Consent.NoElevationAttested {
		return fmt.Errorf("all explicit consent and synthetic-profile attestations must be true")
	}
	if pack.OS.Family != "windows" || pack.OS.Version != "11" || pack.OS.Architecture != "x64" {
		return fmt.Errorf("evidence must come from a Windows 11 x64 guest")
	}
	if !buildPattern.MatchString(pack.OS.Build) {
		return fmt.Errorf("os.build must be a numeric Windows build")
	}
	if !safeText(pack.OS.Edition, 80) {
		return fmt.Errorf("os.edition must be a safe non-path label")
	}
	if pack.OS.DisplayVersion != "" && !safeText(pack.OS.DisplayVersion, 40) {
		return fmt.Errorf("os.display_version must be a safe non-path label")
	}
	if pack.Target != "windows-x64" {
		return fmt.Errorf("target must be windows-x64")
	}
	if pack.Producer.Tool != RecorderToolID {
		return fmt.Errorf("producer.tool must be %q", RecorderToolID)
	}
	for name, value := range map[string]string{
		"producer.version":         pack.Producer.Version,
		"producer.ffmpeg_version":  pack.Producer.FFmpeg,
		"producer.ffprobe_version": pack.Producer.FFprobe,
	} {
		if !safeText(value, 200) {
			return fmt.Errorf("%s must be a safe non-path label", name)
		}
	}
	if (pack.Subject == "") != (pack.CaseSHA256 == "") {
		return fmt.Errorf("subject and case_sha256 must be supplied together")
	}
	if pack.Subject != "" && (!scenarioPattern.MatchString(pack.Subject) || !sha256Pattern.MatchString(pack.CaseSHA256)) {
		return fmt.Errorf("subject and case_sha256 must be a lowercase subject and digest")
	}
	switch pack.HostKind {
	case "":
	case HostKindDisposableLab:
	case HostKindOwnerLaptop:
		if pack.Subject == "" || pack.CaseSHA256 == "" {
			return fmt.Errorf("owner_laptop pack must bind subject and case_sha256 to the approved case")
		}
	default:
		return fmt.Errorf("unsupported host_kind %q", pack.HostKind)
	}
	if len(pack.Recordings) == 0 || len(pack.Recordings) > 16 {
		return fmt.Errorf("evidence pack must contain between 1 and 16 recordings")
	}
	seenIDs := make(map[string]struct{}, len(pack.Recordings))
	seenKinds := make(map[string]struct{}, len(pack.Recordings))
	seenPaths := make(map[string]struct{}, len(pack.Recordings))
	seenHashes := make(map[string]struct{}, len(pack.Recordings))
	releaseDigests := map[string]string{}
	restoreDigest := ""
	hasInstall := false
	for _, recording := range pack.Recordings {
		if _, exists := seenIDs[recording.ID]; exists {
			return fmt.Errorf("recording id %q is duplicated", recording.ID)
		}
		seenIDs[recording.ID] = struct{}{}
		if _, exists := seenKinds[recording.Kind]; exists {
			return fmt.Errorf("recording kind %q is duplicated; use one recording per lifecycle phase", recording.Kind)
		}
		seenKinds[recording.Kind] = struct{}{}
		if _, exists := seenPaths[recording.Path]; exists {
			return fmt.Errorf("recording path %q is duplicated", recording.Path)
		}
		seenPaths[recording.Path] = struct{}{}
		if err := validateRecording(recording); err != nil {
			return err
		}
		if pack.HostKind == HostKindOwnerLaptop && recording.CaptureMode != OwnedWindowCaptureMode {
			return fmt.Errorf("owner_laptop recording %q must carry capture_mode %q, not generic desktop capture", recording.ID, OwnedWindowCaptureMode)
		}
		if _, exists := seenHashes[recording.SHA256]; exists {
			return fmt.Errorf("recording %q reuses video bytes from another recording", recording.ID)
		}
		seenHashes[recording.SHA256] = struct{}{}
		if recording.Kind == KindInstall {
			hasInstall = true
		}
		if recording.Kind == KindInstall || recording.Kind == KindUpdate {
			releaseDigests[recording.Kind] = *recording.Release.ArtifactSHA256
		}
		if recording.Kind == KindRestore {
			for _, artifact := range recording.Artifacts {
				if artifact.Role == "restore_source" {
					restoreDigest = artifact.SHA256
				}
			}
		}
	}
	if !hasInstall {
		return fmt.Errorf("a continuous install recording is required")
	}
	if installDigest, ok := releaseDigests[KindInstall]; ok {
		if updateDigest, ok := releaseDigests[KindUpdate]; ok && updateDigest == installDigest {
			return fmt.Errorf("update artifact must be distinct from the installer")
		}
	}
	if restoreDigest != "" {
		for kind, digest := range releaseDigests {
			if digest == restoreDigest {
				return fmt.Errorf("restore source rollback image must be distinct from the %s release artifact", kind)
			}
		}
	}
	return nil
}

func validateRecording(recording Recording) error {
	if !recordingIDPattern.MatchString(recording.ID) {
		return fmt.Errorf("recording id must be a lowercase identifier")
	}
	if len(RequiredPhases(recording.Kind)) == 0 {
		return fmt.Errorf("recording %q has unsupported kind %q", recording.ID, recording.Kind)
	}
	if !recordingPathPattern.MatchString(recording.Path) {
		return fmt.Errorf("recording %q path must match recordings/<name>.mp4", recording.ID)
	}
	if !sha256Pattern.MatchString(recording.SHA256) {
		return fmt.Errorf("recording %q checksum must be a lowercase sha256 digest", recording.ID)
	}
	if recording.Bytes <= 0 || recording.DurationMs < 1000 || recording.Width < 640 || recording.Height < 360 ||
		recording.FPS < 1 || recording.FPS > 60 {
		return fmt.Errorf("recording %q has incomplete or implausible media dimensions", recording.ID)
	}
	if recording.CaptureMode == "" {
		if recording.ClipCount != 0 || len(recording.Discontinuities) != 0 {
			return fmt.Errorf("recording %q owned-window metadata requires capture_mode %q", recording.ID, OwnedWindowCaptureMode)
		}
		if !recording.Continuous {
			return fmt.Errorf("recording %q must be one continuous recording", recording.ID)
		}
		if recording.MarkerTimeBasis != MarkerTimeBasis {
			return fmt.Errorf("recording %q must state its phase marker time basis", recording.ID)
		}
	} else if recording.CaptureMode == OwnedWindowCaptureMode {
		if err := validateOwnedWindowMetadata(recording); err != nil {
			return err
		}
	} else {
		return fmt.Errorf("recording %q has unsupported capture_mode %q", recording.ID, recording.CaptureMode)
	}
	if err := validateRelease(recording.Release); err != nil {
		return fmt.Errorf("recording %q: %w", recording.ID, err)
	}
	if err := validatePhases(recording); err != nil {
		return err
	}
	return validateArtifacts(recording)
}

func validateOwnedWindowMetadata(recording Recording) error {
	if recording.MarkerTimeBasis != OwnedWindowMarkerTimeBasis {
		return fmt.Errorf("recording %q must state its owned-window phase marker time basis", recording.ID)
	}
	if recording.ClipCount < 1 || recording.ClipCount > 24 {
		return fmt.Errorf("recording %q owned-window clip_count must be between 1 and 24", recording.ID)
	}
	if recording.Continuous {
		if recording.ClipCount != 1 || len(recording.Discontinuities) != 0 {
			return fmt.Errorf("recording %q cannot claim continuity with multiple clips or discontinuities", recording.ID)
		}
		return nil
	}
	if recording.ClipCount < 2 || len(recording.Discontinuities) != recording.ClipCount-1 {
		return fmt.Errorf("recording %q non-continuous owned-window capture requires exactly one labelled discontinuity per extra clip", recording.ID)
	}
	last := int64(-1)
	for index, item := range recording.Discontinuities {
		if item.AtMs <= last || item.AtMs <= 0 || item.AtMs >= recording.DurationMs {
			return fmt.Errorf("recording %q owned-window discontinuity %d marker is outside the clip timeline", recording.ID, index)
		}
		if item.GapMs < 0 {
			return fmt.Errorf("recording %q owned-window discontinuity gap cannot be negative", recording.ID)
		}
		switch item.Reason {
		case "target_switched", "target_lost", "identity_ambiguous", "identity_lost", "security_prompt", "session_locked", "capture_restarted":
		default:
			return fmt.Errorf("recording %q has an unsupported owned-window discontinuity reason", recording.ID)
		}
		if !sha256Pattern.MatchString(item.FromSHA256) {
			return fmt.Errorf("recording %q discontinuity %d from_sha256 is missing or invalid", recording.ID, index)
		}
		if !sha256Pattern.MatchString(item.ToSHA256) {
			return fmt.Errorf("recording %q discontinuity %d to_sha256 is missing or invalid", recording.ID, index)
		}
		switch item.Reason {
		case "target_switched":
			if item.FromSHA256 == item.ToSHA256 {
				return fmt.Errorf("recording %q discontinuity %d target_switched must name two distinct approved executable digests", recording.ID, index)
			}
		case "capture_restarted":
			if item.FromSHA256 != item.ToSHA256 {
				return fmt.Errorf("recording %q discontinuity %d capture_restarted must keep the same executable digest", recording.ID, index)
			}
		}
		last = item.AtMs
	}
	return nil
}

func validateRelease(release Release) error {
	if !safeText(release.ID, 120) || !safeText(release.Version, 80) {
		return fmt.Errorf("release.id and release.version must be safe non-path labels")
	}
	if release.PriorVersion != "" && !safeText(release.PriorVersion, 80) {
		return fmt.Errorf("release.prior_version must be a safe non-path label")
	}
	if release.ArtifactSHA256 != nil && !sha256Pattern.MatchString(*release.ArtifactSHA256) {
		return fmt.Errorf("release.artifact_sha256 must be a lowercase sha256 digest")
	}
	return nil
}

func validatePhases(recording Recording) error {
	required := RequiredPhases(recording.Kind)
	if len(recording.Phases) != len(required) {
		return fmt.Errorf("recording %q must contain exactly the %s phases %s", recording.ID, recording.Kind, strings.Join(required, ","))
	}
	last := int64(-1)
	for i, phase := range recording.Phases {
		if phase.ID != required[i] {
			return fmt.Errorf("recording %q phase %d must be %q in the required order", recording.ID, i, required[i])
		}
		if i == 0 && phase.StartedMs != 0 {
			return fmt.Errorf("recording %q must start at the first phase", recording.ID)
		}
		if phase.StartedMs <= last || phase.StartedMs >= recording.DurationMs {
			return fmt.Errorf("recording %q phase %q marker is outside the continuous recording", recording.ID, phase.ID)
		}
		if !safeText(phase.Label, 120) {
			return fmt.Errorf("recording %q phase %q label must be a safe non-path label", recording.ID, phase.ID)
		}
		last = phase.StartedMs
	}
	return nil
}

func validateArtifacts(recording Recording) error {
	byRole := make(map[string]Artifact, len(recording.Artifacts))
	for _, artifact := range recording.Artifacts {
		if !rolePattern.MatchString(artifact.Role) {
			return fmt.Errorf("recording %q artifact role %q is invalid", recording.ID, artifact.Role)
		}
		if _, duplicate := byRole[artifact.Role]; duplicate {
			return fmt.Errorf("recording %q artifact role %q is duplicated", recording.ID, artifact.Role)
		}
		switch artifact.State {
		case "present":
			if !sha256Pattern.MatchString(artifact.SHA256) || artifact.Bytes <= 0 {
				return fmt.Errorf("recording %q present artifact %q requires a hash and positive size", recording.ID, artifact.Role)
			}
		case "absent":
			if artifact.SHA256 != "" || artifact.Bytes != 0 {
				return fmt.Errorf("recording %q absent artifact %q cannot carry a hash or size", recording.ID, artifact.Role)
			}
		default:
			return fmt.Errorf("recording %q artifact %q state must be present or absent", recording.ID, artifact.Role)
		}
		byRole[artifact.Role] = artifact
	}
	for _, requirement := range requiredArtifacts(recording.Kind) {
		artifact, ok := byRole[requirement.Role]
		if !ok || artifact.State != requirement.State {
			return fmt.Errorf("recording %q requires artifact %q in state %q", recording.ID, requirement.Role, requirement.State)
		}
	}
	if recording.Kind == KindRestore {
		source := byRole["restore_source"]
		saved := byRole["saved_work"]
		if source.SHA256 == "" || source.SHA256 != saved.SHA256 || source.Bytes != saved.Bytes {
			return fmt.Errorf("recording %q restore source and restored saved work hashes must match", recording.ID)
		}
	}
	releaseRole := releaseArtifactRole(recording.Kind)
	artifact, hasArtifact := byRole[releaseRole]
	if recording.Kind == KindUpdate {
		if recording.Release.PriorVersion == recording.Release.Version {
			return fmt.Errorf("recording %q update requires a distinct release.prior_version", recording.ID)
		}
	} else if recording.Release.PriorVersion != "" {
		return fmt.Errorf("recording %q must not carry release.prior_version", recording.ID)
	}
	switch recording.Kind {
	case KindInstall, KindUpdate:
		if recording.Release.ArtifactSHA256 == nil {
			return fmt.Errorf("recording %q release.artifact_sha256 is required", recording.ID)
		}
		if !hasArtifact || artifact.State != "present" || artifact.SHA256 != *recording.Release.ArtifactSHA256 {
			return fmt.Errorf("recording %q release artifact digest must match the %s witness", recording.ID, releaseRole)
		}
	default:
		if recording.Release.ArtifactSHA256 != nil {
			if !hasArtifact || artifact.State != "present" || artifact.SHA256 != *recording.Release.ArtifactSHA256 {
				return fmt.Errorf("recording %q release artifact digest must match the release_artifact witness", recording.ID)
			}
		}
	}
	return nil
}

// safeText rejects paths, control characters and secret-bearing labels from
// free-text metadata fields. It is a metadata guard, not pixel inspection.
func safeText(value string, maxBytes int) bool {
	if strings.TrimSpace(value) == "" || value != strings.TrimSpace(value) || len(value) > maxBytes || !utf8.ValidString(value) {
		return false
	}
	if strings.ContainsAny(value, `/\:`) || strings.Contains(value, "..") {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return false
		}
	}
	lower := strings.ToLower(value)
	for _, forbidden := range []string{"password", "passwd", "secret", "bearer", "api_key", "apikey", "access_token", "refresh_token", "private_key"} {
		if strings.Contains(lower, forbidden) {
			return false
		}
	}
	return true
}

func absInt64(value int64) int64 {
	if value < 0 {
		return -value
	}
	return value
}
