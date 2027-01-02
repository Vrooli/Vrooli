package pipeline

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"
)

type ociRegistry struct {
	base       string
	repository string
	client     *http.Client
	username   string
	token      string
}

func newOCIRegistry(raw string) (*ociRegistry, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("PLUGIN_REGISTRY is empty")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") == "" || path.Clean(u.Path) != strings.TrimRight(u.Path, "/") {
		return nil, errors.New("PLUGIN_REGISTRY must be a registry host and repository")
	}
	return &ociRegistry{
		base:       u.Scheme + "://" + u.Host,
		repository: strings.Trim(u.Path, "/"),
		client:     &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		username:   strings.TrimSpace(getenv("PLUGIN_REGISTRY_USERNAME")),
		token:      strings.TrimSpace(getenv("PLUGIN_REGISTRY_TOKEN")),
	}, nil
}

func getenv(name string) string {
	// Kept behind a tiny seam so registry tests can provide credentials without
	// changing process-global state.
	return lookupEnv(name)
}

var lookupEnv = func(name string) string {
	return strings.TrimSpace(envValue(name))
}

// envValue is declared in module.go's process package seam through the normal
// environment lookup. Keeping the lookup in one function makes this file easy
// to exercise with an httptest registry.
func envValue(name string) string {
	return os.Getenv(name)
}

func (r *ociRegistry) request(ctx context.Context, method, endpoint string, body []byte, contentType string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	if contentType != "" {
		if method == http.MethodGet {
			req.Header.Set("Accept", contentType)
			req.Header.Set("Cache-Control", "no-cache")
		} else {
			req.Header.Set("Content-Type", contentType)
		}
	}
	if r.username != "" || r.token != "" {
		req.SetBasicAuth(r.username, r.token)
	}
	return r.client.Do(req)
}

func digestBytes(value []byte) string {
	sum := sha256.Sum256(value)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func (r *ociRegistry) pushBlob(ctx context.Context, blob []byte) (string, error) {
	digest := digestBytes(blob)
	endpoint := r.base + path.Join("/v2", r.repository, "blobs/uploads/")
	resp, err := r.request(ctx, http.MethodPost, endpoint, nil, "")
	if err != nil {
		return "", err
	}
	location := resp.Header.Get("Location")
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted || location == "" {
		return "", fmt.Errorf("blob upload start returned %s", resp.Status)
	}
	if strings.HasPrefix(location, "/") {
		location = r.base + location
	}
	upload, err := url.Parse(location)
	if err != nil || upload.User != nil || upload.Scheme+"://"+upload.Host != r.base {
		return "", errors.New("registry returned an upload location outside the configured origin")
	}
	separator := "?"
	if strings.Contains(location, "?") {
		separator = "&"
	}
	resp, err = r.request(ctx, http.MethodPut, location+separator+"digest="+url.QueryEscape(digest), blob, "application/octet-stream")
	if err != nil {
		return "", err
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("blob upload returned %s", resp.Status)
	}
	return digest, nil
}

func (r *ociRegistry) putManifest(ctx context.Context, reference string, manifest []byte) error {
	endpoint := r.base + path.Join("/v2", r.repository, "manifests", reference)
	resp, err := r.request(ctx, http.MethodPut, endpoint, manifest, "application/vnd.oci.image.manifest.v1+json")
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("manifest upload returned %s", resp.Status)
	}
	return nil
}

var errManifestMissing = errors.New("registry manifest missing")

func (r *ociRegistry) coordinate(tag string) string {
	return r.base + "/v2/" + r.repository + "/manifests/" + tag
}

