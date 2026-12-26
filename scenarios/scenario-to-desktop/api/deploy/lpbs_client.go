// Package deploy provides an HTTP client for deploying desktop artifacts through LPBS.
//
// The client discovers the local LPBS instance via api-core/discovery, authenticates
// with a service bearer token, and orchestrates the artifact upload flow
// (presign → S3 upload → commit → apply) through LPBS's remote profile proxy.
package deploy

import (
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/lpbsidentity"
	"github.com/vrooli/api-core/servicetoken"
	"github.com/vrooli/api-core/targetmodel"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	component "github.com/vrooli/vrooli/packages/desktop-component"
)

// BaseURLResolver abstracts URL resolution for testability.
type BaseURLResolver func(ctx context.Context) (string, error)

// HTTPDoer abstracts HTTP operations for testability.
type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// LPBSClient calls LPBS admin endpoints to deploy desktop artifacts.
type LPBSClient struct {
	resolver    BaseURLResolver
	httpClient  HTTPDoer
	token       string
	legacyToken func() string
	tokens      *servicetoken.Tokens
}

// NewLPBSClient creates a client that discovers LPBS via the given scenario name
// and authenticates with the provided service token.
func NewLPBSClient(scenarioName, serviceToken string) *LPBSClient {
	client := &LPBSClient{
		resolver: func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, scenarioName)
		},
		httpClient: &http.Client{Timeout: 10 * time.Minute},
		token:      serviceToken,
	}
	client.tokens = scenarioToDesktopLPBSTokens()
	return client
}

// NewLPBSClientWithLegacyResolver keeps the shared bearer lazy so the old
// credential is not read when the scoped service identity succeeds.
func NewLPBSClientWithLegacyResolver(scenarioName string, resolveLegacy func() string) *LPBSClient {
	client := NewLPBSClient(scenarioName, "")
	client.legacyToken = resolveLegacy
	return client
}

func scenarioToDesktopLPBSTokens() *servicetoken.Tokens {
	role := lpbsidentity.ScenarioToDesktopDeployment
	return servicetoken.New(servicetoken.Config{
		Name:   "scenario-to-desktop " + role.Label,
		Expect: servicetoken.ExpectIdentity(role.Principal("scenario-to-desktop"), role.Audience, role.Scope),
		Credential: func(ctx context.Context) (string, error) {
			authority, err := credentialauthority.Default()
			if err != nil {
				return "", err
			}
			identity, err := credentialauthority.ParseIdentity(role.CredentialIdentity("scenario-to-desktop"))
			if err != nil {
				return "", err
			}
			before := authority.Status(identity, "credential")
			if string(before.ProviderState) != "available" {
				return "", fmt.Errorf("LPBS scoped credential authority unavailable")
			}
			if !before.Configured {
				return "", credentialauthority.ErrUnconfigured
			}
			if strings.TrimSpace(before.Version) == "" {
				return "", fmt.Errorf("LPBS scoped credential has no active version")
			}
			credential, _, err := authority.ReadActiveExpected(identity, "credential", before.Version)
			if err != nil {
				return "", fmt.Errorf("resolve LPBS scoped credential: %w", err)
			}
			return credential, nil
		},
		MinRemaining: servicetoken.DefaultRefreshMargin,
		Describe: func(kind, cause error) error {
			if cause != nil {
				return fmt.Errorf("%w: %w", kind, cause)
			}
			return kind
		},
	}, servicetoken.WithExchanger(servicetoken.AuthenticatorExchanger(&http.Client{Timeout: 5 * time.Second}, func(ctx context.Context) (string, error) {
		if configured := strings.TrimSpace(os.Getenv("SCENARIO_AUTHENTICATOR_API_URL")); configured != "" {
			return strings.TrimRight(configured, "/"), nil
		}
		return discovery.ResolveScenarioURLDefault(ctx, "scenario-authenticator")
	})))
}

// NewLPBSClientWithResolver creates a client with custom resolver and HTTP client (for testing).
func NewLPBSClientWithResolver(resolver BaseURLResolver, httpClient HTTPDoer, token string) *LPBSClient {
	return &LPBSClient{
		resolver:   resolver,
		httpClient: httpClient,
		token:      token,
	}
}

