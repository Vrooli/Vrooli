// Package artifactcustody retains finalized desktop artifacts independently
// from the disposable staging cache. It deliberately exposes a Go API only;
// callers must put any transport behind the owning authenticated service.
package artifactcustody

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/storage"
	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"github.com/vrooli/vrooli/packages/delivery-ramp-go/windowsinstaller"
)

// QualificationIdentity is available before release approval. Its fields bind
// the exact candidate, target, and qualification policy without requiring a
// release ID or readiness review that only exists after qualification.
type QualificationIdentity = deliveryramp.ArtifactQualification

// PromotionAssociation is append-only evidence linking a preapproval
// qualification artifact to the later canonical promotion operation.
type PromotionAssociation struct {
	ReleaseID             string    `json:"release_id"`
	CandidateID           string    `json:"candidate_id"`
	DestinationRevisionID string    `json:"destination_revision_id"`
	AuthorizationEpoch    uint64    `json:"authorization_epoch"`
	ObjectID              string    `json:"object_id"`
	AssociatedAt          time.Time `json:"associated_at"`
}

type ArtifactRef struct {
	ObjectID      string                `json:"object_id"`
	Qualification QualificationIdentity `json:"qualification"`
	// Prebuild identifies the DM-owned intent used before the final candidate
	// artifact manifest exists. It remains separate from Qualification.
	Prebuild                    *PrebuildIdentity `json:"prebuild,omitempty"`
	SourceReleaseDigest         string            `json:"source_release_digest,omitempty"`
	SourceCommit                string            `json:"source_commit,omitempty"`
	SourceSnapshot              string            `json:"source_snapshot,omitempty"`
	SourceContentManifestSHA256 string            `json:"source_content_manifest_sha256,omitempty"`
	SourceBundleSHA256          string            `json:"source_bundle_sha256,omitempty"`
	DetachedSignature           string            `json:"detached_signature,omitempty"`
	SignatureDigest             string            `json:"signature_digest,omitempty"`
	SignerRef                   string            `json:"signer_ref,omitempty"`
	Target                      string            `json:"target"`
	SHA256                      string            `json:"sha256"`
	Size                        int64             `json:"size"`
	CreatedAt                   time.Time         `json:"created_at"`
}

// PrebuildIdentity binds source materialization to a durable DM intent before
// the final candidate identity and artifact manifest have been computed.
type PrebuildIdentity struct {
	CandidateIntentID      string                 `json:"candidate_intent_id"`
	Scenario               string                 `json:"scenario"`
	ProfileID              string                 `json:"profile_id"`
	CandidateCommit        string                 `json:"candidate_commit"`
	Channel                string                 `json:"channel"`
	PolicyVersion          int32                  `json:"policy_version"`
	DestinationRevisionID  string                 `json:"destination_revision_id"`
	AuthorizationEpoch     uint64                 `json:"authorization_epoch"`
	SourceReleaseDigest    string                 `json:"source_release_digest"`
	ProfileRevision        string                 `json:"profile_revision"`
	ExpectedLinuxSignerRef string                 `json:"expected_linux_signer_ref,omitempty"`
	ExpectedSignerRef      string                 `json:"expected_signer_ref,omitempty"`
	InstallationScopes     []string               `json:"installation_scopes,omitempty"`
	Windows                *WindowsInventory      `json:"windows_inventory,omitempty"`
	SourceBuildIdentity    BuildIdentity          `json:"source_build_identity"`
	PolicyDigest           string                 `json:"policy_digest"`
	CapabilityDeclaration  *CapabilityDeclaration `json:"capability_declaration,omitempty"`
	Targets                []TargetIdentity       `json:"targets"`
}

// BuildIdentity records source-derived build inputs alongside the DM-selected signer.
type BuildIdentity struct {
	DependencyLockDigest string            `json:"dependency_lock_digest"`
	BuildInputs          map[string]string `json:"build_inputs"`
}

type TargetIdentity struct {
	ID           string `json:"id"`
	Platform     string `json:"platform"`
	OS           string `json:"os"`
	Architecture string `json:"architecture"`
	Format       string `json:"format"`
}

type CapabilityDeclaration struct {
	SupportOwner          string `json:"support_owner"`
	IncidentOwner         string `json:"incident_owner"`
	CustomerContact       string `json:"customer_contact"`
	ReleaseAuthority      string `json:"release_authority"`
	RollbackAuthority     string `json:"rollback_authority"`
	DegradedModeAuthority string `json:"degraded_mode_authority"`
}

