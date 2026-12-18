// Package sourcebundle reads an immutable S2C source release by digest and
// materializes only its owner-verified bundle into a private qualification tree.
package sourcebundle

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/servicetoken"
	"github.com/vrooli/binaryfetch"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

const (
	maxBundleBytes  = int64(8 << 30)
	readerPrincipal = "test-genie-s2c-source-reader"
)

type SourceIdentity struct {
	ReleaseDigest         string
	Commit                string
	Snapshot              string
	ContentManifestSHA256 string
	Dirty                 bool
}

type Client struct {
	BaseURL        string
	ResolveBaseURL func(context.Context) (string, error)
	HTTPClient     *http.Client
	Authorization  func(context.Context) (string, error)
}

func NewDefaultClient() *Client {
	return &Client{
		HTTPClient: http.DefaultClient,
		ResolveBaseURL: func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "scenario-to-cloud")
		},
		Authorization: func(ctx context.Context) (string, error) {
			authority, err := credentialauthority.Default()
			if err != nil {
				return "", err
			}
			identity, err := credentialauthority.ParseIdentity("scenario-authenticator/service-principal/" + readerPrincipal + "/scenario-to-cloud")
			if err != nil {
				return "", err
			}
			tokens := servicetoken.New(servicetoken.Config{
				Name:       "test-genie S2C source bundle reader",
				Expect:     servicetoken.ExpectIdentity(readerPrincipal, "scenario-to-cloud", "scenario-to-cloud:read"),
				Credential: func(context.Context) (string, error) { return authority.Require(identity, "credential") },
			}, servicetoken.WithExchanger(servicetoken.AuthenticatorExchanger(http.DefaultClient, func(ctx context.Context) (string, error) {
				return discovery.ResolveScenarioURLDefault(ctx, "scenario-authenticator")
			})))
			return tokens.Authorization(ctx)
		},
	}
}

// Materialize retrieves only the S2C release named by digest. S2C verifies the
// release before streaming; this client independently checks its exact digest,
// source commit and complete-body verification trailers before extraction.
func (c *Client) Materialize(ctx context.Context, digest, expectedCommit, destination string) (identity SourceIdentity, runErr error) {
	if c == nil || c.Authorization == nil || destination == "" || !validHexDigest(digest) || strings.TrimSpace(expectedCommit) == "" {
		return identity, errors.New("S2C source release digest, expected commit, destination, and authorization are required")
	}
	base := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	var err error
	if base == "" && c.ResolveBaseURL != nil {
		base, err = c.ResolveBaseURL(ctx)
		if err != nil {
			return identity, fmt.Errorf("resolve Scenario-to-Cloud URL: %w", err)
		}
	}
	if base == "" {
		return identity, errors.New("Scenario-to-Cloud URL is unavailable")
	}
	auth, err := c.Authorization(ctx)
	if err != nil {
		return identity, fmt.Errorf("resolve S2C source bundle authorization: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/api/v1/releases/"+url.PathEscape(digest)+"/bundle", nil)
	if err != nil {
		return identity, err
	}
	request.Header.Set("Authorization", auth)
	httpClient := c.HTTPClient
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	response, err := httpClient.Do(request)
	if err != nil {
		return identity, fmt.Errorf("request S2C source bundle: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return identity, fmt.Errorf("S2C source bundle returned HTTP %d", response.StatusCode)
	}
	identity = SourceIdentity{ReleaseDigest: response.Header.Get("X-Release-Digest"), Commit: response.Header.Get("X-Source-Commit"), Snapshot: response.Header.Get("X-Source-Snapshot"), ContentManifestSHA256: response.Header.Get("X-Source-Content-Manifest-SHA256"), Dirty: response.Header.Get("X-Source-Dirty") == "true"}
	if identity.ReleaseDigest != digest || identity.Commit != expectedCommit || identity.Snapshot == "" || !validHexDigest(identity.ContentManifestSHA256) || response.Header.Get("X-Source-Dirty") != "false" {
		return SourceIdentity{}, errors.New("S2C source identity does not match the admitted release and candidate commit")
	}
	expectedSize, err := strconv.ParseInt(response.Header.Get("X-Artifact-Expected-Size-Bytes"), 10, 64)
	if err != nil || expectedSize <= 0 || expectedSize > maxBundleBytes {
		return SourceIdentity{}, errors.New("S2C source bundle size is missing or outside the 8 GiB bound")
	}
	archive, err := os.CreateTemp("", "test-genie-source-bundle-*.tar.gz")
	if err != nil {
		return SourceIdentity{}, fmt.Errorf("create private S2C bundle staging file: %w", err)
	}
	archivePath := archive.Name()
	defer func() {
		if err := os.Remove(archivePath); err != nil && !errors.Is(err, os.ErrNotExist) {
			runErr = errors.Join(runErr, fmt.Errorf("remove staged S2C source archive: %w", err))
		}
	}()
	hasher := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(archive, hasher), io.LimitReader(response.Body, maxBundleBytes+1))
	closeErr := archive.Close()
	if copyErr != nil || closeErr != nil {
		var stageErr error
		if copyErr != nil {
			stageErr = fmt.Errorf("stage S2C bundle: %w", copyErr)
		}
		return SourceIdentity{}, errors.Join(stageErr, closeErr)
	}
	if n != expectedSize || n > maxBundleBytes || response.Trailer.Get("X-Artifact-Verified") != "true" || response.Trailer.Get("X-Artifact-Size-Bytes") != strconv.FormatInt(n, 10) || !strings.EqualFold(response.Trailer.Get("X-Artifact-SHA256"), hex.EncodeToString(hasher.Sum(nil))) {
		return SourceIdentity{}, errors.New("S2C source bundle body or owner verification trailer is invalid")
	}
	if err := os.MkdirAll(destination, 0o700); err != nil {
		return SourceIdentity{}, fmt.Errorf("create private source tree: %w", err)
	}
	_, err = binaryfetch.ExtractSourceSnapshotBounded(archivePath, "tar.gz", destination, binaryfetch.ExtractOptions{Context: ctx})
	if err != nil {
		return SourceIdentity{}, fmt.Errorf("safely extract S2C source bundle: %w", err)
	}
	lpbsRoot := filepath.Join(destination, "scenarios", "landing-page-business-suite")
	if info, statErr := os.Stat(filepath.Join(lpbsRoot, "scripts", "qualify-journeys.sh")); statErr != nil || !info.Mode().IsRegular() {
		return SourceIdentity{}, errors.New("verified S2C bundle does not contain the LPBS journey qualification source")
	}
	return identity, nil
}

func validHexDigest(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}
