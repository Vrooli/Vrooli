package binaryfetch

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
)

func isDigest(value string) bool {
	if len(strings.TrimSpace(value)) != 64 {
		return false
	}
	_, err := hex.DecodeString(strings.TrimSpace(value))
	return err == nil
}

// Facts is the only input accepted by acquisition target selection. Keys are
// open-ended so adding a host capability does not require changing this
// contract or manifests that do not use the capability.
type Facts map[string]string

// BuildTimeFacts is the fact set available while producing a release. A
// release knows its selected operating system and architecture, but cannot
// know the GPU of the machine that will eventually run it.
var BuildTimeFacts = map[string]struct{}{
	"os":   {},
	"arch": {},
}

// KnownFactNames is the vocabulary accepted by acquisition predicates. Host
// facts are intentionally explicit: a misspelled key must fail validation,
// rather than silently selecting the portable fallback forever.
var KnownFactNames = map[string]struct{}{
	"os": {}, "arch": {},
	"accel.backends": {}, "accel.backend": {}, "accel.cuda_compute": {},
	"accel.vram_bytes": {}, "accel.vendor": {}, "gpu.cuda_compute": {},
	FactOperatorAccelPreference: {},
}

const FactOperatorAccelPreference = "operator.accel_preference"

// Acquisition declares how an executable or executable tree arrives on disk.
// It is deliberately independent from the artifact launch gate: target SHA256
// authenticates downloaded bytes, while the artifact declaration authenticates
// the bytes that will be executed.
type Acquisition struct {
	Kind       string              `json:"kind"`
	License    string              `json:"license,omitempty"`
	Targets    []AcquisitionTarget `json:"targets"`
	Provenance *Provenance         `json:"provenance,omitempty"`
}

type ComposeStep struct {
	Role    string `json:"role"`
	Kind    string `json:"kind"`
	Dest    string `json:"dest"`
	Source  string `json:"source,omitempty"`
	URL     string `json:"url,omitempty"`
	SHA256  string `json:"sha256,omitempty"`
	Archive string `json:"archive,omitempty"`
	// DownloadBytes is the exact compressed representation size for bounded
	// URL compose inputs. MaxExpandedBytes and MaxEntries bound extraction.
	DownloadBytes    int64    `json:"download_bytes,omitempty"`
	MaxExpandedBytes int64    `json:"max_expanded_bytes,omitempty"`
	MaxEntries       int64    `json:"max_entries,omitempty"`
	BinPath          string   `json:"bin_path,omitempty"`
	Mode             string   `json:"mode,omitempty"`
	Lockfile         string   `json:"lockfile,omitempty"`
	IndexURL         string   `json:"index_url,omitempty"`
	ExtraIndexURLs   []string `json:"extra_index_url,omitempty"`
	AllowSDists      bool     `json:"allow_sdists,omitempty"`
	// ModuleOnly omits installed wheel scripts. The service invokes Python modules.
	ModuleOnly bool `json:"module_only,omitempty"`
	// Wheels is the complete, platform-selected wheel catalog for python-wheels.
	// Each entry pins one exact wheel URL, compressed digest and byte ceiling;
	// indexes remain useful for development but do not qualify for admission.
	Wheels []WheelArtifact `json:"wheels,omitempty"`
}

// WheelArtifact is an exact archive input to a bounded python-wheels step.
// Catalog entries are consumed directly; the executor never resolves package
// names through an index during managed acquisition.
type WheelArtifact struct {
	URL              string `json:"url"`
	SHA256           string `json:"sha256"`
	DownloadBytes    int64  `json:"download_bytes"`
	MaxExpandedBytes int64  `json:"max_expanded_bytes"`
	MaxEntries       int64  `json:"max_entries"`
}

// ArchiveTarget converts a URL compose step to a tree fetch with its declared bounds.
func (s ComposeStep) ArchiveTarget() Target {
	return Target{
		URL: s.URL, SHA256: s.SHA256, Archive: s.Archive,
		DownloadBytes: s.DownloadBytes, MaxExpandedBytes: s.MaxExpandedBytes, MaxEntries: s.MaxEntries,
	}
}

// AcquisitionAuth names an existing credential. Values and arbitrary headers are never declared.
type AcquisitionAuth struct {
	Scheme    string `json:"scheme"`
	LogicalID string `json:"logical_id"`
	Field     string `json:"field"`
}