type SourceProvenance struct {
	ReleaseDigest               string `json:"release_digest"`
	SourceCommit                string `json:"source_commit"`
	SourceSnapshot              string `json:"source_snapshot"`
	SourceContentManifestSHA256 string `json:"source_content_manifest_sha256"`
	BundleSHA256                string `json:"bundle_sha256"`
}

type Lease struct {
	ID        string    `json:"id"`
	ObjectID  string    `json:"object_id"`
	ExpiresAt time.Time `json:"expires_at"`
}

type index struct {
	Version           int                    `json:"version"`
	Artifacts         map[string]ArtifactRef `json:"artifacts"`
	ByCandidateTarget map[string]string      `json:"by_candidate_target"`
	ByIntentTarget    map[string]string      `json:"by_intent_target,omitempty"`
	Leases            map[string]Lease       `json:"leases"`
	Promotions        []PromotionAssociation `json:"promotions,omitempty"`
}

type Store struct {
	mu   sync.Mutex
	root string
	idx  index
	now  func() time.Time
}

func New(root string) (*Store, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("artifact custody root required")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	for _, d := range []string{root, filepath.Join(root, "objects"), filepath.Join(root, "tmp")} {
		if err = storage.EnsureDirectory(d, 0700); err != nil {
			return nil, err
		}
	}
	s := &Store{root: root, now: time.Now, idx: index{Version: 2, Artifacts: map[string]ArtifactRef{}, ByCandidateTarget: map[string]string{}, ByIntentTarget: map[string]string{}, Leases: map[string]Lease{}}}
	if b, e := os.ReadFile(filepath.Join(root, "index.json")); e == nil {
		if e = json.Unmarshal(b, &s.idx); e != nil {
			return nil, fmt.Errorf("decode artifact custody index: %w", e)
		}
		if s.idx.Version != 2 {
			return nil, fmt.Errorf("unsupported artifact custody index version %d", s.idx.Version)
		}
		s.defaults()
	} else if !os.IsNotExist(e) {
		return nil, e
	}
	return s, nil
}

func (s *Store) defaults() {
	if s.idx.Artifacts == nil {
		s.idx.Artifacts = map[string]ArtifactRef{}
	}
	if s.idx.ByCandidateTarget == nil {
		s.idx.ByCandidateTarget = map[string]string{}
	}
	if s.idx.Leases == nil {
		s.idx.Leases = map[string]Lease{}
	}
	if s.idx.ByIntentTarget == nil {
		s.idx.ByIntentTarget = map[string]string{}
	}
}

func validIdentity(c QualificationIdentity) bool {
	if c.Package != nil {
		return false
	}
	if strings.TrimSpace(c.Scenario) == "" || strings.TrimSpace(c.ProfileID) == "" || strings.TrimSpace(c.CandidateCommit) == "" || strings.TrimSpace(c.Target) == "" || strings.TrimSpace(c.Channel) == "" || c.PolicyVersion <= 0 || strings.TrimSpace(c.CandidateID) == "" || strings.TrimSpace(c.DestinationRevisionID) == "" || c.AuthorizationEpoch == 0 || len(c.ArtifactManifestDigest) != 71 || !strings.HasPrefix(c.ArtifactManifestDigest, "sha256:") {
		return false
	}
	_, err := hex.DecodeString(c.ArtifactManifestDigest[7:])
	return err == nil
}
func targetKey(candidate, target string) string { return candidate + "\x00" + target }
func (s *Store) objectPath(digest string) string {
	return filepath.Join(s.root, "objects", digest[:2], digest[2:])
}

// Import streams bytes to disk, validates an optional expected sha256:<hex>,
// and atomically installs the content addressed object and candidate binding.
func (s *Store) Import(ctx context.Context, c QualificationIdentity, src io.Reader, expectedDigest string) (ArtifactRef, error) {
	return s.importArtifact(ctx, c, nil, SourceProvenance{}, src, expectedDigest, c.Target, "", "", "")
}

