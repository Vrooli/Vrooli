package appreports

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

var (
	ErrInvalidFix       = errors.New("invalid application fix report")
	ErrFixUnauthorized  = errors.New("swarm fix report unauthorized")
	ErrFixForbidden     = errors.New("swarm fix report forbidden")
	ErrFixConflict      = errors.New("swarm fix report conflicts with another item")
	ErrFixUncertain     = errors.New("swarm fix report outcome uncertain")
	fixNamePrefix       = "portal-report-"
	fixScenarioIdentity = regexp.MustCompile(`^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$`)
	fixSecretPatterns   = []*regexp.Regexp{
		regexp.MustCompile(`(?i)((?:proxy-)?authorization\s*[:=]\s*(?:(?:bearer|basic|token)\s+)?)[^\s,;]+`),
		regexp.MustCompile(`(?i)\b(bearer\s+)[A-Za-z0-9._~+/-]+=*`),
		regexp.MustCompile(`(?i)\b(cookie|set-cookie)\s*[:=]\s*[^\r\n]+`),
		regexp.MustCompile(`(?i)\b(x-api-key|x-auth-token|x-access-token|api[_-]?key|access[_-]?token|refresh[_-]?token|id[_-]?token|token|client[_-]?secret|password|secret)\s*[:=]\s*[^\s,;]+`),
		regexp.MustCompile(`(?i)([?&](?:token|key|secret|password|auth)=)[^&#\s]+`),
		regexp.MustCompile(`(?i)\b(sk-(?:proj-|ant-api[0-9]*-|ant-)?|gsk_|AIza|gh[pousr]_|xox[baprs]-)[A-Za-z0-9._-]{12,}`),
		regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b`),
	}
)

const MaxFixEvidenceBytes = 64 << 10
const MaxFixMultipartBytes = 256 << 10

type FixSubmission struct {
	ReportID     string         `json:"report_id"`
	Scenario     string         `json:"scenario"`
	OwnerURL     string         `json:"owner_url"`
	Variant      string         `json:"instance_variant"`
	Severity     string         `json:"severity"`
	Title        string         `json:"title"`
	Description  string         `json:"description"`
	Logs         []LogEntry     `json:"logs,omitempty"`
	Inspect      InspectElement `json:"selected_element,omitempty"`
	IntentDigest string         `json:"intent_digest,omitempty"`
}

type FixReceipt struct {
	ReportID string `json:"report_id"`
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Status   string `json:"status"`
	URL      string `json:"url"`
}

type SwarmFixService struct {
	ResolveSwarmURL func(context.Context) (string, error)
	ResolveOwnerURL func(context.Context, string, string) (string, error)
	Client          *http.Client
	Now             func() time.Time
}

func (s *SwarmFixService) Submit(ctx context.Context, bearer string, input FixSubmission) (FixReceipt, error) {
	wantDigest := input.IntentDigest
	input, err := s.normalize(ctx, bearer, input)
	if err != nil {
		return FixReceipt{}, err
	}
	digest := fixIntentDigest(input)
	if wantDigest == "" || wantDigest != digest {
		return FixReceipt{}, ErrInvalidFix
	}
	if s.ResolveSwarmURL == nil {
		return FixReceipt{}, ErrFixUncertain
	}
	base, err := s.ResolveSwarmURL(ctx)
	if err != nil {
		return FixReceipt{}, ErrFixUncertain
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Host == "" || parsed.User != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return FixReceipt{}, ErrFixUncertain
	}
	name := fixNamePrefix + strings.ReplaceAll(input.ReportID, "-", "")
	endpoint := strings.TrimRight(base, "/") + "/api/v1/backlog"
	body, contentType, err := swarmFixMultipart(input, name, s.now())
	if err != nil {
		return FixReceipt{}, ErrInvalidFix
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return FixReceipt{}, ErrFixUncertain
	}
	request.Header.Set("Authorization", "Bearer "+bearer)
	request.Header.Set("Content-Type", contentType)
	response, err := s.do(request)
	if err != nil || response == nil {
		return FixReceipt{}, ErrFixUncertain
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized {
		return FixReceipt{}, ErrFixUnauthorized
	}
	if response.StatusCode == http.StatusForbidden {
		return FixReceipt{}, ErrFixForbidden
	}
	if response.StatusCode == http.StatusConflict {
		return s.readExisting(ctx, base, bearer, input.ReportID, name, digest)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return FixReceipt{}, ErrFixUncertain
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, (64<<10)+1))
	if err != nil || len(data) > 64<<10 {
		return FixReceipt{}, ErrFixUncertain
	}
	var result struct {
		Item struct {
			Kind string `json:"kind"`
			Name string `json:"name"`
		} `json:"item"`
	}
	if err := decodeSingleJSON(data, &result); err != nil || result.Item.Kind != "fix" || result.Item.Name != name {
		return FixReceipt{}, ErrFixUncertain
	}
	return swarmFixReceipt(input.ReportID, result.Item.Kind, result.Item.Name, "created"), nil
}

// Prepare sanitizes and bounds the evidence, then returns a stable digest of the
// owner identity, requested fix and the exact sanitized evidence. It performs
// no owner or Swarm request and stores no data.
func (s *SwarmFixService) Prepare(ctx context.Context, bearer string, input FixSubmission) (string, error) {
	normalized, err := s.normalize(ctx, bearer, input)
	if err != nil {
		return "", err
	}
	return fixIntentDigest(normalized), nil
}

func fixIntentDigest(input FixSubmission) string {
	input.IntentDigest = ""
	data, _ := json.Marshal(input)
	sum := sha256.Sum256(data)
	return fmt.Sprintf("sha256:%x", sum[:])
}

func (s *SwarmFixService) normalize(ctx context.Context, bearer string, input FixSubmission) (FixSubmission, error) {
	id, err := uuid.Parse(input.ReportID)
	if err != nil || id.String() != strings.ToLower(input.ReportID) || bearer == "" || len(bearer) > 16384 || strings.ContainsAny(bearer, " \t\r\n") {
		return FixSubmission{}, ErrInvalidFix
	}
	input.Scenario = strings.TrimSpace(input.Scenario)
	if !fixScenarioIdentity.MatchString(input.Scenario) || input.Scenario == "portal" || (input.Variant != "live" && input.Variant != "shadow") {
		return FixSubmission{}, ErrInvalidFix
	}
	ownerURL, err := url.Parse(strings.TrimSpace(input.OwnerURL))
	if err != nil || ownerURL.Host == "" || ownerURL.User != nil || ownerURL.RawQuery != "" || ownerURL.Fragment != "" || ownerURL.Path != "/" || (ownerURL.Scheme != "http" && ownerURL.Scheme != "https") || s.ResolveOwnerURL == nil {
		return FixSubmission{}, ErrInvalidFix
	}
	resolved, err := s.ResolveOwnerURL(ctx, input.Scenario, input.Variant)
	if err != nil || strings.TrimRight(resolved, "/") != strings.TrimRight(ownerURL.String(), "/") {
		return FixSubmission{}, ErrInvalidFix
	}
	input.Severity = strings.ToLower(strings.TrimSpace(input.Severity))
	if input.Severity != "low" && input.Severity != "normal" && input.Severity != "high" && input.Severity != "critical" {
		return FixSubmission{}, ErrInvalidFix
	}
	input.Title, input.Description = strings.TrimSpace(input.Title), strings.TrimSpace(input.Description)
	if len(input.Title) < 3 || len(input.Title) > 120 || len(input.Description) < 10 || len(input.Description) > 4000 || len(input.Logs) > MaxLogEntries {
		return FixSubmission{}, ErrInvalidFix
	}
	for i := range input.Logs {
		input.Logs[i].Level = sanitizeFixEvidence(input.Logs[i].Level, 32)
		input.Logs[i].Message = sanitizeFixEvidence(input.Logs[i].Message, MaxLogMessage)
		input.Logs[i].Timestamp = sanitizeFixEvidence(input.Logs[i].Timestamp, 64)
	}
	input.Inspect.Selector = sanitizeFixEvidence(input.Inspect.Selector, 512)
	input.Inspect.Tag = sanitizeFixEvidence(input.Inspect.Tag, 32)
	input.Inspect.Text = sanitizeFixEvidence(input.Inspect.Text, 240)
	input.Inspect.FontFamily = sanitizeFixEvidence(input.Inspect.FontFamily, 120)
	input.Inspect.FontSize = sanitizeFixEvidence(input.Inspect.FontSize, 32)
	input.Inspect.FontWeight = sanitizeFixEvidence(input.Inspect.FontWeight, 16)
	input.Inspect.Color = sanitizeFixEvidence(input.Inspect.Color, 64)
	input.Inspect.BackgroundColor = sanitizeFixEvidence(input.Inspect.BackgroundColor, 64)
	if input.Inspect.Width < 0 || input.Inspect.Width > 100_000 || input.Inspect.Height < 0 || input.Inspect.Height > 100_000 {
		return FixSubmission{}, ErrInvalidFix
	}
	input.IntentDigest = ""
	evidence, err := fixEvidenceJSON(input)
	if err != nil || len(evidence) > MaxFixEvidenceBytes {
		return FixSubmission{}, ErrInvalidFix
	}
	return input, nil
}

// sanitizeFixEvidence redacts credential-bearing patterns, replaces control
// characters with spaces, trims, and then truncates at a UTF-8 rune boundary.
// The byte cap is applied after redaction and control handling.
func sanitizeFixEvidence(value string, maxBytes int) string {
	var clean strings.Builder
	for _, r := range value {
		if unicode.IsControl(r) {
			clean.WriteByte(' ')
		} else {
			clean.WriteRune(r)
		}
	}
	value = strings.TrimSpace(clean.String())
	for _, pattern := range fixSecretPatterns {
		value = pattern.ReplaceAllString(value, "${1}[REDACTED]")
	}
	value = strings.TrimSpace(value)
	if len(value) <= maxBytes {
		return value
	}
	value = value[:maxBytes]
	for !utf8.ValidString(value) {
		value = value[:len(value)-1]
	}
	return strings.TrimSpace(value)
}

func fixEvidenceJSON(input FixSubmission) ([]byte, error) {
	data := struct {
		Logs    []LogEntry     `json:"logs"`
		Inspect InspectElement `json:"selected_element"`
	}{input.Logs, input.Inspect}
	return json.Marshal(data)
}

func (s *SwarmFixService) readExisting(ctx context.Context, base, bearer, reportID, name, digest string) (FixReceipt, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/api/v1/backlog/fix/"+url.PathEscape(name), nil)
	if err != nil {
		return FixReceipt{}, ErrFixUncertain
	}
	request.Header.Set("Authorization", "Bearer "+bearer)
	response, err := s.do(request)
	if err != nil || response == nil {
		return FixReceipt{}, ErrFixUncertain
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized {
		return FixReceipt{}, ErrFixUnauthorized
	}
	if response.StatusCode == http.StatusForbidden {
		return FixReceipt{}, ErrFixForbidden
	}
	if response.StatusCode != http.StatusOK {
		return FixReceipt{}, ErrFixConflict
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 64<<10+1))
	if err != nil || len(data) > 64<<10 {
		return FixReceipt{}, ErrFixConflict
	}
	var result struct {
		Item struct {
			Kind string   `json:"kind"`
			Name string   `json:"name"`
			Tags []string `json:"tags"`
		} `json:"item"`
	}
	if err := decodeSingleJSON(data, &result); err != nil || result.Item.Kind != "fix" || result.Item.Name != name {
		return FixReceipt{}, ErrFixConflict
	}
	want, wantDigest := "portal-report:"+reportID, "portal-intent:"+digest
	foundID, foundDigest := false, false
	for _, tag := range result.Item.Tags {
		if tag == want {
			foundID = true
		}
		if tag == wantDigest {
			foundDigest = true
		}
	}
	if foundID && foundDigest {
		return swarmFixReceipt(reportID, "fix", name, "existing"), nil
	}
	return FixReceipt{}, ErrFixConflict
}

func decodeSingleJSON(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return errors.New("unexpected trailing JSON")
	}
	return nil
}

func (s *SwarmFixService) client() *http.Client {
	if s.Client != nil {
		return s.Client
	}
	return &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (s *SwarmFixService) do(request *http.Request) (*http.Response, error) {
	client := *s.client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return client.Do(request)
}

func (s *SwarmFixService) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func swarmFixReceipt(reportID, kind, name, status string) FixReceipt {
	return FixReceipt{ReportID: reportID, Kind: kind, Name: name, Status: status, URL: "/apps/swarm-manager/proxy/backlog/" + kind + "/" + name}
}

func swarmFixMultipart(input FixSubmission, name string, now time.Time) ([]byte, string, error) {
	logs, err := json.Marshal(input.Logs)
	if err != nil {
		return nil, "", err
	}
	inspect, err := json.Marshal(input.Inspect)
	if err != nil {
		return nil, "", err
	}
	report := map[string]any{
		"schema_version": 1, "source": "portal", "report_id": input.ReportID,
		"scenario": input.Scenario, "owner_url": input.OwnerURL, "instance_variant": input.Variant,
		"severity": input.Severity, "title": input.Title, "description": input.Description,
		"reported_at": now.Format(time.RFC3339), "selected_element": input.Inspect,
		"logs": input.Logs, "screenshot": map[string]string{"state": "not attached", "reason": "Portal Swarm submission omits screenshot data while its retention policy is pending"},
	}
	reportBytes, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return nil, "", err
	}
	files := []struct {
		Path, ContentType string
		Content           []byte
	}{{"evidence/report.json", "application/json", reportBytes}}
	if len(input.Logs) > 0 {
		files = append(files, struct {
			Path, ContentType string
			Content           []byte
		}{"evidence/logs.json", "application/json", logs})
	}
	if input.Inspect.Selector != "" {
		files = append(files, struct {
			Path, ContentType string
			Content           []byte
		}{"evidence/selected-element.json", "application/json", inspect})
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	item := map[string]any{
		"name": name, "title": input.Title, "description": input.Description,
		"kind": "fix", "priority": 5,
		"tags":             []string{"origin:portal", "portal-report:" + input.ReportID, "portal-intent:" + fixIntentDigest(input), "severity:" + input.Severity},
		"acceptance_allow": []string{fmt.Sprintf("scenarios/%s/**", input.Scenario)},
	}
	itemBytes, err := json.Marshal(item)
	if err != nil {
		return nil, "", err
	}
	if err := writer.WriteField("item", string(itemBytes)); err != nil {
		return nil, "", err
	}
	type manifestEntry struct {
		Field       string `json:"field"`
		Path        string `json:"path"`
		ContentType string `json:"content_type"`
	}
	manifest := struct {
		Files []manifestEntry `json:"files"`
	}{Files: make([]manifestEntry, 0, len(files))}
	for i, file := range files {
		field := fmt.Sprintf("file_%d", i)
		part, err := writer.CreateFormFile(field, filepath.Base(file.Path))
		if err != nil {
			return nil, "", err
		}
		if _, err := part.Write(file.Content); err != nil {
			return nil, "", err
		}
		manifest.Files = append(manifest.Files, manifestEntry{Field: field, Path: file.Path, ContentType: file.ContentType})
	}
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		return nil, "", err
	}
	if err := writer.WriteField("files_manifest", string(manifestBytes)); err != nil {
		return nil, "", err
	}
	if err := writer.Close(); err != nil {
		return nil, "", err
	}
	if body.Len() > MaxFixMultipartBytes {
		return nil, "", ErrInvalidFix
	}
	return body.Bytes(), writer.FormDataContentType(), nil
}