func (c *LPBSClient) authorization(ctx context.Context) (string, error) {
	if c.tokens != nil {
		return resolveScenarioToDesktopLPBSAuthorizationLazy(ctx, c.tokens, func() string {
			if c.legacyToken != nil {
				return c.legacyToken()
			}
			return c.token
		})
	}
	if strings.TrimSpace(c.token) != "" {
		return "Bearer " + c.token, nil
	}
	return "", errors.New("LPBS service identity unavailable")
}

// ResolveScenarioToDesktopLPBSAuthorization prefers its scoped service role.
// The shared bearer is a recovery bridge only while authority confirms the
// scoped principal is unissued; exchange and identity failures fail closed.
func ResolveScenarioToDesktopLPBSAuthorization(ctx context.Context, legacyToken string) (string, error) {
	return resolveScenarioToDesktopLPBSAuthorizationLazy(ctx, scenarioToDesktopLPBSTokens(), func() string { return legacyToken })
}

// ResolveScenarioToDesktopLPBSAuthorizationLazy resolves the recovery bearer
// only when the scoped role is confirmed unissued.
func ResolveScenarioToDesktopLPBSAuthorizationLazy(ctx context.Context, resolveLegacy func() string) (string, error) {
	return resolveScenarioToDesktopLPBSAuthorizationLazy(ctx, scenarioToDesktopLPBSTokens(), resolveLegacy)
}

type serviceAuthorizationSource interface {
	Authorization(context.Context) (string, error)
}

func resolveScenarioToDesktopLPBSAuthorization(ctx context.Context, tokens serviceAuthorizationSource, legacyToken string) (string, error) {
	return resolveScenarioToDesktopLPBSAuthorizationLazy(ctx, tokens, func() string { return legacyToken })
}

func resolveScenarioToDesktopLPBSAuthorizationLazy(ctx context.Context, tokens serviceAuthorizationSource, resolveLegacy func() string) (string, error) {
	if tokens == nil {
		return "", errors.New("LPBS service identity unavailable")
	}
	authorization, err := tokens.Authorization(ctx)
	if err == nil && strings.TrimSpace(authorization) != "" {
		return authorization, nil
	}
	if !errors.Is(err, servicetoken.ErrNotIssued) || !errors.Is(err, credentialauthority.ErrUnconfigured) {
		return "", errors.New("LPBS scoped service identity unavailable")
	}
	legacyToken := ""
	if resolveLegacy != nil {
		legacyToken = strings.TrimSpace(resolveLegacy())
	}
	if legacyToken == "" {
		return "", errors.New("LPBS service identity unavailable")
	}
	return "Bearer " + strings.TrimSpace(legacyToken), nil
}

// RemoteProfile represents an LPBS remote profile.
type RemoteProfile struct {
	ID      int64  `json:"id"`
	Tag     string `json:"tag"`
	APIBase string `json:"api_base"`
	Status  string `json:"status"`
}

// ServiceAuthStatus describes LPBS service-to-service auth readiness.
type ServiceAuthStatus struct {
	ServiceAuthConfigured bool   `json:"service_auth_configured"`
	ServiceAuthMode       string `json:"service_auth_mode"`
}

// UploadRequest describes one artifact to upload.
type UploadRequest struct {
	RemoteProfile          string
	ScenarioName           string
	AppKey                 string
	Platform               string
	FilePath               string
	ReleaseVersion         string
	ReleaseNotes           string
	GitCommitHash          string
	ReleaseID              string
	CandidateID            string
	DestinationRevisionID  string
	AuthorizationEpoch     uint64
	ReadinessReviewKey     string
	Channel                string
	ArtifactManifestDigest string
	AppImageSignature      *AppImageSignatureIdentity
	ExpectedArtifactDigest string
	linuxAppImageProof     *linuxAppImageProof
}

// UploadResult is the outcome of a single artifact upload.
type UploadResult struct {
	ArtifactID        int64  `json:"artifact_id"`
	Platform          string `json:"platform"`
	SHA512            string `json:"sha512"`
	DestinationObject string `json:"destination_object,omitempty"`
}

type ComponentPublishRequest struct {
	RemoteProfile string
	Entry         component.SignedEntry
	ArchivePath   string
	Platform      string
}

type ComponentPublishResult struct {
	ArtifactID int64  `json:"artifact_id"`
	SHA256     string `json:"sha256"`
	Size       int64  `json:"size"`
}

