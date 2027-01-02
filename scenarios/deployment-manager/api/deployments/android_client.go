package deployments

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/servicetoken"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

// HTTPAndroidRamp uses only producer-owned immutable refs and matrix routes.
// Debug builds submit the server-selected web bundle directory. Validation
// and download accept only producer-owned artifact identities.
type HTTPAndroidRamp struct {
	port          func(context.Context) (int, error)
	Authorization func(context.Context) (string, error)
}

// Resolve the Android producer through the lifecycle registry for each
// operation. A separate URL override could redirect the service principal.
func NewHTTPAndroidRamp() *HTTPAndroidRamp {
	return &HTTPAndroidRamp{port: func(ctx context.Context) (int, error) {
		return discovery.ResolveScenarioPortDefault(ctx, "scenario-to-android")
	}, Authorization: androidServiceTokens.Authorization}
}

const deploymentManagerAndroidPrincipal = "deployment-manager-scenario-to-android"

// Polls for the same producer share its scoped, short-lived token. Discovery
// still resolves the current producer on each operation.
var androidServiceTokens = deploymentManagerAndroidTokens()

func deploymentManagerAndroidTokens() *servicetoken.Tokens {
	return servicetoken.New(servicetoken.Config{
		Name:   "deployment-manager scenario-to-android validation",
		Expect: servicetoken.ExpectIdentity("deployment-manager-scenario-to-android", "scenario-authenticator:scenario-to-android", "scenario-to-android:read", "scenario-to-android:write"),
		Credential: func(context.Context) (string, error) {
			authority, err := credentialauthority.Default()
			if err != nil {
				return "", err
			}
			identity, err := credentialauthority.ParseIdentity("scenario-authenticator/service-principal/" + deploymentManagerAndroidPrincipal + "/scenario-to-android")
			if err != nil {
				return "", err
			}
			return authority.Require(identity, "credential")
		},
	}, servicetoken.WithExchanger(servicetoken.AuthenticatorExchanger(&http.Client{Timeout: 5 * time.Second}, func(ctx context.Context) (string, error) {
		if configured := strings.TrimSpace(os.Getenv("SCENARIO_AUTHENTICATOR_API_URL")); configured != "" {
			return strings.TrimRight(configured, "/"), nil
		}
		return discovery.ResolveScenarioURLDefault(ctx, "scenario-authenticator")
	})))
}

type androidArtifactMetadata struct {
	ImmutableRef    string `json:"immutable_ref"`
	Checksum        string `json:"checksum"`
	APKChecksum     string `json:"apk_checksum"`
	PackageName     string `json:"package_name"`
	VersionName     string `json:"version_name"`
	VersionCode     int64  `json:"version_code"`
	Signing         string `json:"signing"`
	SigningIdentity string `json:"signing_identity"`
}

type androidRunView struct {
	RunID  string `json:"run_id"`
	Matrix struct {
		MatrixID       string `json:"matrix_id"`
		ScenarioName   string `json:"scenario_name"`
		ArtifactDigest string `json:"artifact_digest"`
		Targets        []struct {
			TargetID    string `json:"target_id"`
			DisplayName string `json:"display_name"`
		} `json:"targets"`
	} `json:"matrix"`
	State     string `json:"state"`
	Selection struct {
		Metadata            map[string]string `json:"metadata"`
		DeploymentProfileID string            `json:"deployment_profile_id"`
		DeploymentGitCommit string            `json:"deployment_git_commit"`
	} `json:"selection"`
	Gate struct {
		Passed bool `json:"passed"`
	} `json:"gate"`
	ReleaseReport map[string]any `json:"release_report"`
}

