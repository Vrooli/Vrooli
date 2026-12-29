package deployments

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"deployment-manager/shared"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/receiptsigning"
	"github.com/vrooli/api-core/servicetoken"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	credentialauthoritysigning "github.com/vrooli/vrooli/packages/credential-authority-go/receiptsigning"
	s2cdeploymentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/deployments"
	s2cdeploymentsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/deployments/deploymentsv1connect"
)

// HTTPCloudHealthClient calls scenario-to-cloud's health endpoint.
type HTTPCloudHealthClient struct {
	httpClient     *http.Client
	serviceTokens  *servicetoken.Tokens
	baseURL        string
	resolveBaseURL func(context.Context) (string, error)
	log            func(string, map[string]interface{})
	pollInterval   time.Duration
	// receiptVerifier is the independent consumer-side trust root for
	// scenario-to-cloud receipts. Direct struct construction is retained for
	// lightweight tests and legacy callers; production constructors require
	// verification and fail closed when the verifier is unavailable.
	receiptVerifier           receiptsigning.ReceiptSigner
	receiptVerificationStrict bool
}

const cloudDeploymentPollInterval = time.Second
const cloudReceiptSigningIdentity = "scenario-to-cloud/receipt-signing"

// ErrCloudOperationAmbiguous means S2C admission may have committed but its
// owner read-back was unavailable. Callers must leave the release resumable
// for reconciliation instead of recording an ordinary failure.
var ErrCloudOperationAmbiguous = errors.New("scenario-to-cloud operation outcome is ambiguous")

// NewHTTPCloudHealthClient constructs the default cloud health client through
// scenario discovery.
func NewHTTPCloudHealthClient(log func(string, map[string]interface{})) (*HTTPCloudHealthClient, error) {
	verifier, err := newCloudReceiptVerifier()
	if err != nil && log != nil {
		log("cloud receipt verification unavailable", map[string]interface{}{"error": err.Error()})
	}
	if configured := strings.TrimSpace(os.Getenv("SCENARIO_TO_CLOUD_URL")); configured != "" {
		client := NewHTTPCloudHealthClientAt(configured, log)
		client.serviceTokens = deploymentManagerScenarioToCloudTokens()
		client.receiptVerifier = verifier
		client.receiptVerificationStrict = true
		return client, nil
	}
	// Interactive caller proofs require a literal loopback address. Discovery
	// normally emits "localhost", which is a DNS name and fails that boundary.
	resolver := discovery.NewResolver(discovery.ResolverConfig{Host: "127.0.0.1"})
	return &HTTPCloudHealthClient{
		httpClient:    &http.Client{Timeout: 30 * time.Second},
		serviceTokens: deploymentManagerScenarioToCloudTokens(),
		resolveBaseURL: func(ctx context.Context) (string, error) {
			return resolver.ResolveScenarioURLDefault(ctx, "scenario-to-cloud")
		},
		log:                       log,
		pollInterval:              cloudDeploymentPollInterval,
		receiptVerifier:           verifier,
		receiptVerificationStrict: true,
	}, nil
}

// NewHTTPCloudHealthClientAt is a deterministic constructor for unit tests
// and explicitly supplied callers; production discovery remains the default.
func NewHTTPCloudHealthClientAt(baseURL string, log func(string, map[string]interface{})) *HTTPCloudHealthClient {
	return &HTTPCloudHealthClient{
		httpClient:   &http.Client{Timeout: 30 * time.Second},
		baseURL:      strings.TrimRight(baseURL, "/"),
		log:          log,
		pollInterval: cloudDeploymentPollInterval,
	}
}

// newCloudReceiptVerifier loads the same credential-authority trust root used
// by scenario-to-cloud's production receipt signer. Key material stays inside
// the authority-backed signer; it never enters this client.
func newCloudReceiptVerifier() (receiptsigning.ReceiptSigner, error) {
	authority, err := credentialauthority.Default()
	if err != nil {
		return nil, err
	}
	return credentialauthoritysigning.New(credentialauthoritysigning.Config{
		Identity:        credentialauthority.Identity(cloudReceiptSigningIdentity),
		Store:           authority,
		AllowedPurposes: []receiptsigning.Purpose{receiptsigning.PurposeCloudEvidenceReceipt},
	})
}