// ImportPrebuild retains bytes against a DM-issued intent, before an artifact
// manifest and final candidate identity exist. Retries are idempotent only for
// identical intent, source provenance and bytes.
func (s *Store) ImportPrebuild(ctx context.Context, p PrebuildIdentity, source SourceProvenance, target string, src io.Reader, expectedDigest, detachedSignature, signerRef string) (ArtifactRef, error) {
	p.CandidateIntentID = strings.TrimSpace(p.CandidateIntentID)
	p.Scenario = strings.TrimSpace(p.Scenario)
	p.ProfileID = strings.TrimSpace(p.ProfileID)
	p.CandidateCommit = strings.TrimSpace(p.CandidateCommit)
	p.Channel = strings.TrimSpace(p.Channel)
	p.DestinationRevisionID = strings.TrimSpace(p.DestinationRevisionID)
	p.SourceReleaseDigest = strings.TrimSpace(p.SourceReleaseDigest)
	p.ProfileRevision = strings.TrimSpace(p.ProfileRevision)
	p.ExpectedLinuxSignerRef = strings.TrimSpace(p.ExpectedLinuxSignerRef)
	p.ExpectedSignerRef = strings.TrimSpace(p.ExpectedSignerRef)
	p.SourceBuildIdentity.DependencyLockDigest = strings.TrimSpace(p.SourceBuildIdentity.DependencyLockDigest)
	p.PolicyDigest = strings.TrimSpace(p.PolicyDigest)
	signerRef = strings.TrimSpace(signerRef)
	inputs := make(map[string]string, len(p.SourceBuildIdentity.BuildInputs))
	for key, value := range p.SourceBuildIdentity.BuildInputs {
		inputs[strings.TrimSpace(key)] = strings.TrimSpace(value)
	}
	p.SourceBuildIdentity.BuildInputs = inputs
	target = strings.TrimSpace(target)
	if p.CandidateIntentID == "" || p.Scenario == "" || p.ProfileID == "" || p.CandidateCommit == "" || p.Channel == "" || p.PolicyVersion <= 0 || p.DestinationRevisionID == "" || p.AuthorizationEpoch == 0 || !validReleaseDigest(p.SourceReleaseDigest) || p.ProfileRevision == "" || p.SignerRef() == "" || p.SourceBuildIdentity.DependencyLockDigest == "" || p.PolicyDigest == "" || target == "" {
		return ArtifactRef{}, errors.New("complete DM prebuild intent and target are required")
	}
	p = *(ArtifactRef{Prebuild: &p}).clone().Prebuild
	signatureDigest, err := p.signatureDigest(expectedDigest, target, signerRef, detachedSignature)
	if err != nil {
		return ArtifactRef{}, err
	}
	if source.ReleaseDigest != p.SourceReleaseDigest || source.SourceCommit != p.CandidateCommit || source.SourceSnapshot != "pinned-git-commit" || !validReleaseDigest(source.BundleSHA256) || !validReleaseDigest(source.SourceContentManifestSHA256) || !validDigest(expectedDigest) {
		return ArtifactRef{}, errors.New("verified source provenance does not match the DM prebuild intent")
	}
	return s.importArtifact(ctx, QualificationIdentity{}, &p, source, src, expectedDigest, target, signatureDigest, signerRef, detachedSignature)
}

func validDigest(value string) bool {
	if len(value) != 71 || !strings.HasPrefix(value, "sha256:") {
		return false
	}
	_, err := hex.DecodeString(value[7:])
	return err == nil
}

func validReleaseDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil && strings.ToLower(value) == value
}