// UnmarshalJSON refuses plaintext/header fields instead of silently discarding them.
func (a *AcquisitionAuth) UnmarshalJSON(data []byte) error {
	type declaration AcquisitionAuth
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	return decoder.Decode((*declaration)(a))
}

// ValidateURL refuses credentials on transports without exact-origin HTTPS protection.
func (a AcquisitionAuth) ValidateURL(rawURL string) error {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" {
		return errors.New("authenticated acquisition requires an HTTPS URL without userinfo or fragment")
	}
	if a.Scheme != "bearer" {
		return errors.New("acquisition auth scheme must be bearer")
	}
	if strings.TrimSpace(a.LogicalID) == "" || strings.TrimSpace(a.Field) == "" || strings.ContainsAny(a.LogicalID+a.Field, "\r\n\t ") {
		return errors.New("acquisition auth requires logical_id and field without whitespace")
	}
	return nil
}

// AcquisitionTarget is one ordered candidate source. The first predicate match
// wins. An unsupported target explicitly refuses the remaining platforms.
type AcquisitionTarget struct {
	When map[string]string `json:"when,omitempty"`
	Auth *AcquisitionAuth  `json:"auth,omitempty"`
	// Kind overrides the acquisition-wide kind for this target alone. One item
	// can genuinely need different sources per platform: PostgreSQL stages a
	// digest-pinned OCI filesystem tree on Linux, where the official image
	// carries the shared libraries the server links against, and a
	// checksum-pinned upstream archive on macOS and Windows, where no
	// equivalent image exists and the published archive is self-contained.
	// Empty means the acquisition-wide kind.
	Kind   string `json:"kind,omitempty"`
	URL    string `json:"url,omitempty"`
	Image  string `json:"image,omitempty"`
	SHA256 string `json:"sha256,omitempty"`
	// DownloadBytes pins the exact downloaded representation size, including a
	// compressed archive, for bounded staging and capacity admission.
	DownloadBytes int64 `json:"download_bytes,omitempty"`
	// MaxExpandedBytes and MaxEntries are mandatory together with DownloadBytes
	// for a managed archive to participate in bounded capacity admission.
	MaxExpandedBytes int64  `json:"max_expanded_bytes,omitempty"`
	MaxEntries       int64  `json:"max_entries,omitempty"`
	ArtifactSHA256   string `json:"artifact_sha256,omitempty"`
	Archive          string `json:"archive,omitempty"`
	Layout           string `json:"layout,omitempty"`
	BinPath          string `json:"bin_path,omitempty"`
	Mode             string `json:"mode,omitempty"`
	// Executable is the host command adopted by kind=none. It is deliberately
	// explicit: a managed service may reuse a separately governed host tool,
	// but it may not discover an arbitrary running process or binary.
	Executable string `json:"executable,omitempty"`
	Package    string `json:"package,omitempty"`
	Version    string `json:"version,omitempty"`
	// Channel names an alternate release line for the same command. Empty is the
	// default channel, so a manifest with no channels keeps its existing meaning.
	Channel     string            `json:"channel,omitempty"`
	RuntimeEnv  map[string]string `json:"runtime_env,omitempty"`
	Unsupported string            `json:"unsupported,omitempty"`
	Compose     []ComposeStep     `json:"compose,omitempty"`
}

// IsDir reports whether the acquired artifact is an executable tree.
func (t AcquisitionTarget) IsDir() bool { return strings.EqualFold(strings.TrimSpace(t.Layout), "dir") }

// Provenance records an optional upstream trust mechanism. kind=none relies
// on the reviewed digest. kind=gpg-checksums verifies a signed checksum file
// when the optional runtime verifier is available.
type Provenance struct {
	Kind              string `json:"kind"`
	KeyURL            string `json:"key_url,omitempty"`
	ChecksumManifest  string `json:"checksum_manifest_url,omitempty"`
	ChecksumSignature string `json:"checksum_signature_url,omitempty"`
	Fingerprint       string `json:"fingerprint,omitempty"`
}

// Validate checks the declaration before it is persisted in a manifest. It
// deliberately does not resolve a target: resolution depends on host facts
// that are unavailable while validating a release or resource manifest.
// EffectiveKind reports the kind governing one target: its own when declared,
// otherwise the acquisition-wide kind.
func (a Acquisition) EffectiveKind(target AcquisitionTarget) string {
	if kind := strings.ToLower(strings.TrimSpace(target.Kind)); kind != "" {
		return kind
	}
	return strings.ToLower(strings.TrimSpace(a.Kind))
}