var matrixRunID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,255}$`)

// A matrix start spans several requests. Resolve its origin once so a
// discovery change cannot move the upload or poll to another server.
type androidSession struct {
	client        *http.Client
	authorization func(context.Context) (string, error)
}

// The producer binds to IPv4 loopback. Discovery selects only the port.
// Neither the calling app nor the registry can substitute a remote host.
func (c *HTTPAndroidRamp) service(ctx context.Context) (*androidSession, error) {
	if c == nil || c.port == nil {
		return nil, errors.New("scenario-to-android client is not configured")
	}
	port, err := c.port(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errAndroidDiscovery, err)
	}
	if port < 1 || port > 65535 {
		return nil, errors.New("invalid scenario-to-android port")
	}
	return &androidSession{client: androidClient(port), authorization: c.Authorization}, nil
}

const androidHost = "scenario-to-android.invalid"

// Keep discovery out of the HTTP authority. This transport has no proxy,
// DNS fallback or shared connection pool across producer restarts.
func androidClient(port int) *http.Client {
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	return &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				if network != "tcp" || addr != androidHost+":80" {
					return nil, errors.New("unexpected Android service destination")
				}
				return (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp4", address)
			},
			IdleConnTimeout: 30 * time.Second,
		},
		Timeout:       25 * time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// Construct only producer-owned routes. The caller supplies data through
// encoded queries, a JSON body, or a validated matrix identifier.
func (s *androidSession) send(ctx context.Context, path string, query url.Values, payload, result any) error {
	method, err := androidMethod(path)
	if err != nil {
		return err
	}
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://"+androidHost, body)
	if err != nil {
		return err
	}
	req.URL.Path = path
	req.URL.RawQuery = query.Encode()
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if err := s.authorize(ctx, req); err != nil {
		return err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &androidResponseError{method, path, resp.StatusCode}
	}
	return decodeAndroidResponse(resp.Body, result)
}

func decodeAndroidResponse(body io.Reader, result any) error {
	data, err := io.ReadAll(io.LimitReader(body, (8<<20)+1))
	if err != nil {
		return err
	}
	if len(data) > 8<<20 {
		return errors.New("Android validation response is too large")
	}

	if err := json.Unmarshal(data, result); err != nil {
		return fmt.Errorf("decode scenario-to-android response: %w", err)
	}
	return nil
}

func androidMethod(path string) (string, error) {
	method := http.MethodGet
	switch path {
	case "/api/v1/android/artifacts/metadata", "/api/v1/validation/catalog":
	case "/api/v1/android/matrices", "/api/v1/android/build":
		method = http.MethodPost
	default:
		id, ok := strings.CutPrefix(path, "/api/v1/validation/matrices/")
		if !ok {
			return "", errors.New("unknown Android producer route")
		}
		if v, start := strings.CutSuffix(id, "/start"); start {
			method = http.MethodPost
			id = v
		}
		if !matrixRunID.MatchString(id) {
			return "", errors.New("invalid matrix ID")
		}
	}
	return method, nil
}

func (s *androidSession) matrix(ctx context.Context, runID string, start bool) (map[string]any, error) {
	if !matrixRunID.MatchString(runID) {
		return nil, errors.New("invalid matrix ID")
	}
	path := "/api/v1/validation/matrices/" + runID
	if start {
		path += "/start"
	}
	var run map[string]any
	err := s.send(ctx, path, nil, nil, &run)
	return run, err
}

func (m androidArtifactMetadata) matches(ref string) bool {
	return m.ImmutableRef == ref && m.verifiedPair() && m.PackageName != "" && m.VersionName != "" && m.VersionCode > 0 && m.Signing != ""
}

// Preserve all producer-owned target fields when submitting the selection.
type androidTarget struct {
	Descriptor struct {
		ID        string `json:"target_id"`
		Name      string `json:"display_name"`
		Available bool   `json:"available"`
		Reason    string `json:"reason"`
	} `json:"descriptor"`
	raw json.RawMessage
}

func chooseDevice(entries []json.RawMessage, requested string) (androidTarget, error) {
	var selected androidTarget
	var ids []string
	for _, raw := range entries {
		var entry androidTarget
		if json.Unmarshal(raw, &entry) != nil {
			continue
		}
		d := entry.Descriptor
		if d.ID == "" || strings.HasPrefix(d.ID, "android:emulator:") {
			continue
		}
		entry.raw = raw
		if d.ID == requested {
			if !d.Available {
				if d.Reason == "" {
					d.Reason = "scenario-to-android reports the target unavailable"
				}
				return androidTarget{}, fmt.Errorf("requested Android target %q is unavailable: %s", requested, d.Reason)
			}
			return entry, nil
		}
		if d.Available {
			selected = entry
			ids = append(ids, d.ID)
		}
	}
	return automaticDevice(requested, selected, ids)
}

func automaticDevice(requested string, selected androidTarget, ids []string) (androidTarget, error) {
	if requested != "" {
		return androidTarget{}, fmt.Errorf("requested Android target %q is not in the scenario-to-android catalog", requested)
	}
	switch len(ids) {
	case 0:
		return androidTarget{}, errors.New("no available physical Android target")
	case 1:
		return selected, nil
	default:
		return androidTarget{}, fmt.Errorf("multiple physical Android targets are available; specify target_id to choose one: %s", strings.Join(ids, ", "))
	}
}

func (s *androidSession) device(ctx context.Context, request AndroidValidationRequest) (androidTarget, error) {
	var catalog struct {
		Targets []json.RawMessage `json:"targets"`
	}
	if err := s.send(ctx, "/api/v1/validation/catalog", url.Values{"scenario": {request.Scenario}}, nil, &catalog); err != nil {
		return androidTarget{}, err
	}
	if catalog.Targets == nil {
		return androidTarget{}, errors.New("scenario-to-android catalog returned no target list")
	}
	return chooseDevice(catalog.Targets, request.TargetID)
}

func (c *HTTPAndroidRamp) Start(ctx context.Context, request AndroidValidationRequest) (*AndroidValidationResult, error) {
	s, err := c.service(ctx)
	if err != nil {
		return nil, err
	}
	defer s.client.CloseIdleConnections()

	if request.Scenario == "" {
		return nil, errors.New("deployment profile has no scenario")
	}
	var metadata androidArtifactMetadata
	query := url.Values{"immutable_ref": {request.ArtifactRef}}
	if err = s.send(ctx, "/api/v1/android/artifacts/metadata", query, nil, &metadata); err != nil {
		return nil, err
	}
	if !metadata.matches(request.ArtifactRef) {
		return nil, errors.New("scenario-to-android returned incomplete or mismatched immutable artifact metadata")
	}
	selected, err := s.device(ctx, request)
	if err != nil {
		return nil, err
	}
	targetID, targetName := selected.Descriptor.ID, selected.Descriptor.Name
	selection := map[string]any{
		"scenario_name": request.Scenario, "artifact_digest": metadata.Checksum,
		"deployment_profile_id": request.ProfileID, "deployment_git_commit": request.GitCommitHash,
		"idempotency_key":      androidIdempotencyKey(request, targetID),
		"environment_profiles": []int{1}, "max_concurrency": 1,
		"journeys": []map[string]string{{"journey_id": androidTemporaryJourney}},
		"targets":  []json.RawMessage{selected.raw},
		"metadata": map[string]string{
			"immutable_ref": metadata.ImmutableRef, "scenario_name": request.Scenario, "install_mode": "temporary",
		},
	}

	var created struct {
		RunID string `json:"run_id"`
	}
	if err = s.send(ctx, "/api/v1/android/matrices", nil, map[string]any{"artifact_ref": request.ArtifactRef, "selection": selection}, &created); err != nil {
		return nil, err
	}
	runID := created.RunID
	if !matrixRunID.MatchString(runID) {
		return nil, errors.New("scenario-to-android matrix creation returned no valid run_id")
	}
	if _, err = s.matrix(ctx, runID, true); err != nil {
		return nil, err
	}
	runBody, err := s.matrix(ctx, runID, false)
	if err != nil {
		return nil, err
	}
	return androidValidationResult(runBody, runID, request.ArtifactRef, metadata.Checksum, targetID, targetName)
}

func androidIdempotencyKey(request AndroidValidationRequest, targetID string) string {
	identity := strings.Join([]string{request.ProfileID, request.Scenario, request.GitCommitHash, request.ArtifactRef, targetID, androidTemporaryJourney}, "\x00")
	digest := sha256.Sum256([]byte(identity))
	return "deployment-manager-android:" + hex.EncodeToString(digest[:])
}

func (c *HTTPAndroidRamp) Status(ctx context.Context, runID string) (*AndroidValidationResult, error) {
	s, err := c.service(ctx)
	if err != nil {
		return nil, err
	}
	defer s.client.CloseIdleConnections()
	body, err := s.matrix(ctx, runID, false)
	if err != nil {
		return nil, err
	}
	return androidValidationResult(body, runID, "", "", "", "")
}

func androidValidationResult(runBody map[string]any, runID, expectedRef, expectedDigest, expectedTargetID, expectedTargetName string) (*AndroidValidationResult, error) {
	viewBytes, _ := json.Marshal(runBody)
	var view androidRunView
	if err := json.Unmarshal(viewBytes, &view); err != nil {
		return nil, fmt.Errorf("decode Android validation result: %w", err)
	}
	if err := view.validate(runID, expectedRef, expectedDigest); err != nil {
		return nil, err
	}
	artifactRef := view.Selection.Metadata["immutable_ref"]
	view.ReleaseReport = stringMapAny(view.ReleaseReport)
	profileID := view.Selection.DeploymentProfileID
	commit := view.Selection.DeploymentGitCommit
	if profileID == "" || commit == "" {
		return nil, errors.New("scenario-to-android validation run is not bound to a Deployment Manager profile and commit")
	}
	targetID := view.Matrix.Targets[0].TargetID
	targetName := view.Matrix.Targets[0].DisplayName
	if expectedTargetID != "" && (targetID != expectedTargetID || targetName != expectedTargetName) {
		return nil, errors.New("scenario-to-android changed the selected target identity")
	}
	return &AndroidValidationResult{RunID: view.RunID, State: view.State, ProfileID: profileID, GitCommitHash: commit, MatrixID: view.Matrix.MatrixID, Scenario: view.Matrix.ScenarioName, ArtifactRef: artifactRef, ArtifactDigest: view.Matrix.ArtifactDigest, TargetID: targetID, TargetName: targetName, GatePassed: view.Gate.Passed, ReleaseReport: view.ReleaseReport, Run: runBody}, nil
}

func stringMapAny(values map[string]any) map[string]any {
	if values == nil {
		return map[string]any{}
	}
	return values
}

func (view androidRunView) validate(runID, expectedRef, expectedDigest string) error {
	if view.RunID != runID || view.Matrix.MatrixID == "" || view.Matrix.ScenarioName == "" || view.Matrix.ArtifactDigest == "" {
		return errors.New("scenario-to-android returned a validation result with mismatched run or artifact identity")
	}
	if expectedRef != "" && view.Matrix.ArtifactDigest != expectedDigest {
		return errors.New("scenario-to-android returned a validation result with mismatched artifact digest")
	}
	if len(view.Matrix.Targets) != 1 {
		return errors.New("scenario-to-android validation result does not preserve the exact selected Android target")
	}
	artifactRef := view.Selection.Metadata["immutable_ref"]
	if expectedRef != "" && artifactRef != expectedRef {
		return errors.New("scenario-to-android validation result does not preserve the requested immutable artifact ref")
	}
	return nil
}

func (s *androidSession) authorize(ctx context.Context, req *http.Request) error {
	if s.authorization == nil {
		return errors.New("scenario-to-android service identity is not configured")
	}
	value, err := s.authorization(ctx)
	if err != nil {
		return fmt.Errorf("scenario-to-android service identity: %w", err)
	}
	if strings.TrimSpace(value) == "" {
		return errors.New("empty scenario-to-android authorization")
	}
	req.Header.Set("Authorization", value)
	return nil
}