// ListRemoteProfiles returns all remote profiles from the local LPBS.
func (c *LPBSClient) ListRemoteProfiles(ctx context.Context) ([]RemoteProfile, error) {
	body, err := c.adminRequest(ctx, "GET", "/api/v1/admin/remote-profiles", nil)
	if err != nil {
		return nil, fmt.Errorf("list remote profiles: %w", err)
	}
	var profiles []RemoteProfile
	if err := json.Unmarshal(body, &profiles); err == nil {
		return profiles, nil
	}
	var wrapped struct {
		Profiles []RemoteProfile `json:"profiles"`
	}
	if err := json.Unmarshal(body, &wrapped); err != nil {
		return nil, fmt.Errorf("decode remote profiles: %w", err)
	}
	return wrapped.Profiles, nil
}

// TestRemoteProfile validates that a remote profile has an active session.
func (c *LPBSClient) TestRemoteProfile(ctx context.Context, profileTag string) error {
	profileID, err := c.resolveProfileID(ctx, profileTag)
	if err != nil {
		return err
	}
	_, err = c.adminRequest(ctx, "POST",
		"/api/v1/admin/remote-profiles/"+url.PathEscape(profileID)+"/test", nil)
	if err != nil {
		return fmt.Errorf("test remote profile %q: %w", profileTag, err)
	}
	return nil
}

// GetServiceAuthStatus returns LPBS service-auth readiness from /api/v1/usage/health.
func (c *LPBSClient) GetServiceAuthStatus(ctx context.Context) (*ServiceAuthStatus, error) {
	body, err := c.adminRequest(ctx, "GET", "/api/v1/usage/health", nil)
	if err != nil {
		return nil, fmt.Errorf("get service auth status: %w", err)
	}
	var status ServiceAuthStatus
	if err := json.Unmarshal(body, &status); err != nil {
		return nil, fmt.Errorf("decode service auth status: %w", err)
	}
	return &status, nil
}

// ProxyRequest forwards an admin API call through a remote profile.
func (c *LPBSClient) ProxyRequest(ctx context.Context, profileTag, method, path string, payload interface{}) ([]byte, error) {
	profileID, err := c.resolveProfileID(ctx, profileTag)
	if err != nil {
		return nil, err
	}

	proxyPayload := map[string]interface{}{
		"method": method,
		"path":   path,
	}
	if payload != nil {
		payloadBytes, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("encode proxy body: %w", err)
		}
		headers := map[string]string{"Content-Type": "application/json"}
		proxyPayload["headers"] = headers
		proxyPayload["body"] = json.RawMessage(payloadBytes)
	}

	return c.adminRequest(ctx, "POST",
		"/api/v1/admin/remote-profiles/"+url.PathEscape(profileID)+"/proxy",
		proxyPayload)
}