func (c *HTTPCloudHealthClient) generatedDeploymentClient(ctx context.Context) (s2cdeploymentsconnect.DeploymentsServiceClient, error) {
	baseURL, err := c.baseURLFor(ctx)
	if err != nil {
		return nil, err
	}
	httpClient := c.httpClient
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	if operator, ok := cloudOperatorClient(ctx, baseURL, httpClient); ok {
		return s2cdeploymentsconnect.NewDeploymentsServiceClient(operator, strings.TrimRight(baseURL, "/")), nil
	}
	options, err := c.scenarioToCloudClientOptions(ctx)
	if err != nil {
		return nil, err
	}
	return s2cdeploymentsconnect.NewDeploymentsServiceClient(httpClient, strings.TrimRight(baseURL, "/"), options...), nil
}

func (c *HTTPCloudHealthClient) cloudPollTicker() *time.Ticker {
	interval := c.pollInterval
	if interval <= 0 {
		interval = cloudDeploymentPollInterval
	}
	return time.NewTicker(interval)
}

type cloudDeploymentStatus struct {
	Status       string `json:"status"`
	ErrorMessage string `json:"error_message"`
}

func (c *HTTPCloudHealthClient) cloudDeploymentStatus(ctx context.Context, id string) (cloudDeploymentStatus, error) {
	var envelope struct {
		Deployment cloudDeploymentStatus `json:"deployment"`
	}
	if err := c.cloudJSON(ctx, http.MethodGet, "/api/v1/deployments/"+url.PathEscape(id), nil, http.StatusOK, &envelope); err != nil {
		return cloudDeploymentStatus{}, fmt.Errorf("read cloud deployment %s: %w", id, err)
	}
	return envelope.Deployment, nil
}

func (c *HTTPCloudHealthClient) cloudJSON(ctx context.Context, method, path string, payload interface{}, expectedStatus int, out interface{}) error {
	baseURL, err := c.baseURLFor(ctx)
	if err != nil {
		return err
	}
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		body = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, baseURL+path, body)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client, _ := cloudOperatorClient(ctx, baseURL, c.httpClient)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return decodeCloudResponse(resp, expectedStatus, out)
}

func decodeCloudResponse(resp *http.Response, expectedStatus int, out any) error {
	createReplay := expectedStatus == http.StatusCreated && resp.StatusCode == http.StatusOK
	if resp.StatusCode != expectedStatus && !createReplay {
		// Owner payloads can contain private manifest or transport diagnostics.
		// Only return safe, actionable categories to durable operation history.
		return cloudOwnerStatus(resp.StatusCode)
	}
	const maxResponse = 16 << 20
	responseBody, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if readErr != nil {
		return fmt.Errorf("read response: %w", readErr)
	}
	if len(responseBody) > maxResponse {
		return errors.New("Scenario to Cloud response exceeded the operation limit")
	}
	if out != nil && len(bytes.TrimSpace(responseBody)) > 0 {
		if err := json.Unmarshal(responseBody, out); err != nil {
			return fmt.Errorf("decode response: %w", err)
		}
	}
	return nil
}

func validDeploymentScenarioID(scenarioID string) bool {
	return scenarioID != "" && len(scenarioID) <= 200
}

// ListScenarioDeployments returns bounded exact target identities from S2C for
// a scenario. It is a read-only owner projection; no SSH locator credentials
// or deployment manifests are returned.
func (c *HTTPCloudHealthClient) ListScenarioDeployments(ctx context.Context, scenarioID string) ([]CloudDeploymentOption, error) {
	scenarioID = strings.TrimSpace(scenarioID)
	if !validDeploymentScenarioID(scenarioID) {
		return nil, errors.New("scenario_id is required and must be at most 200 characters")
	}
	client, err := c.generatedDeploymentClient(ctx)
	if err != nil {
		return nil, err
	}
	const pageSize = 100
	const maxItems = 2000
	result := make([]CloudDeploymentOption, 0)
	seen := make(map[string]bool)
	pageToken := ""
	for {
		response, err := client.ListDeployments(ctx, connect.NewRequest(&s2cdeploymentsv1.ListDeploymentsRequest{
			ScenarioId: scenarioID, PageSize: pageSize, PageToken: pageToken,
		}))
		if err != nil {
			return nil, fmt.Errorf("list scenario-to-cloud deployments for %q: %w", scenarioID, err)
		}
		if response.Msg.GetSchemaVersion() != "1" {
			return nil, errors.New("scenario-to-cloud deployment list response is incomplete")
		}
		result, err = appendDeploymentOptions(result, response.Msg.GetDeployments(), scenarioID, maxItems)
		if err != nil {
			return nil, err
		}
		pageToken = response.Msg.GetNextPageToken()
		if pageToken == "" {
			break
		}
		if seen[pageToken] || len(seen) >= maxItems {
			return nil, errors.New("scenario-to-cloud deployment list did not advance")
		}
		seen[pageToken] = true
	}
	return result, nil
}