func validAcquisitionKind(kind string) bool {
	switch kind {
	case "url", "oci-image", "none", "composed", "npm":
		return true
	}
	return false
}

func (a Acquisition) Validate() error { return a.validate(false) }

// ValidateForComposeCandidate checks complete composed input declarations while
// permitting an absent output pin. Normal Validate remains the admission gate.
func (a Acquisition) ValidateForComposeCandidate() error {
	if a.Kind != "composed" {
		return errors.New("compose candidate requires composed acquisition")
	}
	for _, target := range a.Targets {
		if target.Unsupported == "" && a.EffectiveKind(target) != "composed" {
			return errors.New("compose candidate permits only composed targets")
		}
	}
	return a.validate(true)
}

func (a Acquisition) validate(candidate bool) error {
	if !validAcquisitionKind(strings.ToLower(strings.TrimSpace(a.Kind))) {
		return fmt.Errorf("acquisition kind %q is invalid", a.Kind)
	}
	if len(a.Targets) == 0 {
		return errors.New("acquisition targets must not be empty")
	}
	for index, target := range a.Targets {
		if err := validateTargetPredicate(target.When); err != nil {
			return fmt.Errorf("acquisition target %d: %w", index, err)
		}
		if channel := strings.TrimSpace(target.Channel); channel != "" {
			if channel != target.Channel {
				return fmt.Errorf("acquisition target %d: channel must not carry surrounding whitespace", index)
			}
			for _, r := range channel {
				if !(r == '-' || r == '_' || r == '.' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')) {
					return fmt.Errorf("acquisition target %d: channel %q is invalid", index, channel)
				}
			}
		}
		unsupported := strings.TrimSpace(target.Unsupported)
		if unsupported != "" {
			if target.URL != "" || target.Image != "" || target.Package != "" || target.Version != "" || target.SHA256 != "" || target.DownloadBytes != 0 || target.MaxExpandedBytes != 0 || target.MaxEntries != 0 || target.ArtifactSHA256 != "" || target.Archive != "" || target.Layout != "" || target.BinPath != "" || target.Executable != "" || len(target.RuntimeEnv) != 0 || len(target.Compose) != 0 || target.Auth != nil {
				return fmt.Errorf("acquisition target %d: unsupported target cannot also declare an artifact", index)
			}
			continue
		}
		kind := a.EffectiveKind(target)
		if !validAcquisitionKind(kind) {
			return fmt.Errorf("acquisition target %d: kind %q is invalid", index, target.Kind)
		}
		if target.Auth != nil {
			if kind != "url" {
				return fmt.Errorf("acquisition target %d: auth is supported only for URL acquisition", index)
			}
			if err := target.Auth.ValidateURL(target.URL); err != nil {
				return fmt.Errorf("acquisition target %d: %w", index, err)
			}
		}
		switch kind {
		case "url":
			if strings.TrimSpace(target.URL) == "" {
				return fmt.Errorf("acquisition target %d: url is required", index)
			}
			parsed, err := url.Parse(target.URL)
			if err != nil || parsed.Scheme == "" || parsed.Host == "" {
				return fmt.Errorf("acquisition target %d: url must be absolute", index)
			}
			if len(strings.TrimSpace(target.SHA256)) != 64 {
				return fmt.Errorf("acquisition target %d: sha256 must be a 64-character digest", index)
			}
		case "npm":
			if strings.TrimSpace(target.Package) == "" || strings.TrimSpace(target.Version) == "" {
				return fmt.Errorf("acquisition target %d: npm requires package and pinned version", index)
			}
			if !isDigest(target.SHA256) {
				return fmt.Errorf("acquisition target %d: npm requires sha256", index)
			}
		case "oci-image":
			if strings.TrimSpace(target.Image) == "" {
				return fmt.Errorf("acquisition target %d: image is required", index)
			}
		case "none":
			if strings.TrimSpace(target.Executable) == "" {
				return fmt.Errorf("acquisition target %d: kind none requires executable or unsupported", index)
			}
			if filepath.IsAbs(target.Executable) || filepath.Clean(target.Executable) != target.Executable || strings.ContainsAny(target.Executable, `/\\`) {
				return fmt.Errorf("acquisition target %d: executable must be a PATH command name", index)
			}
		case "composed":
			if target.Layout != "dir" {
				return fmt.Errorf("acquisition target %d: composed acquisition requires layout dir", index)
			}
			if !isDigest(target.ArtifactSHA256) && !(candidate && target.ArtifactSHA256 == "") {
				return fmt.Errorf("acquisition target %d: composed acquisition requires artifact_sha256", index)
			}
			if len(target.Compose) == 0 {
				return fmt.Errorf("acquisition target %d: composed acquisition requires compose steps", index)
			}
			for stepIndex, step := range target.Compose {
				if err := step.Validate(); err != nil {
					return fmt.Errorf("acquisition target %d compose step %d: %w", index, stepIndex, err)
				}
			}
		}
		if target.Archive != "" && target.Archive != "tar.gz" && target.Archive != "tar.bz2" && target.Archive != "tar.zst" && target.Archive != "tar.xz" && target.Archive != SingleZstdFile && target.Archive != "zip" && target.Archive != "none" {
			return fmt.Errorf("acquisition target %d: archive %q is invalid", index, target.Archive)
		}
		if target.Layout != "" && target.Layout != "file" && target.Layout != "dir" {
			return fmt.Errorf("acquisition target %d: layout %q is invalid", index, target.Layout)
		}
		if target.ArtifactSHA256 != "" && !isDigest(target.ArtifactSHA256) {
			return fmt.Errorf("acquisition target %d: artifact_sha256 must be a 64-character digest", index)
		}
		if target.DownloadBytes < 0 || target.MaxExpandedBytes < 0 || target.MaxEntries < 0 {
			return fmt.Errorf("acquisition target %d: download_bytes must be positive when declared", index)
		}
		if (target.MaxExpandedBytes > 0 || target.MaxEntries > 0) && (kind != "url" || target.Archive == "" || target.Archive == "none" || target.DownloadBytes <= 0 || target.MaxExpandedBytes <= 0 || target.MaxEntries <= 0) {
			return fmt.Errorf("acquisition target %d: archive bounds require URL archive, exact download_bytes, max_expanded_bytes and max_entries", index)
		}
		if target.Archive == SingleZstdFile && (kind != "url" || target.Layout != "file" ||
			target.BinPath != "" || !isDigest(target.SHA256) || !isDigest(target.ArtifactSHA256) ||
			target.DownloadBytes <= 0 || target.MaxExpandedBytes <= 0 || target.MaxEntries != 1) {
			return fmt.Errorf("acquisition target %d: zstd-file requires file layout, both digests, exact input and output sizes, one entry, and no bin_path", index)
		}
		if target.DownloadBytes > 0 && kind != "url" {
			return fmt.Errorf("acquisition target %d: download_bytes is supported only for URL artifacts", index)
		}
		if target.DownloadBytes > 0 && target.Archive != "" && target.Archive != "none" && (target.MaxExpandedBytes <= 0 || target.MaxEntries <= 0) {
			return fmt.Errorf("acquisition target %d: archive download_bytes requires max_expanded_bytes and max_entries", index)
		}
	}
	if a.Provenance != nil {
		if a.Provenance.Kind != "none" && a.Provenance.Kind != "gpg-checksums" {
			return fmt.Errorf("acquisition provenance kind %q is invalid", a.Provenance.Kind)
		}
		if a.Provenance.Kind == "gpg-checksums" {
			for label, value := range map[string]string{"key_url": a.Provenance.KeyURL, "checksum_manifest_url": a.Provenance.ChecksumManifest, "checksum_signature_url": a.Provenance.ChecksumSignature} {
				parsed, err := url.Parse(strings.TrimSpace(value))
				if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
					return fmt.Errorf("acquisition provenance %s must be an absolute HTTPS URL", label)
				}
			}
			if strings.TrimSpace(a.Provenance.Fingerprint) == "" {
				return errors.New("acquisition gpg-checksums provenance fingerprint is required")
			}
		}
	}
	return nil
}

