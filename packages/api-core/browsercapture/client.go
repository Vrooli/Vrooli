// Package browsercapture is the owner client for Device Control's bounded
// capture protocol. The socket target follows the selected scenario variant.
// Agent services have separate, scoped protocols for authenticated sessions.
package browsercapture

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/localhttp"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/uxcapture"
	"google.golang.org/protobuf/encoding/protojson"
)

const Path = "/api/v1/browser/ux-capture/"
const maxManifest = 8 << 20

type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// Owner never follows redirects or resolves the private authority using DNS.
func Owner(timeout time.Duration) Client {
	return Client{BaseURL: localhttp.BaseURL, HTTP: &http.Client{
		Transport:     localhttp.NewScenarioTransport("device-control", false),
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

type ScenarioRequest struct {
	Scenario           string   `json:"scenario"`
	ScenarioVariant    string   `json:"scenario_variant,omitempty"`
	Route              string   `json:"route,omitempty"`
	Steps              []string `json:"steps,omitempty"`
	WaitSelector       string   `json:"wait_selector,omitempty"`
	WaitHiddenSelector string   `json:"wait_hidden_selector,omitempty"`
	Theme              string   `json:"theme,omitempty"`
	StrictTokens       bool     `json:"strict_tokens,omitempty"`
	Width              int      `json:"width,omitempty"`
	Height             int      `json:"height,omitempty"`
	EvidenceProfile    string   `json:"evidence_profile,omitempty"`
	RegionSelector     string   `json:"region_selector,omitempty"`
	FullPagePixels     bool     `json:"full_page_pixels,omitempty"`
}

// RedactedRoute preserves the route identity without query values.
func RedactedRoute(route string) string {
	u, err := url.ParseRequestURI(route)
	if err != nil || u.RawQuery == "" {
		return route
	}
	query := u.Query()
	for key := range query {
		query.Set(key, "[REDACTED]")
	}
	return u.Path + "?" + query.Encode()
}

func (c Client) Capture(ctx context.Context, kind string, input any) ([]byte, error) {
	switch kind {
	case "scenario", "public", "file":
	default:
		return nil, errors.New("unknown capture kind")
	}
	body, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.BaseURL, "/")+Path+kind, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request Device Control capture: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		return nil, fmt.Errorf("capture returned HTTP %d", res.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxManifest+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxManifest {
		return nil, errors.New("capture response exceeds size limit")
	}
	return raw, nil
}

// Decode uses the generated contract. The envelope may include independently
// versioned diagnostics such as the full-page capture outcome.
func Decode(raw []byte) (*pb.Bundle, error) {
	var result struct {
		Manifest json.RawMessage `json:"manifest"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	m := new(pb.Bundle)
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(result.Manifest, m); err != nil {
		return nil, fmt.Errorf("decode capture manifest: %w", err)
	}
	if !verifiedManifest(m) {
		return nil, errors.New("invalid or unredacted capture manifest")
	}
	return m, nil
}

func verifiedManifest(m *pb.Bundle) bool {
	id, err := uuid.Parse(m.GetId())
	return err == nil && id.String() == m.GetId() && m.GetSchemaVersion() == "ux-capture.v1" && m.GetPrivacy().GetRedactionStatus() == "complete"
}

// ArtifactPath returns a path relative to the capture archive for one
// unambiguous, bounded and redacted manifest entry.
func ArtifactPath(m *pb.Bundle, kind string, limit int64) (string, *pb.Artifact, error) {
	if !verifiedManifest(m) {
		return "", nil, errors.New("invalid or unredacted capture manifest")
	}
	var selected *pb.Artifact
	for _, artifact := range m.Artifacts {
		if artifact.GetKind() != kind {
			continue
		}
		if selected != nil {
			return "", nil, fmt.Errorf("bundle contains multiple %s artifacts", kind)
		}
		selected = artifact
	}
	if selected == nil || selected.SizeBytes <= 0 || selected.SizeBytes > limit || limit > 32<<20 || len(selected.Sha256) != 64 {
		return "", nil, fmt.Errorf("bundle has no bounded declared %s artifact", kind)
	}
	if _, err := hex.DecodeString(selected.Sha256); err != nil {
		return "", nil, errors.New("invalid capture digest")
	}
	if !fs.ValidPath(selected.Path) || selected.Path == "." || strings.ContainsAny(selected.Path, "\\\x00\r\n") {
		return "", nil, errors.New("unsafe capture artifact path")
	}
	parts := strings.Split(selected.Path, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return m.Id + "/artifacts/" + strings.Join(parts, "/"), selected, nil
}

// Artifact verifies the exact size and digest before releasing any bytes.
func (c Client) Artifact(ctx context.Context, m *pb.Bundle, kind string, limit int64) ([]byte, error) {
	rel, selected, err := ArtifactPath(m, kind, limit)
	if err != nil {
		return nil, err
	}
	target := strings.TrimRight(c.BaseURL, "/") + Path + "bundles/" + rel
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch %s artifact: %w", kind, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("capture artifact returned HTTP %d", res.StatusCode)
	}
	content, err := io.ReadAll(io.LimitReader(res.Body, selected.SizeBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(content)) != selected.SizeBytes {
		return nil, errors.New("artifact size does not match manifest")
	}
	digest := sha256.Sum256(content)
	if hex.EncodeToString(digest[:]) != strings.ToLower(selected.Sha256) {
		return nil, errors.New("artifact digest mismatch")
	}
	if kind == "pixels" || kind == "full-page-pixels" || kind == "region-pixels" {
		if res.Header.Get("Content-Type") != "image/png" || http.DetectContentType(content) != "image/png" || !strings.HasPrefix(selected.Path, "pixels/") || !strings.HasSuffix(selected.Path, ".png") {
			return nil, errors.New("unexpected pixel artifact format")
		}
	}
	return content, nil
}

// ScenarioBundle binds a verified manifest to the requested scenario, route,
// viewport and theme before any consumer reads the declared artifacts.
func (c Client) ScenarioBundle(ctx context.Context, request ScenarioRequest) (*pb.Bundle, error) {
	raw, err := c.Capture(ctx, "scenario", request)
	if err != nil {
		return nil, err
	}
	m, err := Decode(raw)
	if err != nil {
		return nil, err
	}
	if m.GetSource().GetKind() != "scenario" || m.Source.Scenario != request.Scenario || m.Source.Route != RedactedRoute(request.Route) {
		return nil, errors.New("capture source does not match request")
	}
	if v := m.GetViewport(); v != nil && (int(v.Width) != request.Width || int(v.Height) != request.Height) {
		return nil, errors.New("capture viewport mismatch")
	}
	if request.Theme != "" && m.Theme != "" && m.Theme != request.Theme {
		return nil, errors.New("capture theme mismatch")
	}
	return m, nil
}

func (c Client) ScenarioPixels(ctx context.Context, request ScenarioRequest) ([]byte, error) {
	m, err := c.ScenarioBundle(ctx, request)
	if err != nil {
		return nil, err
	}
	if lens := m.Lenses["L0"]; lens.GetStatus() != "present" {
		return nil, fmt.Errorf("pixel lens unavailable: %s", lens.GetReason())
	}
	kind := "pixels"
	if request.FullPagePixels {
		kind = "full-page-pixels"
	}
	return c.Artifact(ctx, m, kind, 20<<20)
}
