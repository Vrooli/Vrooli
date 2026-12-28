package candidateartifact

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/servicetoken"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/releases"
	releasesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/releases/releasesv1connect"
)

const (
	s2cReaderPrincipal = "scenario-to-desktop-scenario-to-cloud-reader"
	s2cReaderResource  = "scenario-to-cloud"
	s2cReaderAudience  = "scenario-authenticator:default"
	s2cReaderScope     = "scenario-to-cloud:read"
)

type S2CClient struct {
	baseURL    func(context.Context) (string, error)
	tokens     *servicetoken.Tokens
	httpClient *http.Client
}

func NewS2CClient() *S2CClient {
	tokens := servicetoken.New(servicetoken.Config{
		Name:   "scenario-to-desktop immutable S2C source reader",
		Expect: servicetoken.ExpectIdentity(s2cReaderPrincipal, s2cReaderAudience, s2cReaderScope),
		Credential: func(context.Context) (string, error) {
			authority, err := credentialauthority.Default()
			if err != nil {
				return "", err
			}
			identity, err := credentialauthority.ParseIdentity("scenario-authenticator/service-principal/" + s2cReaderPrincipal + "/" + s2cReaderResource)
			if err != nil {
				return "", err
			}
			return authority.Require(identity, "credential")
		},
	}, servicetoken.WithExchanger(servicetoken.AuthenticatorExchanger(&http.Client{Timeout: 5 * time.Second}, func(ctx context.Context) (string, error) {
		return discovery.ResolveScenarioURLDefault(ctx, "scenario-authenticator")
	})))
	return &S2CClient{
		baseURL: func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "scenario-to-cloud")
		},
		tokens: tokens, httpClient: &http.Client{Timeout: 45 * time.Minute},
	}
}

func (c *S2CClient) authorization(ctx context.Context) (string, error) {
	if c == nil || c.tokens == nil {
		return "", fmt.Errorf("S2C read identity unavailable")
	}
	return c.tokens.Authorization(ctx)
}

func (c *S2CClient) GetRelease(ctx context.Context, digest string) (ReleaseMetadata, error) {
	digest = strings.TrimSpace(digest)
	if !validReleaseDigest(digest) {
		return ReleaseMetadata{}, fmt.Errorf("invalid S2C release digest")
	}
	base, err := c.baseURL(ctx)
	if err != nil {
		return ReleaseMetadata{}, err
	}
	authorization, err := c.authorization(ctx)
	if err != nil {
		return ReleaseMetadata{}, fmt.Errorf("S2C read service identity: %w", err)
	}
	httpClient := c.httpClient
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	client := releasesconnect.NewReleasesServiceClient(httpClient, strings.TrimRight(base, "/"), connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, request connect.AnyRequest) (connect.AnyResponse, error) {
			request.Header().Set("Authorization", authorization)
			return next(ctx, request)
		}
	})))
	response, err := client.GetRelease(ctx, connect.NewRequest(&releasesv1.GetReleaseRequest{ReleaseDigest: digest}))
	if err != nil {
		return ReleaseMetadata{}, fmt.Errorf("read S2C immutable release metadata: %w", err)
	}
	if response.Msg == nil || response.Msg.GetSchemaVersion() != "1" || response.Msg.GetRelease() == nil {
		return ReleaseMetadata{}, fmt.Errorf("S2C release metadata response is incomplete")
	}
	release := response.Msg.GetRelease()
	inputs, manifest := release.GetInputs(), release.GetManifest()
	if inputs == nil || inputs.GetSource() == nil || inputs.GetBundle() == nil || manifest == nil {
		return ReleaseMetadata{}, fmt.Errorf("S2C release metadata omits source or bundle identity")
	}
	source, bundle := inputs.GetSource(), inputs.GetBundle()
	if release.GetReleaseDigest() != digest || manifest.GetReleaseDigest() != digest || inputs.GetReleaseDigest() != digest ||
		manifest.GetBundleSha256() != bundle.GetSha256() || manifest.GetClosureDigest() != inputs.GetDependencies().GetClosureDigest() {
		return ReleaseMetadata{}, fmt.Errorf("S2C manifest and inputs disagree about the release, bundle or dependencies")
	}
	return ReleaseMetadata{
		Scenario: inputs.GetScenarioId(), GOOS: manifest.GetNativeCli().GetGoos(), GOARCH: manifest.GetNativeCli().GetGoarch(),
		ClosureDigest: manifest.GetClosureDigest(),
		ReleaseDigest: release.GetReleaseDigest(), Complete: release.GetComplete(), SourceCommit: source.GetCommit(),
		SourceSnapshot: source.GetSnapshot(), SourceDirty: source.GetDirty(), SourceContentManifestSHA: source.GetContentManifestSha256(),
		BundleSHA256: bundle.GetSha256(), BundleSize: bundle.GetSizeBytes(),
	}, nil
}

func (c *S2CClient) DownloadBundle(ctx context.Context, digest string, expected ReleaseMetadata, path string) error {
	if digest != expected.ReleaseDigest || !validReleaseDigest(digest) {
		return fmt.Errorf("S2C download digest does not match verified metadata")
	}
	base, err := c.baseURL(ctx)
	if err != nil {
		return err
	}
	authorization, err := c.authorization(ctx)
	if err != nil {
		return fmt.Errorf("S2C read service identity: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/api/v1/releases/"+digest+"/bundle", nil)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", authorization)
	client := c.httpClient
	if client == nil {
		client = http.DefaultClient
	}
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("request verified S2C bundle stream: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("S2C bundle stream returned HTTP %d", response.StatusCode)
	}
	if response.Header.Get("X-Release-Digest") != expected.ReleaseDigest || response.Header.Get("X-Source-Commit") != expected.SourceCommit || response.Header.Get("X-Source-Snapshot") != expected.SourceSnapshot || response.Header.Get("X-Source-Dirty") != "false" || response.Header.Get("X-Source-Content-Manifest-SHA256") != expected.SourceContentManifestSHA {
		return fmt.Errorf("S2C bundle stream headers differ from release metadata")
	}
	if response.ContentLength >= 0 && response.ContentLength != expected.BundleSize {
		return fmt.Errorf("S2C bundle stream length differs from metadata")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(file, h), io.LimitReader(response.Body, maxBundleBytes+1))
	closeErr := file.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if n > maxBundleBytes || n != expected.BundleSize {
		return fmt.Errorf("S2C bundle stream byte count %d differs from expected %d", n, expected.BundleSize)
	}
	observed := "sha256:" + hex.EncodeToString(h.Sum(nil))
	if strings.TrimPrefix(observed, "sha256:") != expected.BundleSHA256 || response.Trailer.Get("X-Artifact-SHA256") != expected.BundleSHA256 || response.Trailer.Get("X-Artifact-Size-Bytes") != fmt.Sprint(n) || response.Trailer.Get("X-Artifact-Verified") != "true" {
		return fmt.Errorf("S2C bundle stream failed final digest/size verification")
	}
	return nil
}

var _ SourceProvider = (*S2CClient)(nil)