func (s ComposeStep) Validate() error {
	if strings.TrimSpace(s.Role) == "" || strings.TrimSpace(s.Kind) == "" || strings.TrimSpace(s.Dest) == "" {
		return errors.New("compose step requires role, kind, and dest")
	}
	if filepath.IsAbs(s.Dest) || strings.HasPrefix(filepath.Clean(s.Dest), "..") {
		return fmt.Errorf("compose step dest %q must stay under the artifact root", s.Dest)
	}
	if s.DownloadBytes < 0 || s.MaxExpandedBytes < 0 || s.MaxEntries < 0 {
		return errors.New("compose step capacity limits cannot be negative")
	}
	kind := strings.ToLower(strings.TrimSpace(s.Kind))
	if kind == "local" {
		if s.DownloadBytes != 0 || (s.MaxExpandedBytes != 0 || s.MaxEntries != 0) && (s.MaxExpandedBytes <= 0 || s.MaxEntries != 1) {
			return errors.New("local compose capacity requires max_expanded_bytes and max_entries=1, without download_bytes")
		}
	} else if (s.DownloadBytes != 0 || s.MaxExpandedBytes != 0 || s.MaxEntries != 0) && (s.DownloadBytes <= 0 || s.MaxExpandedBytes <= 0 || s.MaxEntries <= 0) {
		return errors.New("compose step capacity limits require positive download_bytes, max_expanded_bytes, and max_entries together")
	}
	if s.ModuleOnly && strings.ToLower(strings.TrimSpace(s.Kind)) != "python-wheels" {
		return errors.New("module_only requires a python-wheels compose step")
	}
	switch strings.ToLower(strings.TrimSpace(s.Kind)) {
	case "url":
		parsed, err := url.Parse(s.URL)
		if err != nil || parsed.Scheme == "" || parsed.Host == "" {
			return errors.New("url compose step requires an absolute URL")
		}
		if !isDigest(s.SHA256) {
			return errors.New("url compose step requires sha256")
		}
		if s.Archive != "tar.gz" && s.Archive != "tar.bz2" && s.Archive != "tar.zst" && s.Archive != "tar.xz" && s.Archive != "zip" {
			return fmt.Errorf("url compose step archive %q is invalid", s.Archive)
		}
	case "python-wheels":
		if strings.TrimSpace(s.Lockfile) == "" {
			return errors.New("python-wheels compose step requires lockfile")
		}
		for name, value := range map[string]string{"index_url": s.IndexURL} {
			if strings.TrimSpace(value) == "" {
				continue
			}
			if err := validateWheelIndexURL(value); err != nil {
				return fmt.Errorf("python-wheels %s: %w", name, err)
			}
		}
		for index, value := range s.ExtraIndexURLs {
			if err := validateWheelIndexURL(value); err != nil {
				return fmt.Errorf("python-wheels extra_index_url[%d]: %w", index, err)
			}
		}
		for index, wheel := range s.Wheels {
			parsed, err := url.Parse(wheel.URL)
			if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" {
				return fmt.Errorf("python-wheels wheel[%d] requires an exact HTTPS URL", index)
			}
			if !isDigest(wheel.SHA256) || wheel.DownloadBytes <= 0 || wheel.MaxExpandedBytes <= 0 || wheel.MaxEntries <= 0 {
				return fmt.Errorf("python-wheels wheel[%d] requires digest and positive compressed, expanded, and entry bounds", index)
			}
		}
		if len(s.Wheels) > 0 && (s.IndexURL != "" || len(s.ExtraIndexURLs) != 0 || s.AllowSDists) {
			return errors.New("catalogued python-wheels cannot also resolve indexes or allow source distributions")
		}
	case "local":
		source := filepath.Clean(filepath.FromSlash(strings.TrimSpace(s.Source)))
		if source == "." || source == ".." || filepath.IsAbs(s.Source) || strings.HasPrefix(source, ".."+string(filepath.Separator)) {
			return errors.New("local compose step source must remain under the resource root")
		}
		if s.MaxExpandedBytes > 0 && s.MaxEntries != 1 {
			return errors.New("local compose source is one file and requires max_entries=1")
		}
	default:
		return fmt.Errorf("compose step kind %q is invalid", s.Kind)
	}
	return nil
}