// PublishComponent stores an already signed component through LPBS's managed
// object storage and registers its signed metadata in the public component
// catalog. The release authority signs locally; LPBS only stores and serves.
func (c *LPBSClient) PublishComponent(ctx context.Context, req ComponentPublishRequest) (*ComponentPublishResult, error) {
	if strings.TrimSpace(req.RemoteProfile) == "" || strings.TrimSpace(req.Platform) == "" || strings.TrimSpace(req.ArchivePath) == "" {
		return nil, fmt.Errorf("remote profile, platform, and archive path are required")
	}
	entry := req.Entry.Entry
	if _, err := entry.CanonicalBytes(); err != nil {
		return nil, fmt.Errorf("validate signed component entry: %w", err)
	}
	info, err := os.Stat(req.ArchivePath)
	if err != nil || !info.Mode().IsRegular() || info.Size() != entry.Size {
		return nil, fmt.Errorf("component archive size does not match the signed entry")
	}
	file, err := os.Open(req.ArchivePath)
	if err != nil {
		return nil, fmt.Errorf("open component archive: %w", err)
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return nil, fmt.Errorf("hash component archive: %w", err)
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	if digest != entry.SHA256 {
		return nil, fmt.Errorf("component archive sha256 does not match signed entry")
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("rewind component archive: %w", err)
	}
	filename := filepath.Base(req.ArchivePath)
	presignBody, err := c.ProxyRequest(ctx, req.RemoteProfile, http.MethodPost, "/admin/download-artifacts/presign-upload", map[string]any{
		"filename": filename, "content_type": "application/gzip", "app_key": entry.ID, "platform": req.Platform, "release_version": entry.Version,
		"idempotency_key": digest,
		"metadata": map[string]any{"kind": "component"},
	})
	if err != nil {
		return nil, fmt.Errorf("presign component artifact: %w", err)
	}
	var presigned presignResponse
	if err := json.Unmarshal(presignBody, &presigned); err != nil {
		return nil, fmt.Errorf("decode component presign response: %w", err)
	}
	if err := c.uploadToS3(ctx, &presigned, file, "application/gzip"); err != nil {
		return nil, err
	}
	verifiedSHA, _, err := hashArtifact(req.ArchivePath)
	if err != nil || verifiedSHA != digest {
		return nil, fmt.Errorf("component archive changed during upload")
	}
	commitBody, err := c.ProxyRequest(ctx, req.RemoteProfile, http.MethodPost, "/admin/download-artifacts/commit", map[string]any{
		"bucket": presigned.Bucket, "object_key": presigned.ObjectKey, "original_filename": filename, "content_type": "application/gzip",
		"app_key": entry.ID, "platform": req.Platform, "release_version": entry.Version, "sha256": digest,
		"metadata": map[string]any{"kind": "component"},
	})
	if err != nil {
		return nil, fmt.Errorf("commit component artifact: %w", err)
	}
	var committed struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(commitBody, &committed); err != nil || committed.ID <= 0 {
		return nil, fmt.Errorf("invalid committed component artifact response")
	}
	registerBody, err := c.ProxyRequest(ctx, req.RemoteProfile, http.MethodPost, "/admin/download-components/register", map[string]any{
		"artifact_id": committed.ID, "platform": req.Platform, "entry": req.Entry,
	})
	if err != nil {
		return nil, fmt.Errorf("register component catalog entry: %w", err)
	}
	var response struct {
		ArtifactID int64  `json:"artifact_id"`
		SHA256     string `json:"sha256"`
		Size       int64  `json:"size"`
	}
	if err := json.Unmarshal(registerBody, &response); err != nil {
		return nil, fmt.Errorf("decode component registration response: %w", err)
	}
	if response.ArtifactID != committed.ID || response.SHA256 != digest || response.Size != entry.Size {
		return nil, fmt.Errorf("component registration identity mismatch")
	}
	result := ComponentPublishResult{ArtifactID: response.ArtifactID, SHA256: response.SHA256, Size: response.Size}
	return &result, nil
}

// UploadArtifact orchestrates staging for one artifact:
//  1. Proxy → presign-upload → get S3 URL
//  2. HTTP PUT to S3 presigned URL (direct, no proxy)
//  3. Proxy → commit → register artifact
//
// Commercial release callers promote the complete target set separately so a
// partial upload never becomes visible on a channel.
func (c *LPBSClient) UploadArtifact(ctx context.Context, req *UploadRequest) (*UploadResult, error) {
	if req == nil {
		return nil, fmt.Errorf("upload request is required")
	}
	manifest, err := LoadMonetizationManifest("", req.ScenarioName)
	if err != nil {
		return nil, err
	}
	requiresEntitlement := false
	if manifest != nil {
		if strings.TrimSpace(req.AppKey) != manifest.AppKey {
			return nil, fmt.Errorf("deployment app_key %q does not match monetization manifest app_key %q", req.AppKey, manifest.AppKey)
		}
		requiresEntitlement = manifest.RequiresEntitlement != nil && *manifest.RequiresEntitlement
	}

	// Open and hash the file
	f, err := os.Open(req.FilePath)
	if err != nil {
		return nil, fmt.Errorf("open artifact: %w", err)
	}
	defer f.Close()

	sha256Hasher := sha256.New()
	sha512Hasher := sha512.New()
	hasher := io.MultiWriter(sha256Hasher, sha512Hasher)
	if _, err := io.Copy(hasher, f); err != nil {
		return nil, fmt.Errorf("hash artifact: %w", err)
	}
	sha256Hex := hex.EncodeToString(sha256Hasher.Sum(nil))
	sha512Hex := hex.EncodeToString(sha512Hasher.Sum(nil))
	if expected := req.ExpectedArtifactDigest; expected != "" && expected != "sha256:"+sha256Hex && expected != "sha512:"+sha512Hex {
		return nil, fmt.Errorf("upload bytes do not equal the approved artifact digest")
	}

	// Rewind for upload
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("rewind artifact: %w", err)
	}

	filename := filepath.Base(req.FilePath)
	contentType := inferContentType(filename)
	proof, err := checkedAppImageProof(req, filename, sha512Hex)
	if err != nil {
		return nil, err
	}
	upload := *req
	upload.linuxAppImageProof = proof
	req = &upload

	// Step 1: Presign upload
	presignResp, err := c.proxyPresign(ctx, req, filename, contentType)
	if err != nil {
		return nil, err
	}

	// Step 2: Direct S3 PUT
	if err := c.uploadToS3(ctx, presignResp, f, contentType); err != nil {
		return nil, err
	}
	// The build output is the source of truth. Re-read it after upload so a
	// file changed during the transfer cannot be committed under a stale
	// checksum or advertised as a different artifact than the bytes shipped.
	verifiedSHA256, verifiedSHA512, err := hashArtifact(req.FilePath)
	if err != nil {
		return nil, fmt.Errorf("verify artifact after upload: %w", err)
	}
	if verifiedSHA256 != sha256Hex || verifiedSHA512 != sha512Hex {
		return nil, fmt.Errorf("artifact changed during upload: checksum before=%s after=%s", sha256Hex, verifiedSHA256)
	}

	// Step 3: Commit
	artifactID, err := c.proxyCommit(ctx, req, presignResp, filename, contentType, sha256Hex, sha512Hex, requiresEntitlement, manifest)
	if err != nil {
		return nil, err
	}

	// Local packaging keeps the legacy single-asset apply behavior. A release
	// identity selects the atomic channel promotion path in DeployStage.
	if req.ReleaseID == "" {
		if err := c.proxyApply(ctx, req, artifactID, sha256Hex, requiresEntitlement, manifest, sha512Hex); err != nil {
			return nil, err
		}
	}

	return &UploadResult{
		ArtifactID:        artifactID,
		Platform:          req.Platform,
		SHA512:            sha512Hex,
		DestinationObject: fmt.Sprintf("s3://%s/%s", presignResp.Bucket, presignResp.ObjectKey),
	}, nil
}

