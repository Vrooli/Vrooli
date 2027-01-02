// Package deploy provides an HTTP client for deploying desktop artifacts through LPBS.
//
// The client discovers the local LPBS instance via api-core/discovery, authenticates
// with a service bearer token, and orchestrates the artifact upload flow
// (presign → S3 upload → commit) through LPBS's remote profile proxy.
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

	"scenario-to-desktop-api/artifactcustody"

	"github.com/vrooli/api-core/desktopupdate"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/lpbsidentity"
	"github.com/vrooli/api-core/servicetoken"
	"github.com/vrooli/api-core/targetmodel"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	listv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	listconnect "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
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
type RemoteProfile = ramp.RemoteProfile

// ServiceAuthStatus describes LPBS service-to-service auth readiness.
type ServiceAuthStatus struct {
	ServiceAuthConfigured bool   `json:"service_auth_configured"`
	ServiceAuthMode       string `json:"service_auth_mode"`
}

// UploadRequest describes one artifact to upload.
type RetainedArtifact struct {
	Bytes io.ReaderAt
	Ref   artifactcustody.ArtifactRef
}

type UploadRequest struct {
	Retained               *RetainedArtifact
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
	windowsPackage         *desktopupdate.WindowsPackage
}

// UploadResult is the outcome of a single artifact upload.
type UploadResult struct {
	SHA256            string `json:"sha256"`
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
	return (ramp.WebsiteClient{Request: c.adminRequest}).ListRemoteProfiles(ctx)
}