func validateWheelIndexURL(raw string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return errors.New("index URL must be absolute")
	}
	if parsed.Scheme == "https" {
		return nil
	}
	if parsed.Scheme == "http" && (parsed.Hostname() == "127.0.0.1" || parsed.Hostname() == "localhost") {
		return nil
	}
	return errors.New("index URL must use HTTPS, except localhost development indexes")
}

func validateTargetPredicate(predicate map[string]string) error {
	for name, requirement := range predicate {
		if strings.TrimSpace(name) == "" || strings.TrimSpace(requirement) == "" {
			return errors.New("target predicates must have non-empty names and values")
		}
		if _, ok := KnownFactNames[strings.ToLower(strings.TrimSpace(name))]; !ok {
			return fmt.Errorf("fact name %q is not in the acquisition vocabulary", name)
		}
	}
	return nil
}

// UnsupportedError reports the explicit reason declared by a matching target.
type UnsupportedError struct{ Reason string }

func (e *UnsupportedError) Error() string { return "binaryfetch: unsupported: " + e.Reason }

// NoMatchingTargetError reports that no ordered candidate matched the host
// facts. Reasons contains the target-specific rejection explanations when
// available, which is useful to both operators and acquisition explain.
type NoMatchingTargetError struct{ Reasons []string }

