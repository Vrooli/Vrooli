package gitsource

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/vrooli/api-core/authn"
)

const (
	producerInspectPath = "/api/v1/source-builds/inspect"
	producerBuildPath   = "/api/v1/source-builds"
	producerBindPath    = "/api/v1/source-builds/bind"
	producerStagePath   = "/api/v1/source-builds/stage"
	producerCapability  = "deployment-manager:write"

	maxProducerResponseBytes       = int64(1 << 20)
	maxStageResponseBytes    int64 = 760 << 20
)

type requestKey struct{}

// WithRequest keeps the person's HTTP request in the context so the producer
// call can forward that person's proof through the existing local-client
// boundary. The repository locator is never placed in the forwarded URL or logs.
func WithRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestKey{}, r)))
	})
}

func incomingRequest(ctx context.Context) *http.Request {
	request, _ := ctx.Value(requestKey{}).(*http.Request)
	return request
}

// HTTPClient calls deployment-manager's source-build owner as the person who
// asked. It never reads deployment-manager state files and never falls back to
// a server credential.
type HTTPClient struct {
	Auth    func() authn.Config
	Resolve func(context.Context, string) (string, error)
	HTTP    *http.Client
}

func (c *HTTPClient) Inspect(ctx context.Context, request ProducerRequest) (Inspection, error) {
	var answer Inspection
	if err := c.post(ctx, producerInspectPath, request, &answer); err != nil {
		return Inspection{}, err
	}
	return answer, nil
}

func (c *HTTPClient) Build(ctx context.Context, request ProducerRequest) (Receipt, error) {
	var answer Receipt
	if err := c.post(ctx, producerBuildPath, request, &answer); err != nil {
		return Receipt{}, err
	}
	return answer, nil
}

func (c *HTTPClient) Bind(ctx context.Context, request BindRequest) (Receipt, error) {
	var answer Receipt
	if err := c.post(ctx, producerBindPath, request, &answer); err != nil {
		return Receipt{}, err
	}
	return answer, nil
}

func (c *HTTPClient) Stage(ctx context.Context, request StageRequest) (StageContent, error) {
	var answer StageContent
	if err := c.postLimited(ctx, producerStagePath, request, &answer, maxStageResponseBytes); err != nil {
		return StageContent{}, err
	}
	return answer, nil
}

func (c *HTTPClient) post(ctx context.Context, path string, body any, answer any) error {
	return c.postLimited(ctx, path, body, answer, maxProducerResponseBytes)
}

func (c *HTTPClient) postLimited(ctx context.Context, path string, body any, answer any, maxResponseBytes int64) error {
	if c == nil || c.Auth == nil || c.Resolve == nil {
		return refuse("unavailable", "The source build service is not configured on this computer.")
	}
	incoming := incomingRequest(ctx)
	if incoming == nil {
		return refuse("permission_denied", "A source build needs a person who can change this computer.")
	}
	local, err := c.Auth().LocalClientFor(incoming, "deployment-manager", path, producerCapability, c.Resolve)
	if err != nil {
		if errors.Is(err, authn.ErrHumanRequired) || errors.Is(err, authn.ErrCapability) {
			return refuse("permission_denied", "A source build needs a person who can change this computer.")
		}
		return refuse("unavailable", "The source build service is not reachable on this computer.")
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return refuse("invalid_request", "The source build request could not be sent.")
	}
	target, err := url.Parse(local.BaseURL())
	if err != nil {
		return refuse("unavailable", "The source build service address is not valid.")
	}
	target.Path = path
	target.RawPath = ""
	target.RawQuery = ""
	target.Fragment = ""
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), bytes.NewReader(payload))
	if err != nil {
		return refuse("invalid_request", "The source build request could not be sent.")
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Minute}
	}
	response, err := local.Do(httpRequest)
	if err != nil {
		return refuse("unavailable", "The source build service is not reachable on this computer.")
	}
	defer response.Body.Close()
	if maxResponseBytes <= 0 {
		maxResponseBytes = maxProducerResponseBytes
	}
	if response.ContentLength > maxResponseBytes {
		return refuse("failed_precondition", "The source build service returned more than the verified bounded stage.")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil || int64(len(data)) > maxResponseBytes {
		return refuse("unavailable", "The source build service did not answer.")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return producerRefusal(response.StatusCode, data)
	}
	if err := json.Unmarshal(data, answer); err != nil {
		return refuse("unavailable", "The source build service answered with something unexpected.")
	}
	return nil
}

type producerError struct {
	Error         string   `json:"error"`
	Code          string   `json:"code"`
	Prerequisites []string `json:"prerequisites"`
}

func producerRefusal(status int, data []byte) error {
	var said producerError
	_ = json.Unmarshal(data, &said)
	code := strings.TrimSpace(said.Code)
	switch code {
	case "unauthorized":
		return refuse("permission_denied", "A source build needs a person who can change this computer.")
	case "prerequisites_missing":
		return prerequisites(said.Prerequisites...)
	case "unsupported_location", "unsafe_source":
		return refuse("failed_precondition", firstNonEmpty(said.Error, "That repository cannot be used for a source build."))
	case "reference_changed":
		return refuse("aborted", "The repository changed while it was being pinned. Review the source again.")
	case "execution_review_required", "execution_review_mismatch":
		return refuse("failed_precondition", "Review the source again before building it.")
	case "signing_failed", "verification_failed":
		return refuse("failed_precondition", "The built package did not pass signing or verification. Nothing was installed.")
	case "invalid_request":
		return refuse("invalid_argument", firstNonEmpty(said.Error, "Check the source build details and try again."))
	case "acquisition_failed", "build_failed":
		return refuse("failed_precondition", firstNonEmpty(said.Error, "The source build did not finish. Nothing was installed."))
	}
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return refuse("permission_denied", "A source build needs a person who can change this computer.")
	case http.StatusBadRequest:
		return refuse("invalid_argument", "Check the source build details and try again.")
	case http.StatusPreconditionFailed:
		return prerequisites(said.Prerequisites...)
	case http.StatusConflict:
		return refuse("aborted", "The source changed before it could be built. Review it again.")
	}
	return refuse("unavailable", "The source build service did not finish. Nothing was installed.")
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
