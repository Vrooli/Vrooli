// Package artifactreader retrieves a retained Scenario-to-Desktop candidate
// artifact using Test Genie's operator-issued service principal.
package artifactreader

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"

	"github.com/vrooli/api-core/discovery"
	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"test-genie/internal/readerauth"
)

// QualificationIdentity mirrors the identity returned by S2D with JSON tags
// matching its wire contract.
type QualificationIdentity = deliveryramp.ArtifactQualification

// Client downloads one opaque object. HTTP and authorization are injectable so
// callers can isolate transport tests without minting or provisioning tokens.
type Client struct {
	BaseURL        string
	ResolveBaseURL func(context.Context) (string, error)
	HTTPClient     *http.Client
	Authorization  func(context.Context) (string, error)
}

// NewDefaultClient uses the credential authority and scenario-authenticator
// service-token exchange. The credential is read on each exchange and never
// stored by this client.
func NewDefaultClient() *Client {
	return &Client{
		HTTPClient: http.DefaultClient,
		ResolveBaseURL: func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "scenario-to-desktop")
		},
		Authorization: readerauth.Artifact.Authorization(),
	}
}

// Read streams the object to dst while hashing it. ExpectedDigest must be the
// stored sha256:<hex>; ExpectedQualification must match the response identity.
// On a body digest mismatch, bytes already written to dst cannot be retracted.
func (c *Client) Read(ctx context.Context, objectID, expectedDigest string, expectedQualification QualificationIdentity, dst io.Writer) error {
	if c == nil || dst == nil || strings.TrimSpace(objectID) == "" || c.Authorization == nil {
		return errors.New("artifact reader client, object ID, authorization, and destination are required")
	}
	if !validDigest(expectedDigest) {
		return errors.New("expected artifact digest must be sha256:<64 hex characters>")
	}
	auth, err := c.Authorization(ctx)
	if err != nil {
		return fmt.Errorf("resolve artifact reader authorization: %w", err)
	}
	base := strings.TrimSpace(c.BaseURL)
	if base == "" && c.ResolveBaseURL != nil {
		base, err = c.ResolveBaseURL(ctx)
		if err != nil {
			return fmt.Errorf("resolve Scenario-to-Desktop URL: %w", err)
		}
	}
	if strings.TrimSpace(base) == "" {
		return errors.New("Scenario-to-Desktop URL is unavailable")
	}
	base = strings.TrimRight(base, "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/v1/release-artifacts/"+url.PathEscape(objectID), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", auth)
	client := c.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	local := *client
	local.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := local.Do(req)
	if err != nil {
		return fmt.Errorf("request candidate artifact: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("candidate artifact endpoint returned HTTP %d", resp.StatusCode)
	}
	gotDigest := strings.ToLower(strings.TrimSpace(resp.Header.Get("X-Vrooli-Artifact-SHA256")))
	if !validDigest(gotDigest) || gotDigest != strings.ToLower(expectedDigest) {
		return errors.New("candidate artifact digest header does not match expected digest")
	}
	identityBytes, err := base64.RawURLEncoding.DecodeString(resp.Header.Get("X-Vrooli-Artifact-Qualification"))
	if err != nil {
		return errors.New("candidate artifact qualification header is invalid")
	}
	var gotQualification QualificationIdentity
	if err = json.Unmarshal(identityBytes, &gotQualification); err != nil {
		return errors.New("candidate artifact qualification header is invalid")
	}
	if !reflect.DeepEqual(gotQualification, expectedQualification) {
		return errors.New("candidate artifact qualification identity does not match expected identity")
	}
	pkg := expectedQualification.Package
	if pkg != nil && (pkg.Validate(expectedQualification.Target) != nil || pkg.ArtifactDigest != expectedDigest || pkg.ObjectID != objectID || resp.ContentLength != pkg.SizeBytes) {
		return errors.New("candidate artifact package or length differs from the retained identity")
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, h), resp.Body)
	if err != nil {
		return fmt.Errorf("stream candidate artifact: %w", err)
	}
	actual := "sha256:" + hex.EncodeToString(h.Sum(nil))
	if actual != gotDigest || (pkg != nil && n != pkg.SizeBytes) {
		return errors.New("candidate artifact body digest does not match its verified header")
	}
	return nil
}

func validDigest(v string) bool {
	if len(v) != len("sha256:")+64 || !strings.HasPrefix(strings.ToLower(v), "sha256:") {
		return false
	}
	_, err := hex.DecodeString(v[len("sha256:"):])
	return err == nil
}