type ChannelHead struct {
	Revision int64 `json:"revision"`
}

// ChannelPromotionReceipt is the destination-owned proof that the complete
// artifact set advanced from the revision S2D observed. Release-bound
// promotion also echoes the exact identity that authorized the effect.
type ChannelPromotionReceipt struct {
	AppKey                 string           `json:"app_key"`
	VariantKey             string           `json:"variant_key"`
	Revision               int64            `json:"revision"`
	PredecessorRevision    int64            `json:"predecessor_revision"`
	ArtifactIDs            map[string]int64 `json:"artifact_ids"`
	ReleaseID              string           `json:"release_id,omitempty"`
	ArtifactManifestDigest string           `json:"artifact_manifest_digest,omitempty"`
	CandidateID            string           `json:"candidate_id,omitempty"`
	DestinationRevisionID  string           `json:"destination_revision_id,omitempty"`
	AuthorizationEpoch     uint64           `json:"authorization_epoch,omitempty"`
	ReadinessReviewKey     string           `json:"readiness_review_key,omitempty"`
}

// GetChannelHead returns the current destination revision. A missing head is
// the initial revision zero and is safe for the first commercial promotion.
func (c *LPBSClient) GetChannelHead(ctx context.Context, req *UploadRequest) (*ChannelHead, error) {
	variantKey := req.Channel
	if variantKey == "" || variantKey == "stable" {
		variantKey = "default"
	}
	path := "/admin/download-channels/head?app_key=" + url.QueryEscape(req.AppKey) + "&variant_key=" + url.QueryEscape(variantKey)
	body, err := c.ProxyRequest(ctx, req.RemoteProfile, "GET", path, nil)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "status 404") {
			return &ChannelHead{}, nil
		}
		return nil, fmt.Errorf("get channel head: %w", err)
	}
	var head ChannelHead
	if err := json.Unmarshal(body, &head); err != nil {
		return nil, fmt.Errorf("decode channel head: %w", err)
	}
	return &head, nil
}