func (e *NoMatchingTargetError) Error() string {
	if len(e.Reasons) == 0 {
		return "binaryfetch: no acquisition target matches host facts"
	}
	return "binaryfetch: no acquisition target matches host facts: " + strings.Join(e.Reasons, "; ")
}

// CandidateExplanation is the operator-facing result for one target.
type CandidateExplanation struct {
	Index    int
	When     map[string]string
	Matched  bool
	Reason   string
	Selected bool
}

// ResolutionExplanation describes every candidate and the final selection.
type ResolutionExplanation struct {
	Facts      Facts
	Selected   int
	Candidates []CandidateExplanation
}

// Resolve returns the first target whose predicate matches facts. A target
// with an Unsupported reason still wins selection and returns an
// UnsupportedError so callers cannot silently fall through to a less precise
// declaration.
func (a Acquisition) Resolve(facts Facts) (AcquisitionTarget, error) {
	return a.ResolveForChannel(facts, "")
}

// ResolveForChannel returns the first target whose predicate matches facts on
// the requested channel. An empty channel selects only default-channel targets,
// so adding a new channel never changes an existing install's resolution.
func (a Acquisition) ResolveForChannel(facts Facts, channel string) (AcquisitionTarget, error) {
	want := strings.TrimSpace(channel)
	for _, target := range a.Targets {
		if strings.TrimSpace(target.Channel) != want {
			continue
		}
		matched, err := predicateMatches(target.When, facts)
		if err != nil {
			return AcquisitionTarget{}, err
		}
		if !matched {
			continue
		}
		if reason := strings.TrimSpace(target.Unsupported); reason != "" {
			return target, &UnsupportedError{Reason: reason}
		}
		return target, nil
	}
	return AcquisitionTarget{}, &NoMatchingTargetError{}
}

// ResolveForPackage returns the first target for a package whose predicate
// matches facts. Dependency Analyzer receives a package name, not a channel, so
// this is how it recovers the channel (and therefore the version prefix) that
// the manifest declared for that package.
func (a Acquisition) ResolveForPackage(facts Facts, packageName string) (AcquisitionTarget, error) {
	want := strings.TrimSpace(packageName)
	if want == "" {
		return AcquisitionTarget{}, &NoMatchingTargetError{}
	}
	for _, target := range a.Targets {
		if strings.TrimSpace(target.Package) != want {
			continue
		}
		matched, err := predicateMatches(target.When, facts)
		if err != nil {
			return AcquisitionTarget{}, err
		}
		if !matched {
			continue
		}
		if reason := strings.TrimSpace(target.Unsupported); reason != "" {
			return target, &UnsupportedError{Reason: reason}
		}
		return target, nil
	}
	return AcquisitionTarget{}, &NoMatchingTargetError{}
}

