package deployments

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// CheckDeployReadiness calls POST /api/v1/deploy-readiness with service auth.
func (c *HTTPLPBSReleaseClient) CheckDeployReadiness(ctx context.Context, req *LPBSReadinessRequest) (*LPBSReadinessResult, error) {
	status, data, err := c.websiteRequest(ctx, http.MethodPost, "/api/v1/deploy-readiness", req, true)
	if err != nil {
		return nil, err
	}
	if status == http.StatusOK {
		return decodeReadiness(data)
	}
	var result LPBSReadinessResult
	if len(data) > 0 {
		if err := json.Unmarshal(data, &result); err != nil {
			result.Error = fmt.Sprintf("status %d: invalid response: %v", status, err)
		}
	}
	if result.Error == "" {
		result.Error = fmt.Sprintf("status %d: %s", status, string(data))
	}
	result.Ready = false
	return &result, nil
}

func decodeReadiness(respBody []byte) (*LPBSReadinessResult, error) {
	var wire struct {
		Ready *bool           `json:"ready"`
		Gates []ReadinessGate `json:"gates"`
		Error string          `json:"error,omitempty"`
	}
	if err := json.Unmarshal(respBody, &wire); err != nil {
		return nil, fmt.Errorf("decode readiness response: %w", err)
	}
	if wire.Ready == nil {
		return nil, fmt.Errorf("decode readiness response: missing ready field")
	}
	result := &LPBSReadinessResult{Ready: *wire.Ready, Gates: wire.Gates, Error: wire.Error}
	if result.Ready {
		if len(result.Gates) == 0 {
			return nil, fmt.Errorf("decode readiness response: ready response has no gates")
		}
		for _, gate := range result.Gates {
			if strings.TrimSpace(gate.Name) == "" {
				return nil, fmt.Errorf("decode readiness response: gate name is required")
			}
			if !gate.Ready {
				return nil, fmt.Errorf("decode readiness response: ready response contains failed gate %q", gate.Name)
			}
		}
	}
	return result, nil
}

func (req *LPBSVerifyRequest) verifyPath() string {
	q := url.Values{}
	if req.Channel != "" {
		q.Set("channel", req.Channel)
	}
	if req.Platform != "" {
		q.Set("platform", req.Platform)
	}
	if req.ExpectedVersion != "" {
		q.Set("expected_version", req.ExpectedVersion)
	}
	if req.ExpectedSHA512 != "" {
		q.Set("expected_sha512", req.ExpectedSHA512)
	}
	if req.ExpectedWindowsPackageDigest != "" {
		q.Set("expected_windows_package_digest", req.ExpectedWindowsPackageDigest)
	}
	if req.Deep {
		q.Set("deep", "true")
	}

	return fmt.Sprintf("/api/v1/updates/%s/verify?%s", url.PathEscape(req.AppKey), q.Encode())
}

// Verify calls GET /api/v1/updates/{app_key}/verify with query params.
func (c *HTTPLPBSReleaseClient) Verify(ctx context.Context, req *LPBSVerifyRequest) (*LPBSVerifyResult, error) {
	if req == nil || req.AppKey == "" {
		return nil, fmt.Errorf("app_key is required")
	}

	status, respBody, err := c.websiteRequest(ctx, http.MethodGet, req.verifyPath(), nil, false)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return &LPBSVerifyResult{
			AppKey:          req.AppKey,
			Channel:         req.Channel,
			Platform:        req.Platform,
			ExpectedVersion: req.ExpectedVersion,
			Match:           false,
			Error:           fmt.Sprintf("status %d: %s", status, string(respBody)),
		}, nil
	}
	return req.decodeVerification(respBody)
}
func (req *LPBSVerifyRequest) decodeVerification(respBody []byte) (*LPBSVerifyResult, error) {
	var result LPBSVerifyResult
	if err := json.Unmarshal(respBody, &result); err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}
	if result.AppKey != req.AppKey || result.Channel != req.Channel || result.Platform != req.Platform {
		return nil, fmt.Errorf("verify response identity does not match request")
	}
	if req.ExpectedWindowsPackageDigest != "" && req.ExpectedWindowsPackageDigest != result.WindowsPackageDigest {
		return nil, fmt.Errorf("verify response has different Windows package evidence")
	}
	if req.ExpectedVersion != "" && result.ExpectedVersion != req.ExpectedVersion {
		return nil, fmt.Errorf("verify response expected_version does not match request")
	}
	if req.ExpectedSHA512 != "" && result.ObservedSHA512 != req.ExpectedSHA512 {
		result.SHA512Match = digestEqual(result.ObservedSHA512, req.ExpectedSHA512)
		if !result.SHA512Match {
			result.Match = false
		}
	}
	return &result, nil
}

func (c *HTTPLPBSReleaseClient) HaltChannel(ctx context.Context, req *LPBSRecoveryRequest) (*LPBSRecoveryReceipt, error) {
	if err := req.validateChange("halt"); err != nil {
		return nil, err
	}
	return c.applyChange(ctx, req, "halt", map[string]interface{}{
		"app_key": req.AppKey, "variant_key": req.VariantKey, "expected_revision": req.ExpectedRevision,
		"halted": req.Halted, "reason": req.Reason, "dry_run": req.DryRun,
	})
}
func (c *HTTPLPBSReleaseClient) RecoverChannel(ctx context.Context, req *LPBSRecoveryRequest) (*LPBSRecoveryReceipt, error) {
	if err := req.validateChange("recover"); err != nil {
		return nil, err
	}
	return c.applyChange(ctx, req, "recover", map[string]interface{}{
		"app_key": req.AppKey, "variant_key": req.VariantKey, "expected_revision": req.ExpectedRevision,
		"expected_predecessor_revision": req.ExpectedPredecessor, "action": req.Action,
		"data_compatibility": req.DataCompatibility, "artifact_ids": req.ArtifactIDs,
		"candidate_id": req.CandidateID, "destination_revision_id": req.DestinationRevisionID,
		"reason": req.Reason, "dry_run": req.DryRun,
	})
}
func (req *LPBSRecoveryRequest) validateChange(operation string) error {
	if req == nil || strings.TrimSpace(req.AppKey) == "" || req.ExpectedRevision < 0 {
		return fmt.Errorf("app_key and non-negative expected revision are required")
	}
	if operation == "recover" && strings.TrimSpace(req.Action) == "" {
		return fmt.Errorf("channel recovery action is required")
	}
	if !req.DryRun && strings.TrimSpace(req.Confirmation) == "" {
		return fmt.Errorf("confirmation is required for channel %s", operation)
	}
	return nil
}

