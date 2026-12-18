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
	"strings"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/servicetoken"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

const (
	principal = "test-genie-s2d-artifact-reader"
	audience  = "scenario-to-desktop"
	scope     = "scenario-to-desktop:read"
	resource  = "scenario-to-desktop"
)

// QualificationIdentity mirrors the identity returned by S2D with JSON tags
// matching its wire contract.
type QualificationIdentity struct {
	Scenario               string `json:"scenario"`
	ProfileID              string `json:"profile_id"`
	CandidateCommit        string `json:"candidate_commit"`
	ArtifactManifestDigest string `json:"artifact_manifest_digest"`
	Target                 string `json:"target"`
	Channel                string `json:"channel"`
	PolicyVersion          int32  `json:"policy_version"`
	CandidateID            string `json:"candidate_id"`
	DestinationRevisionID  string `json:"destination_revision_id"`
	AuthorizationEpoch     uint64 `json:"authorization_epoch"`
}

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
		Authorization: func(ctx context.Context) (string, error) {
			authority, err := credentialauthority.Default()
			if err != nil {
				return "", err
			}
			identity, err := credentialauthority.ParseIdentity("scenario-authenticator/service-principal/" + principal + "/" + resource)
			if err != nil {
				return "", err
			}
			tokens := servicetoken.New(servicetoken.Config{
				Name:       "test-genie S2D candidate artifact reader",
				Expect:     servicetoken.ExpectIdentity(principal, audience, scope),
				Credential: func(context.Context) (string, error) { return authority.Require(identity, "credential") },
			}, servicetoken.WithExchanger(servicetoken.AuthenticatorExchanger(http.DefaultClient, func(ctx context.Context) (string, error) {
				return discovery.ResolveScenarioURLDefault(ctx, "scenario-authenticator")
			})))
			return tokens.Authorization(ctx)
		},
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
	resp, err := client.Do(req)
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
	if gotQualification != expectedQualification {
		return errors.New("candidate artifact qualification identity does not match expected identity")
	}
	h := sha256.New()
	if _, err = io.Copy(io.MultiWriter(dst, h), resp.Body); err != nil {
		return fmt.Errorf("stream candidate artifact: %w", err)
	}
	actual := "sha256:" + hex.EncodeToString(h.Sum(nil))
	if actual != gotDigest {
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