func appendDeploymentOptions(result []CloudDeploymentOption, page []*s2cdeploymentsv1.DeploymentSummary, scenarioID string, maxItems int) ([]CloudDeploymentOption, error) {
	for _, deployment := range page {
		ref := deployment.GetRef()
		target := ref.GetTarget()
		if target == nil {
			return nil, errors.New("scenario-to-cloud deployment list contains an incomplete target identity")
		}
		targetID := s2cTargetKey(target.GetMachineId(), target.GetComputeManagerInstanceId(), target.GetLocator().GetHost())
		if ref.GetId() == "" || ref.GetScenarioId() != scenarioID || targetID == "" {
			return nil, errors.New("scenario-to-cloud deployment list contains an unbound deployment or target")
		}
		if len(result) >= maxItems {
			return nil, fmt.Errorf("scenario-to-cloud deployment list exceeds the %d item review bound", maxItems)
		}
		item := CloudDeploymentOption{
			instanceID:   target.GetComputeManagerInstanceId(),
			DeploymentID: ref.GetId(), ScenarioID: ref.GetScenarioId(), Environment: ref.GetEnvironment(),
			TargetID: targetID, Name: deployment.GetName(), Status: deployment.GetStatus(), Domain: deployment.GetDomain(),
		}
		if timestamp := deployment.GetLastDeployedAt(); timestamp != nil {
			value := timestamp.AsTime().UTC()
			item.LastDeployed = &value
		}
		result = append(result, item)
	}
	return result, nil
}

func s2cTargetKey(machineID, computeManagerID, host string) string {
	if value := strings.TrimSpace(machineID); value != "" {
		return "machine:" + value
	}
	if value := strings.TrimSpace(computeManagerID); value != "" {
		return "compute-manager:" + value
	}
	if value := strings.TrimSpace(host); value != "" {
		return "host:" + value
	}
	return ""
}

func (c *HTTPCloudHealthClient) baseURLFor(ctx context.Context) (string, error) {
	baseURL := strings.TrimSpace(c.baseURL)
	if c.resolveBaseURL != nil {
		resolved, err := c.resolveBaseURL(ctx)
		if err != nil {
			return "", fmt.Errorf("resolve scenario-to-cloud URL: %w", err)
		}
		baseURL = strings.TrimSpace(resolved)
	}
	validated, err := shared.ValidateServiceURL(baseURL)
	if err != nil {
		return "", fmt.Errorf("scenario-to-cloud URL: %w", err)
	}
	return validated, nil
}

type cloudOwnerHTTPError struct {
	status int
	detail string
}

func (e *cloudOwnerHTTPError) Error() string {
	return fmt.Sprintf("Scenario to Cloud returned status %d. %s", e.status, e.detail)
}

func cloudOwnerStatus(status int) error {
	detail := "Check the operation in Scenario to Cloud."
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		detail = "Open Scenario to Cloud with an authorized session, then resume the saved operation."
	case http.StatusPreconditionFailed, http.StatusConflict:
		detail = "The reviewed target may have changed. Refresh deployment details and check the approved plan."
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		detail = "Check the app, source bundle and deployment settings in Scenario to Cloud."
	case http.StatusTooManyRequests, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		detail = "Wait for Scenario to Cloud to recover, then refresh the saved operation."
	}
	return &cloudOwnerHTTPError{status: status, detail: detail}
}