func (c *LPBSClient) TestRemoteProfile(ctx context.Context, profileTag string) error {
	profileID, err := (ramp.WebsiteClient{Request: c.adminRequest}).ResolveProfileID(ctx, profileTag)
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
func (c *LPBSClient) ProxyRequest(ctx context.Context, tag, method, path string, payload any) ([]byte, error) {
	return (ramp.WebsiteClient{Request: c.adminRequest}).ProxyRequest(ctx, tag, method, path, payload)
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
		"metadata":        map[string]any{"kind": "component"},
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

// PrepareAppList asks a remote LPBS for the list of apps that its records
// describe now, encoded and unsigned.
func (c *LPBSClient) PrepareAppList(ctx context.Context, remoteProfile string) (*listv1.PrepareAppListResponse, error) {
	response := &listv1.PrepareAppListResponse{}
	return response, c.appListProcedure(ctx, remoteProfile, listconnect.AppListReleaseServicePrepareAppListProcedure, &listv1.PrepareAppListRequest{}, response)
}

// PublishAppList serves an already signed list from a remote LPBS.
func (c *LPBSClient) PublishAppList(ctx context.Context, remoteProfile string, signed *listv1.SignedAppList) (*listv1.PublishAppListResponse, error) {
	response := &listv1.PublishAppListResponse{}
	return response, c.appListProcedure(ctx, remoteProfile, listconnect.AppListReleaseServicePublishAppListProcedure, &listv1.PublishAppListRequest{Signed: signed}, response)
}

func (c *LPBSClient) appListProcedure(ctx context.Context, remoteProfile, procedure string, request, response proto.Message) error {
	body, err := protojson.Marshal(request)
	if err != nil {
		return err
	}
	answer, err := c.ProxyRequest(ctx, remoteProfile, http.MethodPost, procedure, json.RawMessage(body))
	if err != nil {
		return err
	}
	return protojson.Unmarshal(answer, response)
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
	var manifest *MonetizationManifest
	var err error
	if req.Retained != nil {
		ref := req.Retained.Ref
		q := ref.Qualification
		if req.Retained.Bytes == nil || req.FilePath != "" || ref.Prebuild == nil ||
			strings.TrimSpace(req.ReleaseID) == "" || strings.TrimSpace(req.ReadinessReviewKey) == "" || req.AuthorizationEpoch == 0 ||
			req.CandidateID != q.CandidateID || req.DestinationRevisionID != q.DestinationRevisionID || req.AuthorizationEpoch != q.AuthorizationEpoch ||
			req.ArtifactManifestDigest != q.ArtifactManifestDigest || req.Platform != q.Target || req.GitCommitHash != q.CandidateCommit ||
			req.Channel != q.Channel || req.ScenarioName != q.Scenario || req.Platform != ref.Target || req.ExpectedArtifactDigest != ref.SHA256 ||
			req.GitCommitHash != ref.SourceCommit || ref.Size <= 0 || !ref.SignatureMatches() || ref.Prebuild.SourceBuildIdentity.BuildInputs["desktop.version"] != req.ReleaseVersion {
			return nil, errors.New("release upload does not match the signed custody record")
		}
		declaration := ref.Prebuild.SourceBuildIdentity.BuildInputs["desktop.monetization"]
		if declaration != "null" {
			manifest, err = parseMonetization([]byte(declaration))
		}
	} else {
		if platform, _, _ := targetmodel.ProjectDesktopPlatform(req.Platform); platform == "windows" && req.ReleaseID != "" {
			return nil, errors.New("Windows release staging requires the retained installer")
		}
		manifest, err = LoadMonetizationManifest("", req.ScenarioName)
	}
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

	// Private staging reads the selected path. Release staging never resolves
	// a path, signing sidecar or entitlement policy from the current checkout.
	var f io.ReadSeeker
	filename := filepath.Base(req.FilePath)
	if a := req.Retained; a != nil {
		f = io.NewSectionReader(a.Bytes, 0, a.Ref.Size)
		filename = req.ScenarioName + "-" + req.ReleaseVersion
		switch a.Ref.Prebuild.Targets[0].Format {
		case "nsis":
			filename += ".exe"
		case "appimage":
			filename += ".AppImage"
		default:
			return nil, errors.New("unsupported retained desktop format")
		}
	} else {
		path, err := os.Open(req.FilePath)
		if err != nil {
			return nil, fmt.Errorf("open artifact: %w", err)
		}
		defer path.Close()
		f = path
	}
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

	contentType := inferContentType(filename)
	proof, err := checkedAppImageProof(req, filename, sha512Hex)
	if err != nil {
		return nil, err
	}
	upload := *req
	upload.linuxAppImageProof = proof
	if req.Retained != nil && req.Retained.Ref.Prebuild.Windows != nil {
		ref := req.Retained.Ref
		receipt, err := desktopupdate.BindWindows(desktopupdate.WindowsPackage{
			TargetID: ref.Target, Version: req.ReleaseVersion, SourceCommit: ref.SourceCommit, ObjectID: ref.ObjectID,
			Installer: ref.SHA256, InstallerBytes: ref.Size, SignatureDigest: ref.SignatureDigest, SignerRef: ref.SignerRef,
		}, ref.Prebuild.SourceBuildIdentity.BuildInputs)
		if err != nil {
			return nil, err
		}
		upload.windowsPackage = &receipt
	}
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
	var verifiedSHA256, verifiedSHA512 string
	if a := req.Retained; a != nil {
		verifiedSHA256, verifiedSHA512, err = hashArtifactReader(io.NewSectionReader(a.Bytes, 0, a.Ref.Size))
	} else {
		verifiedSHA256, verifiedSHA512, err = hashArtifact(req.FilePath)
	}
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

	return &UploadResult{
		ArtifactID:        artifactID,
		Platform:          req.Platform,
		SHA512:            sha512Hex,
		SHA256:            sha256Hex,
		DestinationObject: fmt.Sprintf("s3://%s/%s", presignResp.Bucket, presignResp.ObjectKey),
	}, nil
}

func hashArtifact(path string) (string, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	return hashArtifactReader(f)
}

func hashArtifactReader(f io.Reader) (string, string, error) {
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
	if section, ok := body.(*io.SectionReader); ok {
		httpReq.ContentLength = section.Size()
	} else if f, ok := body.(*os.File); ok {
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
	if req.windowsPackage != nil {
		metadata[desktopupdate.WindowsMetadata] = req.windowsPackage
		metadata[desktopupdate.WindowsDigest], _ = req.windowsPackage.Digest()
		metadata["channel"] = req.Channel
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
