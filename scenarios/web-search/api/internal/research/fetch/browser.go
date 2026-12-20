package fetch

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/vrooli/api-core/localhttp"

	"web-search/internal/evidence"
	internalresearch "web-search/internal/research"
)

// DefaultBrowserTimeout bounds one browser-leg fetch. Public capture includes
// navigation, artifact export, and one bounded local artifact read.
const DefaultBrowserTimeout = 60 * time.Second

// Only the co-installed owner can receive a capture, read, or deletion.
const captureOrigin = localhttp.BaseURL + "/api/v1/browser/ux-capture"

type bundleArtifact struct {
	Kind   string `json:"kind"`
	Path   string `json:"path"`
	Size   int64  `json:"size_bytes"`
	SHA256 string `json:"sha256"`
}

type captureBundle struct {
	SchemaVersion string `json:"schema_version"`
	ID            string `json:"id"`
	Source        struct {
		Kind string `json:"kind"`
		URL  string `json:"url"`
	} `json:"source"`
	Session struct {
		ID string `json:"id"`
	} `json:"session"`
	Lenses map[string]struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	} `json:"lenses"`
	Privacy struct {
		RedactionStatus string `json:"redaction_status"`
		External        bool   `json:"external"`
		Ephemeral       bool   `json:"ephemeral"`
	} `json:"privacy"`
	Artifacts []bundleArtifact `json:"artifacts"`
}

type captureResponse struct {
	Manifest captureBundle `json:"manifest"`
}

// BrowserFetcher is the browser escalation leg. It asks Device Control for its canonical,
// redaction-first ux-capture.v1 public-page bundle and extracts readable text
// from the frozen-page artifact, preserving the HTTP leg's text contract.
type BrowserFetcher struct {
	Timeout   time.Duration
	Transport http.RoundTripper
}

func NewBrowserFetcher() *BrowserFetcher {
	return &BrowserFetcher{
		Timeout:   DefaultBrowserTimeout,
		Transport: localhttp.NewScenarioTransport("device-control", false),
	}
}

func (f *BrowserFetcher) Fetch(ctx context.Context, url string) (string, error) {
	text, _, err := f.fetchBundle(ctx, url)
	return text, err
}

func (f *BrowserFetcher) fetchBundle(ctx context.Context, pageURL string) (text, executionID string, retErr error) {
	pageURL = strings.TrimSpace(pageURL)
	page, err := url.Parse(pageURL)
	if err != nil || page.Hostname() == "" || page.User != nil || (page.Scheme != "http" && page.Scheme != "https") {
		return "", "", fmt.Errorf("research: expected a public HTTP(S) page URL without embedded credentials")
	}
	timeout := f.Timeout
	if timeout <= 0 {
		timeout = DefaultBrowserTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if f.Transport == nil {
		return "", "", fmt.Errorf("research: missing private Device Control transport")
	}
	client := &http.Client{
		Transport: f.Transport, Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	body, _ := json.Marshal(map[string]any{"url": pageURL, "width": 1280, "height": 720, "theme": "light"})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, captureOrigin+"/public", bytes.NewReader(body))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("research: browser capture: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("research: browser capture returned HTTP %d", resp.StatusCode)
	}
	const maxManifestBytes = 64 << 10
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxManifestBytes+1))
	if err != nil || len(payload) > maxManifestBytes {
		return "", "", fmt.Errorf("research: missing or oversized UX capture bundle")
	}
	var result captureResponse
	if err := json.Unmarshal(payload, &result); err != nil {
		return "", "", fmt.Errorf("research: decode UX capture bundle: %w", err)
	}
	m := result.Manifest
	if validCaptureBundleID(m.ID) && m.Privacy.Ephemeral && m.Privacy.External {
		// The Device Control owner alone removes an external ephemeral bundle. Detach cleanup
		// from caller cancellation so a canceled fetch does not leak its capture.
		defer func() {
			cleanupCtx, cleanupCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cleanupCancel()
			if err := f.deleteEphemeralBundle(cleanupCtx, client, captureOrigin, m.ID); err != nil && retErr == nil {
				retErr = fmt.Errorf("research: Device Control ephemeral bundle cleanup: %w", err)
			}
		}()
	}
	if m.SchemaVersion != "ux-capture.v1" || m.Source.Kind != "url" || m.Session.ID == "" || !validCaptureBundleID(m.ID) {
		return "", "", fmt.Errorf("research: Device Control returned an incompatible public-page bundle")
	}
	if m.Privacy.RedactionStatus != "complete" || !m.Privacy.External || !m.Privacy.Ephemeral {
		return "", "", fmt.Errorf("research: refusing UX bundle without complete redaction and external ephemeral status")
	}
	if l := m.Lenses["L1"]; l.Status != "present" {
		return "", "", fmt.Errorf("research: UX bundle has no frozen page (L1 %s: %s)", l.Status, l.Reason)
	}
	var artifact *bundleArtifact
	for i := range m.Artifacts {
		if m.Artifacts[i].Kind == "frozen-page" {
			if artifact != nil {
				return "", "", fmt.Errorf("research: ambiguous frozen-page artifact")
			}
			artifact = &m.Artifacts[i]
		}
	}
	if artifact == nil {
		return "", "", fmt.Errorf("research: UX bundle has no frozen-page artifact")
	}
	artifactURL, err := captureArtifactURL(captureOrigin, m.ID, artifact.Path)
	if err != nil {
		return "", "", err
	}
	data, contentType, err := f.fetchArtifact(ctx, client, artifactURL, artifact.Size)
	if err != nil {
		return "", "", fmt.Errorf("research: read Device Control-owned frozen-page artifact: %w", err)
	}
	mediaType, _, _ := mime.ParseMediaType(contentType)
	if mediaType != "text/html" {
		return "", "", fmt.Errorf("research: frozen-page artifact has unexpected content type %q", contentType)
	}
	sum := sha256.Sum256(data)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), artifact.SHA256) {
		return "", "", fmt.Errorf("research: frozen-page artifact failed integrity check")
	}
	text = internalresearch.ExtractReadableText(string(data))
	if strings.TrimSpace(text) == "" {
		return "", "", fmt.Errorf("research: browser capture returned no readable page text")
	}
	return text, m.Session.ID, nil
}