func (s *Store) importArtifact(ctx context.Context, c QualificationIdentity, prebuild *PrebuildIdentity, source SourceProvenance, src io.Reader, expectedDigest, target, signatureDigest, signerRef, detachedSignature string) (ArtifactRef, error) {
	if (prebuild == nil && !validIdentity(c)) || src == nil {
		return ArtifactRef{}, errors.New("complete candidate identity, target, and source are required")
	}
	tmpName := filepath.Join(s.root, "tmp", "incoming-"+uuid.NewString())
	h := sha256.New()
	n, err := storage.WriteReaderAtomic(tmpName, io.TeeReader(&contextReader{ctx: ctx, r: src}, h), 0600)
	if err != nil {
		return ArtifactRef{}, fmt.Errorf("stream artifact: %w", err)
	}
	defer storage.RemoveFile(tmpName)
	digest := "sha256:" + hex.EncodeToString(h.Sum(nil))
	if expectedDigest != "" && !strings.EqualFold(expectedDigest, digest) {
		return ArtifactRef{}, fmt.Errorf("artifact digest mismatch: got %s want %s", digest, expectedDigest)
	}
	if prebuild != nil && prebuild.Windows != nil {
		file, err := os.Open(tmpName)
		if err != nil {
			return ArtifactRef{}, err
		}
		signature, checkErr := windowsinstaller.CertificateTableDigest(file)
		file.Close()
		if checkErr != nil || signature != signatureDigest || prebuild.Windows.Installer.Bytes != n {
			return ArtifactRef{}, errors.New("installer does not contain the verified publisher signature")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var k string
	if prebuild != nil {
		k = targetKey(prebuild.CandidateIntentID, target)
		if err := s.checkIntentTargetLocked(prebuild.CandidateIntentID, target); err != nil {
			return ArtifactRef{}, err
		}
	} else {
		k = targetKey(c.CandidateID, target)
	}
	binding := s.idx.ByCandidateTarget
	if prebuild != nil {
		binding = s.idx.ByIntentTarget
	}
	if oid, ok := binding[k]; ok {
		old := s.idx.Artifacts[oid]
		if old.Qualification != c || !samePrebuild(old.Prebuild, prebuild) || old.SourceReleaseDigest != source.ReleaseDigest || old.SourceCommit != source.SourceCommit || old.SourceSnapshot != source.SourceSnapshot || old.SourceContentManifestSHA256 != source.SourceContentManifestSHA256 || old.SourceBundleSHA256 != source.BundleSHA256 || old.SignatureDigest != signatureDigest || old.SignerRef != signerRef || old.SHA256 != digest || old.Size != n {
			return ArtifactRef{}, errors.New("candidate target already bound to different identity or bytes")
		}
		return old.clone(), nil
	}
	dest := s.objectPath(digest[7:])
	if err = storage.EnsureDirectory(filepath.Dir(dest), 0700); err != nil {
		return ArtifactRef{}, err
	}
	if _, err = os.Lstat(dest); os.IsNotExist(err) {
		if err = storage.RenameFileDurable(tmpName, dest); err != nil {
			return ArtifactRef{}, err
		}
	} else if err != nil {
		return ArtifactRef{}, err
	} else {
		info, statErr := os.Lstat(dest)
		if statErr != nil {
			return ArtifactRef{}, statErr
		}
		if !info.Mode().IsRegular() {
			return ArtifactRef{}, errors.New("existing content-addressed object is not a regular file")
		}
		stored, openErr := os.Open(dest)
		if openErr != nil {
			return ArtifactRef{}, openErr
		}
		storedHash := sha256.New()
		storedSize, verifyErr := io.Copy(storedHash, stored)
		closeErr := stored.Close()
		if verifyErr != nil {
			return ArtifactRef{}, verifyErr
		}
		if closeErr != nil {
			return ArtifactRef{}, closeErr
		}
		if storedSize != n || "sha256:"+hex.EncodeToString(storedHash.Sum(nil)) != digest {
			return ArtifactRef{}, errors.New("existing content-addressed object failed digest verification")
		}
	}
	ref := ArtifactRef{ObjectID: uuid.NewString(), Qualification: c, Prebuild: prebuild, SourceReleaseDigest: source.ReleaseDigest, SourceCommit: source.SourceCommit, SourceSnapshot: source.SourceSnapshot, SourceContentManifestSHA256: source.SourceContentManifestSHA256, SourceBundleSHA256: source.BundleSHA256, DetachedSignature: detachedSignature, SignatureDigest: signatureDigest, SignerRef: signerRef, Target: target, SHA256: digest, Size: n, CreatedAt: s.now().UTC()}
	s.idx.Artifacts[ref.ObjectID] = ref
	binding[k] = ref.ObjectID
	if err = s.persist(); err != nil {
		delete(s.idx.Artifacts, ref.ObjectID)
		delete(binding, k)
		return ArtifactRef{}, err
	}
	return ref.clone(), nil
}

func samePrebuild(a, b *PrebuildIdentity) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	left, _ := json.Marshal(a)
	right, _ := json.Marshal(b)
	return bytes.Equal(left, right)
}

// AssociatePromotion appends the later canonical release operation to the
// preapproval candidate. Repeating the same association is idempotent; a
// release ID cannot be rebound to different candidate bytes or destination.
func (s *Store) AssociatePromotion(releaseID, candidateID, destinationRevisionID string, authorizationEpoch uint64, objectID string) (PromotionAssociation, error) {
	if strings.TrimSpace(releaseID) == "" || strings.TrimSpace(candidateID) == "" || strings.TrimSpace(destinationRevisionID) == "" || authorizationEpoch == 0 || strings.TrimSpace(objectID) == "" {
		return PromotionAssociation{}, errors.New("release, candidate, destination, authorization epoch, and object IDs are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ref, ok := s.idx.Artifacts[objectID]
	if !ok {
		return PromotionAssociation{}, os.ErrNotExist
	}
	if ref.Qualification.CandidateID != candidateID || ref.Qualification.DestinationRevisionID != destinationRevisionID || ref.Qualification.AuthorizationEpoch != authorizationEpoch {
		return PromotionAssociation{}, errors.New("promotion identity does not match retained qualification")
	}
	for _, old := range s.idx.Promotions {
		if old.ReleaseID == releaseID {
			if old.CandidateID == candidateID && old.DestinationRevisionID == destinationRevisionID && old.AuthorizationEpoch == authorizationEpoch && old.ObjectID == objectID {
				return old, nil
			}
			return PromotionAssociation{}, errors.New("release ID already associated with different qualification")
		}
	}
	association := PromotionAssociation{ReleaseID: releaseID, CandidateID: candidateID, DestinationRevisionID: destinationRevisionID, AuthorizationEpoch: authorizationEpoch, ObjectID: objectID, AssociatedAt: s.now().UTC()}
	s.idx.Promotions = append(s.idx.Promotions, association)
	if err := s.persist(); err != nil {
		s.idx.Promotions = s.idx.Promotions[:len(s.idx.Promotions)-1]
		return PromotionAssociation{}, err
	}
	return association, nil
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r *contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

func (s *Store) Lookup(candidate, target string) (ArtifactRef, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	oid := s.idx.ByCandidateTarget[targetKey(candidate, target)]
	ref, ok := s.idx.Artifacts[oid]
	if !ok {
		return ArtifactRef{}, os.ErrNotExist
	}
	return ref.clone(), nil
}

// The current contract allows one exact target per intent. A different
// platform alias or architecture must use a distinct Deployment Manager intent.
func (s *Store) checkIntentTargetLocked(id, target string) error {
	prefix := targetKey(id, "")
	for key := range s.idx.ByIntentTarget {
		if other, ok := strings.CutPrefix(key, prefix); ok && other != target {
			return errors.New("the retained intent already identifies another target")
		}
	}
	return nil
}

// LookupIntent returns the durable prebuild artifact bound to an intent target.
func (s *Store) LookupIntent(intentID, target string) (ArtifactRef, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	intentID, target = strings.TrimSpace(intentID), strings.TrimSpace(target)
	if err := s.checkIntentTargetLocked(intentID, target); err != nil {
		return ArtifactRef{}, err
	}
	oid := s.idx.ByIntentTarget[targetKey(intentID, target)]
	ref, ok := s.idx.Artifacts[oid]
	if !ok || ref.Prebuild == nil {
		return ArtifactRef{}, os.ErrNotExist
	}
	return ref.clone(), nil
}

// Open verifies the complete on-disk object before returning a reader, then
// seeks back to the beginning. Verification uses bounded memory.
func (s *Store) Open(objectID string) (io.ReadCloser, ArtifactRef, error) {
	s.mu.Lock()
	ref, ok := s.idx.Artifacts[objectID]
	s.mu.Unlock()
	if !ok {
		return nil, ArtifactRef{}, os.ErrNotExist
	}
	if !validDigest(ref.SHA256) || ref.Size <= 0 || (ref.Prebuild != nil && !ref.SignatureMatches()) {
		return nil, ArtifactRef{}, errors.New("invalid retained candidate metadata")
	}
	f, err := os.Open(s.objectPath(strings.TrimPrefix(ref.SHA256, "sha256:")))
	if err != nil {
		return nil, ArtifactRef{}, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, ArtifactRef{}, err
	}
	pathInfo, err := os.Lstat(s.objectPath(strings.TrimPrefix(ref.SHA256, "sha256:")))
	if err != nil {
		f.Close()
		return nil, ArtifactRef{}, err
	}
	if !info.Mode().IsRegular() || !pathInfo.Mode().IsRegular() || !os.SameFile(info, pathInfo) {
		f.Close()
		return nil, ArtifactRef{}, errors.New("stored artifact is not a regular file")
	}
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		f.Close()
		return nil, ArtifactRef{}, err
	}
	got := "sha256:" + hex.EncodeToString(h.Sum(nil))
	if got != ref.SHA256 || n != ref.Size {
		f.Close()
		return nil, ArtifactRef{}, errors.New("stored artifact digest or size mismatch")
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		f.Close()
		return nil, ArtifactRef{}, err
	}
	if ref.Prebuild != nil && ref.Prebuild.Windows != nil {
		signature, err := windowsinstaller.CertificateTableDigest(f)
		if err != nil || signature != ref.SignatureDigest {
			f.Close()
			return nil, ArtifactRef{}, errors.New("stored embedded signature mismatch")
		}
	}
	return f, ref.clone(), nil
}

func (s *Store) Pin(candidate, target string, ttl time.Duration) (Lease, error) {
	if ttl <= 0 {
		return Lease{}, errors.New("positive lease duration required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	oid := s.idx.ByCandidateTarget[targetKey(candidate, target)]
	if _, ok := s.idx.Artifacts[oid]; !ok {
		return Lease{}, os.ErrNotExist
	}
	return s.pinLocked(oid, ttl)
}

// PinObject protects one opaque retained artifact while a reader consumes it.
// Expired pins are removed by the normal owner retention pass if a reader exits
// unexpectedly before Release.
func (s *Store) PinObject(objectID string, ttl time.Duration) (Lease, error) {
	if ttl <= 0 {
		return Lease{}, errors.New("positive lease duration required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.idx.Artifacts[objectID]; !ok {
		return Lease{}, os.ErrNotExist
	}
	return s.pinLocked(objectID, ttl)
}

func (s *Store) pinLocked(objectID string, ttl time.Duration) (Lease, error) {
	l := Lease{ID: uuid.NewString(), ObjectID: objectID, ExpiresAt: s.now().Add(ttl).UTC()}
	s.idx.Leases[l.ID] = l
	if err := s.persist(); err != nil {
		delete(s.idx.Leases, l.ID)
		return Lease{}, err
	}
	return l, nil
}
func (s *Store) Release(leaseID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.idx.Leases[leaseID]; !ok {
		return os.ErrNotExist
	}
	delete(s.idx.Leases, leaseID)
	return s.persist()
}

// PruneExpired removes expired leases and any unleased artifacts whose age is
// at least olderThan. It returns the number of removed object records.
func (s *Store) PruneExpired(olderThan time.Duration) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before, err := json.Marshal(s.idx)
	if err != nil {
		return 0, err
	}
	now := s.now()
	for id, l := range s.idx.Leases {
		if !l.ExpiresAt.After(now) {
			delete(s.idx.Leases, id)
		}
	}
	leased := map[string]bool{}
	for _, l := range s.idx.Leases {
		leased[l.ObjectID] = true
	}
	ids := make([]string, 0)
	for id, r := range s.idx.Artifacts {
		if !leased[id] && now.Sub(r.CreatedAt) >= olderThan {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	removedDigests := make(map[string]struct{})
	for _, id := range ids {
		r := s.idx.Artifacts[id]
		delete(s.idx.Artifacts, id)
		if r.Prebuild != nil {
			delete(s.idx.ByIntentTarget, targetKey(r.Prebuild.CandidateIntentID, r.Target))
		}
		if r.Qualification.CandidateID != "" {
			delete(s.idx.ByCandidateTarget, targetKey(r.Qualification.CandidateID, r.Target))
		}
		removedDigests[r.SHA256] = struct{}{}
	}
	if err := s.persist(); err != nil {
		_ = json.Unmarshal(before, &s.idx)
		return 0, err
	}
	var removeErr error
	for digest := range removedDigests {
		stillReferenced := false
		for _, remaining := range s.idx.Artifacts {
			if remaining.SHA256 == digest {
				stillReferenced = true
				break
			}
		}
		if !stillReferenced {
			err := storage.RemoveFile(s.objectPath(strings.TrimPrefix(digest, "sha256:")))
			if err != nil && !os.IsNotExist(err) {
				removeErr = errors.Join(removeErr, err)
			}
		}
	}
	return len(ids), removeErr
}

func (s *Store) persist() error {
	b, err := json.MarshalIndent(s.idx, "", "  ")
	if err != nil {
		return err
	}
	_, err = storage.WriteReaderAtomic(filepath.Join(s.root, "index.json"), bytes.NewReader(b), 0600)
	return err
}

// FileDigest streams an artifact through SHA-256 without retaining package bytes in memory.
func FileDigest(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return "sha256:" + hex.EncodeToString(hash.Sum(nil)), nil
}