// Explain evaluates every target in order and records why each candidate was
// rejected. It intentionally never hides an explicit unsupported candidate.
func (a Acquisition) Explain(facts Facts) ResolutionExplanation {
	result := ResolutionExplanation{Facts: cloneFacts(facts), Selected: -1}
	for i, target := range a.Targets {
		if strings.TrimSpace(target.Channel) != "" {
			result.Candidates = append(result.Candidates, CandidateExplanation{Index: i, When: cloneFacts(target.When), Reason: "channel " + strings.TrimSpace(target.Channel)})
			continue
		}
		matched, err := predicateMatches(target.When, facts)
		candidate := CandidateExplanation{Index: i, When: cloneFacts(target.When), Matched: matched}
		switch {
		case err != nil:
			candidate.Reason = err.Error()
		case matched && strings.TrimSpace(target.Unsupported) != "":
			candidate.Reason = "matched: unsupported — " + strings.TrimSpace(target.Unsupported)
			candidate.Selected = result.Selected < 0
		case matched:
			candidate.Reason = "matched"
			candidate.Selected = result.Selected < 0
		default:
			candidate.Reason = predicateRejectionReason(target.When, facts)
		}
		if candidate.Selected {
			result.Selected = i
		}
		result.Candidates = append(result.Candidates, candidate)
	}
	return result
}

// UsesOnlyBuildTimeFacts reports whether a target can be resolved while
// staging a deterministic release.
func UsesOnlyBuildTimeFacts(target AcquisitionTarget) bool {
	for name := range target.When {
		if _, ok := BuildTimeFacts[name]; !ok {
			return false
		}
	}
	return true
}

func predicateMatches(predicate map[string]string, facts Facts) (bool, error) {
	for name, requirement := range predicate {
		actual, ok := facts[name]
		if !ok {
			return false, nil
		}
		matched, err := compareFact(normalizeFact(name, actual), normalizeFact(name, requirement))
		if err != nil {
			return false, fmt.Errorf("fact %q: %w", name, err)
		}
		if !matched {
			return false, nil
		}
	}
	return true, nil
}

func predicateRejectionReason(predicate map[string]string, facts Facts) string {
	for name, requirement := range predicate {
		actual, ok := facts[name]
		if !ok {
			return fmt.Sprintf("fact %q is absent", name)
		}
		matched, err := compareFact(normalizeFact(name, actual), normalizeFact(name, requirement))
		if err != nil {
			return fmt.Sprintf("fact %q is invalid: %v", name, err)
		}
		if !matched {
			return fmt.Sprintf("fact %q=%q does not satisfy %q", name, actual, requirement)
		}
	}
	return "not selected because an earlier candidate matched"
}

func normalizeFact(name, value string) string {
	if strings.EqualFold(strings.TrimSpace(name), "os") {
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "darwin", "mac", "macos":
			return "macos"
		}
	}
	return strings.TrimSpace(value)
}

func compareFact(actual, requirement string) (bool, error) {
	requirement = strings.TrimSpace(requirement)
	negated := strings.HasPrefix(requirement, "!")
	if negated {
		requirement = strings.TrimSpace(strings.TrimPrefix(requirement, "!"))
		if requirement == "" {
			return false, errors.New("negation has no value")
		}
	}
	var matched bool
	var err error
	if strings.HasPrefix(requirement, "has:") {
		values := strings.Split(strings.TrimPrefix(requirement, "has:"), ",")
		actualValues := make(map[string]struct{})
		for _, value := range strings.Split(actual, ",") {
			actualValues[strings.TrimSpace(value)] = struct{}{}
		}
		matched = true
		for _, value := range values {
			value = strings.TrimSpace(value)
			if value == "" {
				return false, errors.New("has: contains an empty value")
			}
			if _, ok := actualValues[value]; !ok {
				matched = false
				break
			}
		}
		if negated {
			return !matched, nil
		}
		return matched, nil
	}
	for _, operator := range []string{">=", "<=", ">", "<"} {
		if strings.HasPrefix(requirement, operator) {
			want := strings.TrimSpace(strings.TrimPrefix(requirement, operator))
			if want == "" {
				return false, errors.New("comparison has no value")
			}
			gotNumber, gotErr := strconv.ParseFloat(strings.TrimSpace(actual), 64)
			wantNumber, wantErr := strconv.ParseFloat(want, 64)
			if gotErr != nil || wantErr != nil {
				return false, fmt.Errorf("comparison requires numeric values (actual %q, required %q)", actual, want)
			}
			switch operator {
			case ">=":
				matched = gotNumber >= wantNumber
			case "<=":
				matched = gotNumber <= wantNumber
			case ">":
				matched = gotNumber > wantNumber
			case "<":
				matched = gotNumber < wantNumber
			}
			if negated {
				return !matched, err
			}
			return matched, err
		}
	}
	matched = actual == requirement
	if negated {
		return !matched, nil
	}
	return matched, nil
}

func cloneFacts(in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}