func (c *LPBSClient) PromoteChannel(ctx context.Context, req *UploadRequest, artifacts []UploadResult) error {
	if req == nil || req.ReleaseID == "" {
		return fmt.Errorf("release-bound upload request is required")
	}
	if strings.TrimSpace(req.ArtifactManifestDigest) == "" || strings.TrimSpace(req.CandidateID) == "" || strings.TrimSpace(req.DestinationRevisionID) == "" || req.AuthorizationEpoch == 0 || strings.TrimSpace(req.ReadinessReviewKey) == "" {
		return fmt.Errorf("release-bound promotion requires manifest, candidate, destination, authorization epoch, and readiness review identity")
	}
	head, err := c.GetChannelHead(ctx, req)
	if err != nil {
		return err
	}
	variantKey := req.Channel
	if variantKey == "" || variantKey == "stable" {
		variantKey = "default"
	}
	artifactIDs, err := projectPromotionArtifacts(artifacts)
	if err != nil {
		return err
	}
	if len(artifactIDs) == 0 {
		return fmt.Errorf("promotion requires at least one artifact")
	}
	body, err := c.ProxyRequest(ctx, req.RemoteProfile, "POST", "/admin/download-channels/promote", map[string]interface{}{
		"app_key": req.AppKey, "variant_key": variantKey,
		"expected_revision": head.Revision, "artifact_ids": artifactIDs,
		"release_id":               req.ReleaseID,
		"artifact_manifest_digest": req.ArtifactManifestDigest,
		"candidate_id":             req.CandidateID,
		"destination_revision_id":  req.DestinationRevisionID,
		"authorization_epoch":      req.AuthorizationEpoch,
		"readiness_review_key":     req.ReadinessReviewKey,
	})
	if err != nil {
		return fmt.Errorf("promote channel: %w", err)
	}
	var receipt ChannelPromotionReceipt
	if err := json.Unmarshal(body, &receipt); err != nil {
		return fmt.Errorf("decode channel promotion receipt: %w", err)
	}
	if receipt.AppKey != req.AppKey || receipt.VariantKey != variantKey || receipt.PredecessorRevision != head.Revision || receipt.Revision != head.Revision+1 {
		return fmt.Errorf("channel promotion receipt does not match observed predecessor")
	}
	if len(receipt.ArtifactIDs) != len(artifactIDs) {
		return fmt.Errorf("channel promotion receipt does not contain the complete artifact set")
	}
	for platform, artifactID := range artifactIDs {
		if receipt.ArtifactIDs[platform] != artifactID {
			return fmt.Errorf("channel promotion receipt artifact %q does not match request", platform)
		}
	}
	if receipt.ReleaseID != req.ReleaseID || receipt.ArtifactManifestDigest != req.ArtifactManifestDigest || receipt.CandidateID != req.CandidateID || receipt.DestinationRevisionID != req.DestinationRevisionID || receipt.AuthorizationEpoch != req.AuthorizationEpoch || receipt.ReadinessReviewKey != req.ReadinessReviewKey {
		return fmt.Errorf("channel promotion receipt does not match release identity")
	}
	return nil
}

// projectPromotionArtifacts maps each uploaded target identifier to the
// operating-system platform the LPBS catalog keys on. It refuses an unknown
// target and refuses two architectures colliding on one platform, so a
// promotion can never silently drop an architecture.
func projectPromotionArtifacts(artifacts []UploadResult) (map[string]int64, error) {
	artifactIDs := make(map[string]int64, len(artifacts))
	resolvedTargets := make(map[string]string, len(artifacts))
	for _, artifact := range artifacts {
		if artifact.Platform == "" || artifact.ArtifactID <= 0 {
			return nil, fmt.Errorf("promotion artifact identity is incomplete")
		}
		osPlatform, _, err := targetmodel.ProjectDesktopPlatform(artifact.Platform)
		if err != nil {
			return nil, fmt.Errorf("promotion artifact platform %q: %w", artifact.Platform, err)
		}
		if prior, exists := resolvedTargets[osPlatform]; exists && prior != artifact.Platform {
			return nil, fmt.Errorf("promotion maps targets %q and %q to platform %q; one architecture per platform is supported", prior, artifact.Platform, osPlatform)
		}
		resolvedTargets[osPlatform] = artifact.Platform
		artifactIDs[osPlatform] = artifact.ArtifactID
	}
	return artifactIDs, nil
}

func hashArtifact(path string) (string, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	sha256Hasher := sha256.New()
	sha512Hasher := sha512.New()
	if _, err := io.Copy(io.MultiWriter(sha256Hasher, sha512Hasher), f); err != nil {
		return "", "", err
	}
	return hex.EncodeToString(sha256Hasher.Sum(nil)), hex.EncodeToString(sha512Hasher.Sum(nil)), nil
}

// DeriveUpdateURL returns the update URL for an app from the remote profile's API base.
func (c *LPBSClient) DeriveUpdateURL(ctx context.Context, profileTag, appKey string) (string, error) {
	profiles, err := c.ListRemoteProfiles(ctx)
	if err != nil {
		return "", err
	}
	for _, p := range profiles {
		if p.Tag == profileTag {
			base := strings.TrimRight(p.APIBase, "/")
			return base + "/updates/" + appKey, nil
		}
	}
	return "", fmt.Errorf("remote profile %q not found", profileTag)
}

