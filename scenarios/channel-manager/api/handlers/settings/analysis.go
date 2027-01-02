package settings

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"time"

	"channel-manager/internal/operator"
	"github.com/google/uuid"

	"github.com/vrooli/api-core/localhttp"
)

const analysisPath = "/api/v1/studio/analysis"
const grantsPath = "/api/v1/ai/privacy-consent"

type deviceReview struct {
	base   string
	client *http.Client
}

func newDeviceReview() deviceReview {
	return deviceReview{base: localhttp.BaseURL, client: &http.Client{Transport: localhttp.NewScenarioTransport("device-control", false), Timeout: 31 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

type reviewQuery struct {
	Execution string `json:"execution_id"`
	Issue     string `json:"issue"`
	Locale    string `json:"locale"`
}
type selection struct {
	reviewQuery
	Fingerprint string `json:"fingerprint"`
	Source      string `json:"source"`
	Max         int64  `json:"max_cost_micros"`
	Payer       string `json:"expected_payer,omitempty"`
	Issuer      string `json:"expected_issuer,omitempty"`
}
type reviewRequest struct {
	selection
	Action    string `json:"action"`
	Operation string `json:"operation_id"`
	Approved  bool   `json:"approved"`
}
type preview struct {
	Fingerprint string `json:"fingerprint"`
	Facts       struct {
		Action  string `json:"action"`
		Issue   string `json:"issue"`
		Step    int    `json:"step"`
		Steps   int    `json:"steps"`
		Elapsed int64  `json:"elapsed_ms"`
		Locale  string `json:"locale"`
	} `json:"facts"`
	Tokens  int `json:"output_tokens"`
	Sources []struct {
		Source string `json:"source"`
		Max    int64  `json:"max_cost_micros"`
	} `json:"sources"`
}
type finding struct {
	ConsentWarning bool     `json:"consent_warning,omitempty"`
	Operation      string   `json:"operation_id"`
	Hypothesis     string   `json:"hypothesis"`
	Checks         []string `json:"checks"`
	Model          string   `json:"model"`
	Source         string   `json:"source"`
	Cost           *int64   `json:"cost_micros"`
	Credits        *int64   `json:"credits_charged"`
}

func (d deviceReview) call(ctx context.Context, method, path string, input, output any, headers http.Header) int {
	body, err := json.Marshal(input)
	if err != nil {
		return 0
	}
	if input == nil {
		body = nil
	}
	req, err := http.NewRequestWithContext(ctx, method, d.base+path, bytes.NewReader(body))
	if err != nil {
		return 0
	}
	if headers != nil {
		req.Header = headers.Clone()
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := d.client.Do(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	if output != nil && resp.StatusCode >= 200 && resp.StatusCode < 300 && !read(resp.Body, output) {
		return 0
	}
	return resp.StatusCode
}

func validUUID(id string) bool {
	v, err := uuid.Parse(id)
	return err == nil && v != uuid.Nil && v.String() == id
}

func (h *handler) analysis(w http.ResponseWriter, r *http.Request) {
	if !operator.Verified(r.Context()) {
		fail(w, 403, "Open Channel Manager as the verified operator to review a run.")
		return
	}
	h.review.serve(w, r, h.billing)
}

var digestPattern = regexp.MustCompile("^[a-f0-9]{64}$")

func (d deviceReview) serve(w http.ResponseWriter, r *http.Request, b *billing) {
	var in reviewRequest
	if !read(http.MaxBytesReader(w, r.Body, 4096), &in) || !validUUID(in.Execution) || in.Locale != "en" || !slices.Contains([]string{"preview", "run", "receipt"}, in.Action) {
		fail(w, 400, "Choose a failed Device Control execution and issue.")
		return
	}
	ctx := r.Context()
	if in.Action != "receipt" && !d.reviewQuote(w, ctx, in) {
		return
	}
	if !validUUID(in.Operation) || !digestPattern.MatchString(in.Fingerprint) {
		fail(w, 400, "A reviewed operation ID is required.")
		return
	}
	d.submitReview(w, ctx, in, b)
}

func (d deviceReview) reviewQuote(w http.ResponseWriter, ctx context.Context, in reviewRequest) bool {
	var quote preview
	if d.call(ctx, "POST", analysisPath+"/preview", in.reviewQuery, &quote, nil) != 200 || quote.Facts.Issue != in.Issue || quote.Facts.Locale != in.Locale || !digestPattern.MatchString(quote.Fingerprint) {
		fail(w, 409, "No matching failed execution. Check the ID and Device Control access.")
		return false
	}
	if in.Action == "preview" {
		send(w, quote)
		return false
	}
	if !quote.approvedBy(in) {
		fail(w, 409, "Review the current facts and maximum cost before approving.")
		return false
	}
	return true
}

func (quote preview) approvedBy(in reviewRequest) bool {
	if in.Fingerprint != quote.Fingerprint || !in.Approved {
		return false
	}
	for _, route := range quote.Sources {
		if route.Source == in.Source && route.Max == in.Max {
			return true
		}
	}
	return false
}

func (d deviceReview) submitReview(w http.ResponseWriter, ctx context.Context, in reviewRequest, b *billing) {
	headers := http.Header{}
	headers.Set("Idempotency-Key", in.Operation)
	var revoke func() bool
	path := analysisPath
	in.Issuer = ""
	switch in.Source {
	case "local":
		if in.Action == "receipt" || in.Max != 0 || in.Payer != "" {
			fail(w, 400, "Choose a local review without a payer.")
			return
		}
	case "vrooli-credits":
		if !validPayer(in, b) {
			fail(w, 403, "Choose a verified billing account.")
			return
		}
		in.Issuer = b.session.LPBSBaseURL
		if in.Action == "receipt" {
			path += "/receipt"
			break
		}
		revoke = d.authorizeReview(w, ctx, in, headers)
		if revoke == nil {
			return
		}
	default:
		fail(w, 400, "Choose a supported model source.")
		return
	}
	d.completeReview(w, ctx, in, path, headers, revoke)
}

func validPayer(in reviewRequest, b *billing) bool {
	return b != nil && in.Payer != "" && in.Max > 0
}

func (d deviceReview) creditAccess(ctx context.Context) bool {
	var account struct {
		Credit  bool   `json:"credit_access"`
		Consent bool   `json:"consent_available"`
		Status  string `json:"status"`
	}
	return d.call(ctx, "GET", "/api/v1/studio/account", nil, &account, nil) == 200 && account.Credit && account.Consent && account.Status == "connected"
}

func (d deviceReview) authorizeReview(w http.ResponseWriter, ctx context.Context, in reviewRequest, headers http.Header) func() bool {
	if !d.creditAccess(ctx) {
		fail(w, 403, "Device Control could not confirm credit access and consent for this computer.")
		return nil
	}
	// The operator explicitly approves one request. Never store the consent
	// receipt. Withdraw it after this attempt, including uncertain outcomes.
	var grant struct {
		Grant struct {
			ID     string `json:"id"`
			Source string `json:"source"`
		} `json:"grant"`
		Receipt string `json:"receipt"`
	}
	if d.call(ctx, "POST", grantsPath, map[string]any{"source": in.Source, "lifetime_days": 1, "expected_payer": in.Payer, "expected_issuer": in.Issuer}, &grant, nil) != 201 || !receiptID.MatchString(grant.Grant.ID) || grant.Grant.Source != in.Source || grant.Receipt == "" {
		fail(w, 403, "Could not authorize one Device Control review.")
		return nil
	}
	headers.Set("X-Vrooli-AI-Consent-Source", in.Source)
	headers.Set("X-Vrooli-AI-Consent-Grant", grant.Receipt)
	headers.Set("X-Vrooli-AI-Max-Cost-Micros", strconv.FormatInt(in.Max, 10))
	return func() bool {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
		defer cancel()
		if d.call(cleanup, "DELETE", grantsPath+"/"+grant.Grant.ID, nil, nil, nil) != 204 {
			// Revocation is a separate owner operation. Never retry the inference.
			log.Print("Device Control consent withdrawal could not be confirmed. Review grants in Device Control.")
			return false
		}
		return true
	}
}

func (d deviceReview) completeReview(w http.ResponseWriter, ctx context.Context, in reviewRequest, path string, headers http.Header, revoke func() bool) {
	var result finding
	status := d.call(ctx, "POST", path, in.selection, &result, headers)
	warning := ""
	if revoke != nil && !revoke() {
		result.ConsentWarning = true
		warning = " Check consent in Device Control. Withdrawal was not confirmed."
	}
	if status == 403 || status == 409 || status == 400 {
		fail(w, status, "Device Control refused this account or the reviewed facts changed. Check the original operation before retrying."+warning)
		return
	}
	if status != 200 || !result.matches(in) {
		fail(w, 502, "Outcome unknown. Check this operation’s receipt before starting another request."+warning)
		return
	}
	send(w, result)
}

func (result finding) matches(in reviewRequest) bool {
	if result.Operation != in.Operation || result.Source != in.Source || result.Hypothesis == "" || len(result.Checks) == 0 {
		return false
	}
	if result.Cost != nil && (*result.Cost < 0 || *result.Cost > in.Max) {
		return false
	}
	return result.Credits == nil || *result.Credits >= 0
}