func (r *ociRegistry) getManifest(ctx context.Context, reference string) ([]byte, error) {
	endpoint := r.base + path.Join("/v2", r.repository, "manifests", reference)
	resp, err := r.request(ctx, http.MethodGet, endpoint, nil, "application/vnd.oci.image.manifest.v1+json")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 {
		return nil, errManifestMissing
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("manifest retrieval returned %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if len(body) > 1<<20 {
		return nil, errors.New("oversized manifest")
	}
	return body, err
}

func descriptor(mediaType, digest string, size int64) map[string]any {
	return map[string]any{"mediaType": mediaType, "digest": digest, "size": size}
}

func (r *ociRegistry) pushPackage(ctx context.Context, p publication, artifact, signature, provenance, sbom []byte) (string, error) {
	tag := p.Channel
	artifactDigest, err := r.pushBlob(ctx, artifact)
	if err != nil {
		return "", err
	}
	empty := []byte("{}")
	emptyDigest, err := r.pushBlob(ctx, empty)
	if err != nil {
		return "", err
	}
	manifest := map[string]any{
		"annotations":   p.annotations(),
		"schemaVersion": 2,
		"mediaType":     "application/vnd.oci.image.manifest.v1+json",
		"artifactType":  "application/vnd.agent-plugin+tar",
		"config":        descriptor("application/vnd.oci.empty.v1+json", emptyDigest, int64(len(empty))),
		"layers":        []any{descriptor("application/vnd.agent-plugin.layer.v1+tar+gzip", artifactDigest, int64(len(artifact)))},
	}
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		return "", err
	}
	if err := r.putManifest(ctx, tag, manifestBytes); err != nil {
		return "", err
	}
	confirmed, err := r.getManifest(ctx, tag)
	if err != nil {
		return "", fmt.Errorf("PLG-DIST-CONFIRM: %w", err)
	}
	if ok, err := p.matches(confirmed); err != nil || !ok {
		return "", fmt.Errorf("PLG-DIST-CONFIRM: retrieved manifest does not match publication")
	}
	for _, evidence := range []struct {
		kind string
		body []byte
	}{{"application/vnd.dev.cosign.signature", signature}, {"application/vnd.in-toto+json", provenance}, {"application/vnd.cyclonedx+json", sbom}} {
		evidenceDigest, pushErr := r.pushBlob(ctx, evidence.body)
		if pushErr != nil {
			return "", pushErr
		}
		referrer := map[string]any{
			"schemaVersion": 2,
			"mediaType":     "application/vnd.oci.image.manifest.v1+json",
			"artifactType":  evidence.kind,
			"subject":       descriptor("application/vnd.agent-plugin+tar", artifactDigest, int64(len(artifact))),
			"config":        descriptor("application/vnd.oci.empty.v1+json", emptyDigest, int64(len(empty))),
			"layers":        []any{descriptor(evidence.kind, evidenceDigest, int64(len(evidence.body)))},
		}
		refBytes, marshalErr := json.Marshal(referrer)
		if marshalErr != nil {
			return "", marshalErr
		}
		if err := r.putManifest(ctx, digestBytes(refBytes), refBytes); err != nil {
			return "", err
		}
	}
	referrers, err := r.getReferrers(ctx, artifactDigest)
	if err != nil {
		return "", fmt.Errorf("PLG-DIST-CONFIRM: referrer index retrieval failed: %w", err)
	}
	if err := r.confirmReferrers(ctx, artifactDigest, referrers); err != nil {
		return "", fmt.Errorf("PLG-DIST-CONFIRM: %w", err)
	}
	return r.coordinate(tag), nil
}

type ociReferrerDescriptor struct {
	Digest       string `json:"digest"`
	ArtifactType string `json:"artifactType"`
}

func (r *ociRegistry) confirmReferrers(ctx context.Context, subject string, referrers []ociReferrerDescriptor) error {
	want := map[string]bool{
		"application/vnd.dev.cosign.signature": false,
		"application/vnd.in-toto+json":         false,
		"application/vnd.cyclonedx+json":       false,
	}
	for _, descriptor := range referrers {
		if _, required := want[descriptor.ArtifactType]; !required || want[descriptor.ArtifactType] {
			continue
		}
		if !strings.HasPrefix(descriptor.Digest, "sha256:") {
			continue
		}
		manifestBytes, err := r.getManifest(ctx, descriptor.Digest)
		if err != nil {
			continue
		}
		if digestBytes(manifestBytes) != descriptor.Digest {
			continue
		}
		var manifest struct {
			ArtifactType string         `json:"artifactType"`
			Subject      map[string]any `json:"subject"`
		}
		if err := json.Unmarshal(manifestBytes, &manifest); err != nil || manifest.ArtifactType != descriptor.ArtifactType || manifest.Subject["digest"] != subject {
			continue
		}
		want[descriptor.ArtifactType] = true
	}
	for kind, confirmed := range want {
		if !confirmed {
			return fmt.Errorf("retrieved referrer index is missing a verified %s manifest bound to %s", kind, subject)
		}
	}
	return nil
}

func (r *ociRegistry) getReferrers(ctx context.Context, subject string) ([]ociReferrerDescriptor, error) {
	endpoint := r.base + path.Join("/v2", r.repository, "referrers", subject)
	resp, err := r.request(ctx, http.MethodGet, endpoint, nil, "application/vnd.oci.image.index.v1+json")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("referrer index returned %s", resp.Status)
	}
	var index struct {
		Manifests []ociReferrerDescriptor `json:"manifests"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&index); err != nil {
		return nil, err
	}
	return index.Manifests, nil
}