// --- internal helpers ---

type presignResponse struct {
	UploadURL       string            `json:"upload_url"`
	RequiredHeaders map[string]string `json:"required_headers"`
	Bucket          string            `json:"bucket"`
	ObjectKey       string            `json:"object_key"`
}

func (c *LPBSClient) proxyPresign(ctx context.Context, req *UploadRequest, filename, contentType string) (*presignResponse, error) {
	body, err := c.ProxyRequest(ctx, req.RemoteProfile, "POST",
		"/admin/download-artifacts/presign-upload",
		map[string]interface{}{
			"filename":        filename,
			"content_type":    contentType,
			"app_key":         req.AppKey,
			"platform":        req.Platform,
			"release_version": req.ReleaseVersion,
		})
	if err != nil {
		return nil, fmt.Errorf("presign upload: %w", err)
	}
	var resp presignResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, fmt.Errorf("decode presign response: %w", err)
	}
	return &resp, nil
}

func (c *LPBSClient) uploadToS3(ctx context.Context, presign *presignResponse, body io.Reader, contentType string) error {
	httpReq, err := http.NewRequestWithContext(ctx, "PUT", presign.UploadURL, body)
	if err != nil {
		return fmt.Errorf("create S3 request: %w", err)
	}

	// Some S3-compatible endpoints reject chunked transfer encoding. When uploading
	// a real file, set Content-Length explicitly to force a non-chunked request.
	//
	// NOTE: This must be best-effort. If we can't determine length, we keep the
	// default net/http behavior.
	if f, ok := body.(*os.File); ok {
		if st, statErr := f.Stat(); statErr == nil {
			if off, offErr := f.Seek(0, io.SeekCurrent); offErr == nil {
				remaining := st.Size() - off
				if remaining >= 0 {
					httpReq.ContentLength = remaining
				}
			}
		}
	}

	for key, value := range presign.RequiredHeaders {
		if strings.EqualFold(key, "host") || strings.TrimSpace(value) == "" {
			continue
		}
		httpReq.Header.Set(key, value)
	}
	if httpReq.Header.Get("Content-Type") == "" {
		httpReq.Header.Set("Content-Type", contentType)
	}

	doer := c.httpClient
	if client, ok := c.httpClient.(*http.Client); ok {
		// A presigned upload URL is a bearer capability. Never forward it through
		// a redirect to a host outside the storage provider's signed destination.
		copy := *client
		copy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		doer = &copy
	}
	resp, err := doer.Do(httpReq)
	if err != nil {
		return fmt.Errorf("S3 upload: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("S3 upload failed (status %d): %s", resp.StatusCode, string(errBody))
	}
	return nil
}

func (c *LPBSClient) proxyCommit(ctx context.Context, req *UploadRequest, presign *presignResponse, filename, contentType, sha256Hex, sha512Hex string, requiresEntitlement bool, manifest *MonetizationManifest) (int64, error) {
	commitPayload := map[string]interface{}{
		"bucket":                   presign.Bucket,
		"object_key":               presign.ObjectKey,
		"original_filename":        filename,
		"content_type":             contentType,
		"app_key":                  req.AppKey,
		"platform":                 req.Platform,
		"release_version":          req.ReleaseVersion,
		"sha256":                   sha256Hex,
		"sha512":                   sha512Hex,
		"metadata":                 artifactMetadata(req, manifest, sha256Hex, sha512Hex, requiresEntitlement),
		"git_commit_hash":          req.GitCommitHash,
		"artifact_manifest_digest": req.ArtifactManifestDigest,
	}
	if req.ReleaseID != "" {
		commitPayload["release_id"] = req.ReleaseID
	}
	body, err := c.ProxyRequest(ctx, req.RemoteProfile, "POST",
		"/admin/download-artifacts/commit",
		commitPayload)
	if err != nil {
		return 0, fmt.Errorf("commit artifact: %w", err)
	}
	var resp struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, fmt.Errorf("decode commit response: %w", err)
	}
	return resp.ID, nil
}