func (c *HTTPLPBSReleaseClient) applyChange(ctx context.Context, req *LPBSRecoveryRequest, operation string, fields map[string]any) (*LPBSRecoveryReceipt, error) {
	body, err := json.Marshal(fields)
	if err != nil {
		return nil, fmt.Errorf("marshal channel %s: %w", operation, err)
	}
	data, err := c.changeChannel(ctx, req.RemoteProfile, operation, body)
	if err != nil {
		return nil, err
	}
	var receipt LPBSRecoveryReceipt
	if err = json.Unmarshal(data, &receipt); err != nil {
		return nil, fmt.Errorf("decode channel %s receipt: %w", operation, err)
	}
	if !receipt.provesChange(req, operation) {
		return nil, fmt.Errorf("channel %s receipt does not match request", operation)
	}
	return &receipt, nil
}

func (r LPBSRecoveryReceipt) provesChange(req *LPBSRecoveryRequest, operation string) bool {
	if r.AppKey != req.AppKey || r.VariantKey != req.VariantKey || r.DryRun != req.DryRun {
		return false
	}
	if r.ObservedAt.IsZero() {
		return false
	}
	if req.DryRun {
		if r.Revision != req.ExpectedRevision || r.Outcome != "preview" || r.Health != "unknown" || r.ExternalReceipt != "" {
			return false
		}
		if operation == "recover" && r.PredecessorRevision != req.ExpectedPredecessor {
			return false
		}
	} else if strings.TrimSpace(r.ExternalReceipt) == "" {
		return false
	}
	if operation == "halt" {
		return r.provesHalt(req)
	}
	return r.Action == req.Action && r.Revision >= req.ExpectedRevision && r.matchesRecoveryTarget(req)
}

func (r LPBSRecoveryReceipt) matchesRecoveryTarget(req *LPBSRecoveryRequest) bool {
	return (req.CandidateID == "" || req.CandidateID == r.CandidateID) && (req.DestinationRevisionID == "" || req.DestinationRevisionID == r.DestinationRevisionID)
}

func (r LPBSRecoveryReceipt) provesHalt(req *LPBSRecoveryRequest) bool {
	if r.Revision != req.ExpectedRevision || r.Halted != req.Halted {
		return false
	}
	if req.DryRun {
		return true
	}
	if req.Halted {
		return r.Outcome == "halted" && r.Health == "stopped"
	}
	return r.Outcome == "resumed"
}

func lpbsVariantKey(channel string) string {
	if strings.TrimSpace(channel) == "" || strings.EqualFold(strings.TrimSpace(channel), "stable") {
		return "default"
	}
	return strings.TrimSpace(channel)
}

func parseChannelRevision(value string) (int64, error) {
	return strconv.ParseInt(strings.TrimSpace(value), 10, 64)
}

// digestEqual accepts the hex form used by the desktop uploader and the
// base64 form emitted by the hosted deep verifier. Digest encoding is a wire
// representation detail; publication identity is the decoded SHA-512 value.
func digestEqual(left, right string) bool {
	left = strings.TrimSpace(left)
	right = strings.TrimSpace(right)
	if left == "" || right == "" {
		return false
	}
	if subtle.ConstantTimeCompare([]byte(left), []byte(right)) == 1 {
		return true
	}
	leftBytes, leftErr := decodeDigest(left)
	rightBytes, rightErr := decodeDigest(right)
	return leftErr == nil && rightErr == nil && subtle.ConstantTimeCompare(leftBytes, rightBytes) == 1
}

func decodeDigest(value string) ([]byte, error) {
	value = strings.TrimSpace(strings.TrimPrefix(value, "sha512:"))
	if decoded, err := hex.DecodeString(value); err == nil {
		return decoded, nil
	}
	if decoded, err := base64.StdEncoding.DecodeString(value); err == nil {
		return decoded, nil
	}
	return base64.RawStdEncoding.DecodeString(value)
}

// Public verification must never receive the administrator credential.
func (c *HTTPLPBSReleaseClient) websiteRequest(ctx context.Context, method, path string, payload any, admin bool) (int, []byte, error) {
	endpoint, err := c.endpoint(ctx, path)
	if err != nil {
		return 0, nil, err
	}
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
		body = bytes.NewReader(data)
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return 0, nil, err
	}
	if admin {
		request.Header.Set("Content-Type", "application/json")
		if err := c.authorize(ctx, request); err != nil {
			return 0, nil, err
		}
	}
	client := *c.httpClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(request)
	if err != nil {
		return 0, nil, fmt.Errorf("request failed: %w", err)
	}
	defer response.Body.Close()
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return 0, nil, err
	}
	if len(data) > limit {
		return 0, nil, fmt.Errorf("website response exceeds %d bytes", limit)
	}
	return response.StatusCode, data, nil
}