func captureArtifactURL(baseURL, bundleID, artifactPath string) (string, error) {
	if !validCaptureBundleID(bundleID) || artifactPath == "" || strings.ContainsRune(artifactPath, '\\') || strings.HasPrefix(artifactPath, "/") {
		return "", fmt.Errorf("research: unsafe Device Control bundle artifact identity")
	}
	segments := strings.Split(artifactPath, "/")
	for _, segment := range segments {
		if segment == "" || segment == "." || segment == ".." {
			return "", fmt.Errorf("research: unsafe Device Control bundle artifact path")
		}
	}
	escaped := make([]string, len(segments))
	for i, segment := range segments {
		escaped[i] = url.PathEscape(segment)
	}
	return strings.TrimRight(baseURL, "/") + "/bundles/" + url.PathEscape(bundleID) + "/artifacts/" + strings.Join(escaped, "/"), nil
}

func validCaptureBundleID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for index, char := range value {
		if index == 8 || index == 13 || index == 18 || index == 23 {
			if char != '-' {
				return false
			}
			continue
		}
		if !(char >= '0' && char <= '9' || char >= 'a' && char <= 'f') {
			return false
		}
	}
	return true
}

func (f *BrowserFetcher) fetchArtifact(ctx context.Context, client *http.Client, artifactURL string, expectedSize int64) ([]byte, string, error) {
	if expectedSize < 0 || expectedSize > 5*1024*1024 {
		return nil, "", fmt.Errorf("frozen-page artifact size is outside the 5 MiB bound")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, artifactURL, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("Device Control artifact owner returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 5*1024*1024+1))
	if err != nil {
		return nil, "", err
	}
	if int64(len(data)) != expectedSize || len(data) > 5*1024*1024 {
		return nil, "", fmt.Errorf("frozen-page artifact size does not match manifest")
	}
	return data, resp.Header.Get("Content-Type"), nil
}

func (f *BrowserFetcher) deleteEphemeralBundle(ctx context.Context, client *http.Client, baseURL, bundleID string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, strings.TrimRight(baseURL, "/")+"/bundles/"+url.PathEscape(bundleID), nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusNotFound {
		return fmt.Errorf("Device Control artifact owner returned HTTP %d for ephemeral cleanup", resp.StatusCode)
	}
	return nil
}

func (f *BrowserFetcher) FetchObservation(ctx context.Context, url string) (evidence.NewObservation, error) {
	text, executionID, err := f.fetchBundle(ctx, url)
	if err != nil {
		return evidence.NewObservation{}, err
	}
	return evidence.NewObservation{URL: url, RetrievedAt: time.Now().UTC(), ProducerExecutionID: executionID, Content: []byte(text), ExtractionRevision: "browser-readable-text-v1", Retention: "metadata-and-extracted-content"}, nil
}

var (
	_ Fetcher                             = (*BrowserFetcher)(nil)
	_ internalresearch.ObservationFetcher = (*BrowserFetcher)(nil)
)