func (c *LPBSClient) proxyApply(ctx context.Context, req *UploadRequest, artifactID int64, checksum string, requiresEntitlement bool, manifest *MonetizationManifest, sha512Hex string) error {
	payload := map[string]interface{}{
		"app_key":              req.AppKey,
		"platform":             req.Platform,
		"artifact_id":          artifactID,
		"release_version":      req.ReleaseVersion,
		"checksum":             checksum,
		"requires_entitlement": requiresEntitlement,
		"metadata":             artifactMetadata(req, manifest, checksum, sha512Hex, requiresEntitlement),
	}
	if strings.TrimSpace(req.ReleaseNotes) != "" {
		payload["release_notes"] = strings.TrimSpace(req.ReleaseNotes)
	}
	if req.Channel != "" {
		variantKey := req.Channel
		if variantKey == "stable" {
			variantKey = "default"
		}
		payload["variant_key"] = variantKey
	}

	_, err := c.ProxyRequest(ctx, req.RemoteProfile, "POST",
		"/admin/download-assets/apply", payload)
	if err != nil {
		return fmt.Errorf("apply asset: %w", err)
	}
	return nil
}

// artifactMetadata is the release manifest carried with the managed asset. It
// is derived from the built file and the scenario declaration in the same
// upload transaction, so LPBS does not need a second hand-typed release
// registration step.
func artifactMetadata(req *UploadRequest, manifest *MonetizationManifest, sha256Hex, sha512Hex string, requiresEntitlement bool) map[string]interface{} {
	metadata := map[string]interface{}{
		"app_key":              req.AppKey,
		"platform":             req.Platform,
		"release_version":      req.ReleaseVersion,
		"sha256":               sha256Hex,
		"sha512":               sha512Hex,
		"requires_entitlement": requiresEntitlement,
	}
	if strings.TrimSpace(req.ReleaseID) != "" {
		metadata["release_id"] = strings.TrimSpace(req.ReleaseID)
		metadata["artifact_manifest_digest"] = strings.TrimSpace(req.ArtifactManifestDigest)
		metadata["candidate_id"] = strings.TrimSpace(req.CandidateID)
		metadata["destination_revision_id"] = strings.TrimSpace(req.DestinationRevisionID)
		metadata["authorization_epoch"] = req.AuthorizationEpoch
		metadata["readiness_review_key"] = strings.TrimSpace(req.ReadinessReviewKey)
	}
	if req.linuxAppImageProof != nil {
		metadata["linux_appimage_proof"] = req.linuxAppImageProof
	}
	if manifest != nil {
		metadata["bundle_key"] = manifest.BundleKey
		metadata["manifest_version"] = manifest.Version
	}
	return metadata
}

// adminRequest makes an authenticated request to the local LPBS instance.
func (c *LPBSClient) adminRequest(ctx context.Context, method, path string, payload interface{}) ([]byte, error) {
	baseURL, err := c.resolver(ctx)
	if err != nil {
		return nil, fmt.Errorf("resolve LPBS URL: %w", err)
	}

	fullURL := strings.TrimRight(baseURL, "/") + path

	var bodyReader io.Reader
	if payload != nil {
		payloadBytes, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("encode request: %w", err)
		}
		bodyReader = strings.NewReader(string(payloadBytes))
	}

	req, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	authorization, err := c.authorization(ctx)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", authorization)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("%s %s returned %d: %s", method, path, resp.StatusCode, string(respBody))
	}

	return respBody, nil
}

// resolveProfileID looks up a remote profile by tag and returns its ID as a string.
func (c *LPBSClient) resolveProfileID(ctx context.Context, profileTag string) (string, error) {
	profiles, err := c.ListRemoteProfiles(ctx)
	if err != nil {
		return "", err
	}
	for _, p := range profiles {
		if p.Tag == profileTag {
			return fmt.Sprintf("%d", p.ID), nil
		}
	}
	return "", fmt.Errorf("remote profile %q not found", profileTag)
}

// inferContentType returns a MIME type based on the file extension.
func inferContentType(filename string) string {
	ext := strings.ToLower(filepath.Ext(filename))
	switch ext {
	case ".exe", ".msi":
		return "application/octet-stream"
	case ".dmg":
		return "application/x-apple-diskimage"
	case ".zip":
		return "application/zip"
	case ".tar.gz", ".tgz":
		return "application/gzip"
	case ".deb":
		return "application/vnd.debian.binary-package"
	case ".rpm":
		return "application/x-rpm"
	case ".appimage":
		return "application/octet-stream"
	case ".yml", ".yaml":
		return "text/yaml"
	default:
		return "application/octet-stream"
	}
}
