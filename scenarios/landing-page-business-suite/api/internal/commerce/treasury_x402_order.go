package commerce

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vrooli/api-core/servicetoken"
	"github.com/vrooli/vrooli/scenarios/offer-desk/servicequote"
	"github.com/vrooli/vrooli/scenarios/treasury/x402order"
)

const (
	treasuryX402VerifyPath     = "/api/v1/x402/authorizations/verify"
	TreasuryX402OrderPrincipal = "landing-page-business-suite-treasury-x402-order"
	TreasuryX402OrderAudience  = "scenario-authenticator:treasury-x402-order"
	TreasuryX402AuthorizeScope = "treasury:x402-authorize"
	TreasuryX402SettleScope    = "treasury:x402-settle"
	TreasuryX402CancelScope    = "treasury:x402-cancel"
)

var errTreasuryRefusal = errors.New("Treasury returned a terminal refusal")
var errTreasuryCaptureDeclined = errors.New("Treasury confirmed the verified payment was not captured")

type TreasuryX402BroadcastPending struct{ Transaction string }

func (e *TreasuryX402BroadcastPending) Error() string {
	return ErrTreasuryX402SettlementPending.Error()
}
func (e *TreasuryX402BroadcastPending) Unwrap() error { return ErrTreasuryX402SettlementPending }

var ErrTreasuryX402Unavailable = errors.New("Treasury x402 did not confirm the request")

var ErrTreasuryX402SettlementPending = errors.New("Treasury x402 settlement is not yet conclusive")

type TreasuryX402VerifyRequest struct {
	AmountMinor      int64  `json:"amount_minor"`
	Currency         string `json:"currency"`
	PriceID          string `json:"price_id"`
	ResourceID       string `json:"resource_id"`
	OrderID          string `json:"order_id"`
	JobID            string `json:"job_id"`
	PaymentSignature string `json:"payment_signature"`
}

type TreasuryX402Authorization struct {
	AdmissionID string `json:"admission_id"`
	Status      string `json:"status"`
	Mode        string `json:"mode"`
	Payer       string `json:"payer"`
	Network     string `json:"network"`
	PriceID     string `json:"price_id"`
	ResourceID  string `json:"resource_id"`
	OrderID     string `json:"order_id"`
	JobID       string `json:"job_id"`
	Detail      string `json:"detail,omitempty"`
}

type TreasuryX402SettleRequest struct {
	AdmissionID string `json:"-"`
	PriceID     string `json:"-"`
	Payer       string `json:"-"`
	Network     string `json:"-"`
	ResourceID  string `json:"resource_id"`
	OrderID     string `json:"order_id"`
	JobID       string `json:"job_id"`
}

type TreasuryX402Settlement struct {
	AdmissionID string `json:"admission_id"`
	PriceID     string `json:"price_id"`
	Status      string `json:"status"`
	Payer       string `json:"payer"`
	Mode        string `json:"mode"`
	Transaction string `json:"transaction_id"`
	Network     string `json:"network"`
	JobID       string `json:"job_id"`
	ResourceID  string `json:"resource_id"`
	OrderID     string `json:"order_id"`
	PostingID   string `json:"posting_id,omitempty"`
	ReceiptID   string `json:"receipt_id,omitempty"`
	Detail      string `json:"detail,omitempty"`
}

type TreasuryX402CancelRequest struct {
	AdmissionID string `json:"-"`
	PriceID     string `json:"-"`
	Payer       string `json:"-"`
	Network     string `json:"-"`
	JobID       string `json:"job_id"`
	ResourceID  string `json:"resource_id"`
	OrderID     string `json:"order_id"`
}

type TreasuryX402Cancellation struct {
	AdmissionID string `json:"admission_id"`
	PriceID     string `json:"price_id"`
	Status      string `json:"status"`
	Payer       string `json:"payer"`
	Network     string `json:"network"`
	Mode        string `json:"mode"`
	JobID       string `json:"job_id"`
	ResourceID  string `json:"resource_id"`
	OrderID     string `json:"order_id"`
	Detail      string `json:"detail,omitempty"`
}

type TreasuryX402OrderClient interface {
	VerifyForResource(context.Context, TreasuryX402VerifyRequest) (TreasuryX402Authorization, error)
	SettleAuthorization(context.Context, TreasuryX402SettleRequest) (TreasuryX402Settlement, error)
	CancelAuthorization(context.Context, TreasuryX402CancelRequest) (TreasuryX402Cancellation, error)
}

// TreasuryX402ServiceOrderProvider adapts Treasury's deferred x402 flow to the
// LPBS job lifecycle: verify/authorize during Begin, then settle only after
// LPBS's delivery verifier passes. A failed verification never calls settle.
type TreasuryX402ServiceOrderProvider struct {
	production bool
	client     TreasuryX402OrderClient
}

func NewTreasuryX402ServiceOrderProvider(client TreasuryX402OrderClient) (*TreasuryX402ServiceOrderProvider, error) {
	if client == nil {
		return nil, errors.New("Treasury x402 order client is required")
	}
	return &TreasuryX402ServiceOrderProvider{client: client}, nil
}

func (p *TreasuryX402ServiceOrderProvider) Authorize(ctx context.Context, request ServiceOrderAuthorizationRequest) (ServiceOrderAuthorizationReceipt, error) {
	if !x402Door(request.Door) {
		return ServiceOrderAuthorizationReceipt{}, errors.New("Treasury order provider requires an x402 door")
	}
	result, err := p.client.VerifyForResource(ctx, TreasuryX402VerifyRequest{
		PriceID: request.PriceID, ResourceID: request.ResourceID, OrderID: request.OrderID,
		JobID: request.JobID, PaymentSignature: request.PaymentSignature, AmountMinor: request.AmountMinor, Currency: request.Currency,
	})
	if err != nil {
		return ServiceOrderAuthorizationReceipt{}, err
	}
	if result.Status == "declined" && result.Mode == x402order.Mode(p.production) && result.AdmissionID == "" && result.Payer == "" &&
		result.PriceID == request.PriceID && result.ResourceID == request.ResourceID && result.OrderID == request.OrderID && result.JobID == request.JobID {
		id := "treasury-x402-declined:" + result.OrderID
		return ServiceOrderAuthorizationReceipt{EventID: id, AuthorizationID: id, Sandbox: !p.production}, nil
	}
	if result.Status != "authorized" || result.Mode != x402order.Mode(p.production) || result.AdmissionID == "" || result.Payer == "" || result.Network == "" || result.PriceID != request.PriceID || result.ResourceID != request.ResourceID || result.OrderID != request.OrderID || result.JobID != request.JobID {
		return ServiceOrderAuthorizationReceipt{}, errors.New("Treasury did not confirm the matching order authorization")
	}
	return ServiceOrderAuthorizationReceipt{
		EventID:         "treasury-x402-authorization:" + result.AdmissionID,
		AuthorizationID: result.AdmissionID, Payer: result.Payer, Network: result.Network, Sandbox: !p.production, Approved: true,
	}, nil
}

func (p *TreasuryX402ServiceOrderProvider) Capture(ctx context.Context, request ServiceOrderCaptureRequest) (ServiceOrderCaptureReceipt, error) {
	return p.boundTreasuryCapture(ctx, request, p.client.SettleAuthorization)
}

// ObserveCapture has no fallback to settlement on servers without the
// observation contract. A damaged report must never cause a new dispatch.
func (p *TreasuryX402ServiceOrderProvider) ObserveCapture(ctx context.Context, request ServiceOrderCaptureRequest) (ServiceOrderCaptureReceipt, error) {
	reader, ok := p.client.(interface {
		ObserveAuthorization(context.Context, TreasuryX402SettleRequest) (TreasuryX402Settlement, error)
	})
	if !ok {
		return ServiceOrderCaptureReceipt{}, ErrTreasuryX402Unavailable
	}
	return p.boundTreasuryCapture(ctx, request, reader.ObserveAuthorization)
}

func (p *TreasuryX402ServiceOrderProvider) boundTreasuryCapture(ctx context.Context, request ServiceOrderCaptureRequest,
	call func(context.Context, TreasuryX402SettleRequest) (TreasuryX402Settlement, error),
) (ServiceOrderCaptureReceipt, error) {
	if !x402Door(request.Door) {
		return ServiceOrderCaptureReceipt{}, errors.New("Treasury order provider requires an x402 door")
	}
	result, err := call(ctx, TreasuryX402SettleRequest{
		AdmissionID: request.AuthorizationID, PriceID: request.PriceID, Payer: request.Payer, Network: request.Network, ResourceID: serviceOrderResourceIDFromRequest(request),
		OrderID: request.OrderID, JobID: request.JobID,
	})
	if err != nil {
		return ServiceOrderCaptureReceipt{}, err
	}
	if result.Status != "settled" || result.Mode != x402order.Mode(p.production) || result.AdmissionID != request.AuthorizationID || result.PriceID != request.PriceID || result.Payer != request.Payer || result.Network != request.Network || result.JobID != request.JobID || result.ResourceID != serviceOrderResourceIDFromRequest(request) || result.OrderID != request.OrderID || !x402order.CanonicalTransactionHash(result.Transaction) {
		return ServiceOrderCaptureReceipt{}, errors.New("Treasury settlement did not confirm the matching order authorization and price")
	}
	return ServiceOrderCaptureReceipt{
		EventID:   "treasury-x402-settlement:" + result.Transaction,
		CaptureID: result.Transaction, TreasuryExternalID: "treasury-x402-inflow:" + result.Transaction,
		Sandbox: !p.production, Captured: true,
	}, nil
}

func (p *TreasuryX402ServiceOrderProvider) Void(ctx context.Context, request ServiceOrderVoidRequest) (ServiceOrderVoidReceipt, error) {
	if !x402Door(request.Door) {
		return ServiceOrderVoidReceipt{}, errors.New("Treasury order provider requires an x402 door")
	}
	cancelled, err := p.client.CancelAuthorization(ctx, TreasuryX402CancelRequest{
		AdmissionID: request.AuthorizationID, PriceID: request.PriceID, Payer: request.Payer, Network: request.Network, JobID: request.JobID,
		ResourceID: request.ResourceID, OrderID: request.OrderID,
	})
	if err != nil {
		return ServiceOrderVoidReceipt{}, err
	}
	if cancelled.AdmissionID != request.AuthorizationID || cancelled.Status != "cancelled" || cancelled.Mode != x402order.Mode(p.production) || cancelled.PriceID != request.PriceID || cancelled.Payer != request.Payer || cancelled.Network != request.Network || cancelled.JobID != request.JobID || cancelled.ResourceID != request.ResourceID || cancelled.OrderID != request.OrderID {
		return ServiceOrderVoidReceipt{}, errors.New("Treasury did not confirm cancellation of the matching order authorization")
	}
	return ServiceOrderVoidReceipt{
		EventID: "treasury-x402-cancelled-authorization:" + request.AuthorizationID,
		VoidID:  "cancelled:" + request.AuthorizationID, Sandbox: !p.production, Voided: true,
	}, nil
}

func serviceOrderResourceIDFromRequest(request ServiceOrderCaptureRequest) string {
	// Resource identity is derived from the same immutable offer snapshot that
	// created the order; it is not caller-controlled on the capture retry.
	return request.ResourceID
}

// NewTreasuryX402OrderTokens exchanges one separately scoped order principal.
// The receipt-reader principal is intentionally independent and read-only.
func NewTreasuryX402OrderTokens(credentials servicetoken.CredentialSource, authenticatorURL string, client *http.Client, options ...servicetoken.Option) *servicetoken.Tokens {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	} else {
		clone := *client
		client = &clone
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	exchange := servicetoken.AuthenticatorExchanger(client, func(context.Context) (string, error) {
		if strings.TrimSpace(authenticatorURL) == "" {
			return "", errors.New("scenario-authenticator URL is unavailable")
		}
		return strings.TrimRight(strings.TrimSpace(authenticatorURL), "/"), nil
	})
	base := []servicetoken.Option{servicetoken.WithExchanger(exchange)}
	base = append(base, options...)
	return servicetoken.New(servicetoken.Config{
		Name:       "LPBS Treasury x402 order client",
		Credential: credentials,
		Expect: servicetoken.ExpectIdentity(TreasuryX402OrderPrincipal, TreasuryX402OrderAudience,
			TreasuryX402AuthorizeScope, TreasuryX402SettleScope, TreasuryX402CancelScope),
		IssueHint: "the operator configures and issues the LPBS Treasury x402 order principal",
	}, base...)
}

type TreasuryX402HTTPClient struct {
	resource string
	baseURL  string
	client   *http.Client
	tokens   TreasuryX402ReceiptTokenSource
}

func NewTreasuryX402HTTPClient(baseURL string, tokens TreasuryX402ReceiptTokenSource, client *http.Client) (*TreasuryX402HTTPClient, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Path != "" && parsed.Path != "/") {
		return nil, errors.New("Treasury x402 order client requires an origin URL")
	}
	if parsed.Scheme != "http" || !isLoopbackHost(parsed.Hostname()) {
		return nil, errors.New("Treasury x402 order client requires loopback HTTP")
	}
	if tokens == nil {
		return nil, errors.New("Treasury x402 order client requires a service token source")
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	} else {
		clone := *client
		client = &clone
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &TreasuryX402HTTPClient{baseURL: strings.TrimRight(parsed.String(), "/"), client: client, tokens: tokens}, nil
}

type ServiceOrderPaymentRequired struct{ Header string }

func (*ServiceOrderPaymentRequired) Error() string { return "payment signature required" }

func (c *TreasuryX402HTTPClient) PaymentRequired(ctx context.Context, q servicequote.Quote) (string, error) {
	request := TreasuryX402VerifyRequest{PriceID: q.X402PriceID, ResourceID: q.ResourceID(), AmountMinor: q.AmountMinor, Currency: q.Currency}
	err := c.post(ctx, treasuryX402VerifyPath, request, nil)
	var challenge *ServiceOrderPaymentRequired
	if !errors.As(err, &challenge) {
		if err != nil {
			return "", err
		}
		return "", errors.New("Treasury did not return a challenge for the exact staged price")
	}
	return challenge.Header, nil
}

func (c *TreasuryX402HTTPClient) VerifyForResource(ctx context.Context, input TreasuryX402VerifyRequest) (TreasuryX402Authorization, error) {
	if input.AmountMinor <= 0 || input.Currency != "USD" || strings.TrimSpace(input.PriceID) == "" || strings.TrimSpace(input.ResourceID) == "" || strings.TrimSpace(input.OrderID) == "" || strings.TrimSpace(input.JobID) == "" || strings.TrimSpace(input.PaymentSignature) == "" {
		return TreasuryX402Authorization{}, errors.New("Treasury x402 verification requires offer price, resource, order, job and payment signature")
	}
	var response TreasuryX402Authorization
	if err := c.post(ctx, treasuryX402VerifyPath, input, &response); err != nil {
		if errors.Is(err, errTreasuryRefusal) && response.Status == "declined" && response.Mode == x402order.Mode(c.resource != "") &&
			response.AdmissionID == "" && response.Payer == "" && response.Network == "" && response.PriceID == input.PriceID &&
			response.ResourceID == input.ResourceID && response.OrderID == input.OrderID && response.JobID == input.JobID {
			return response, nil
		}
		return TreasuryX402Authorization{}, fmt.Errorf("Treasury x402 verify-for-resource: %w", err)
	}
	if response.Status != "authorized" || response.Mode != x402order.Mode(c.resource != "") || response.AdmissionID == "" || response.Payer == "" || response.Network == "" || response.PriceID != input.PriceID || response.ResourceID != input.ResourceID || response.OrderID != input.OrderID || response.JobID != input.JobID {
		return TreasuryX402Authorization{}, errors.New("Treasury returned an incomplete or differently bound x402 authorization")
	}
	return response, nil
}

func (c *TreasuryX402HTTPClient) SettleAuthorization(ctx context.Context, input TreasuryX402SettleRequest) (TreasuryX402Settlement, error) {
	return c.readSettlement(ctx, input, "/settle")
}

func (c *TreasuryX402HTTPClient) ObserveAuthorization(ctx context.Context, input TreasuryX402SettleRequest) (TreasuryX402Settlement, error) {
	return c.readSettlement(ctx, input, "/status")
}

func (c *TreasuryX402HTTPClient) readSettlement(ctx context.Context, input TreasuryX402SettleRequest, operation string) (TreasuryX402Settlement, error) {
	if strings.TrimSpace(input.AdmissionID) == "" || strings.TrimSpace(input.PriceID) == "" || strings.TrimSpace(input.Payer) == "" || strings.TrimSpace(input.Network) == "" || strings.TrimSpace(input.ResourceID) == "" || strings.TrimSpace(input.OrderID) == "" || strings.TrimSpace(input.JobID) == "" {
		return TreasuryX402Settlement{}, errors.New("Treasury x402 settlement requires admission, price, payer, network, resource, order and job identities")
	}
	path := "/api/v1/x402/authorizations/" + url.PathEscape(input.AdmissionID) + operation
	var response TreasuryX402Settlement
	replyErr := c.post(ctx, path, input, &response)
	if replyErr != nil && !errors.Is(replyErr, errTreasuryRefusal) {
		return TreasuryX402Settlement{}, fmt.Errorf("Treasury x402 settle-authorization: %w", replyErr)
	}
	if response.AdmissionID != input.AdmissionID || response.PriceID != input.PriceID || response.Payer != input.Payer || response.Network != input.Network || response.JobID != input.JobID || response.ResourceID != input.ResourceID || response.OrderID != input.OrderID {
		return TreasuryX402Settlement{}, errors.New("Treasury settlement response is bound to another admission, job, resource or order")
	}
	if response.Mode != x402order.Mode(c.resource != "") {
		return TreasuryX402Settlement{}, errors.New("Treasury did not confirm the selected settlement mode")
	}
	if replyErr != nil || operation == "/status" && response.Status == "failed" {
		if response.Status == "failed" && response.Transaction == "" && response.PostingID == "" && response.ReceiptID == "" && response.Network == x402order.Network {
			return response, errTreasuryCaptureDeclined
		}
		return response, ErrTreasuryX402SettlementPending
	}
	switch response.Status {
	case "settled":
		if !x402order.CanonicalTransactionHash(response.Transaction) {
			return response, ErrTreasuryX402SettlementPending
		}
		return response, nil
	case "authorized", "unknown", "in_progress", "calling", "settling", "recovering":
		if response.Detail == "settlement_pending" && response.Network == x402order.Network && x402order.CanonicalTransactionHash(response.Transaction) {
			return response, &TreasuryX402BroadcastPending{Transaction: response.Transaction}
		}
		return response, ErrTreasuryX402SettlementPending
	default:
		return response, fmt.Errorf("Treasury x402 settlement ended in non-success status %q", response.Status)
	}
}

func (c *TreasuryX402HTTPClient) CancelAuthorization(ctx context.Context, input TreasuryX402CancelRequest) (TreasuryX402Cancellation, error) {
	if strings.TrimSpace(input.AdmissionID) == "" || strings.TrimSpace(input.PriceID) == "" || strings.TrimSpace(input.Payer) == "" || strings.TrimSpace(input.Network) == "" || strings.TrimSpace(input.ResourceID) == "" || strings.TrimSpace(input.OrderID) == "" || strings.TrimSpace(input.JobID) == "" {
		return TreasuryX402Cancellation{}, errors.New("Treasury x402 cancellation requires admission, price, payer, network, resource, order and job identities")
	}
	path := "/api/v1/x402/authorizations/" + url.PathEscape(input.AdmissionID) + "/cancel"
	var response TreasuryX402Cancellation
	if err := c.post(ctx, path, input, &response); err != nil {
		return TreasuryX402Cancellation{}, fmt.Errorf("Treasury x402 cancel-authorization: %w", err)
	}
	if response.AdmissionID != input.AdmissionID || response.PriceID != input.PriceID || response.Payer != input.Payer || response.Network != input.Network || response.JobID != input.JobID || response.ResourceID != input.ResourceID || response.OrderID != input.OrderID {
		return TreasuryX402Cancellation{}, errors.New("Treasury cancellation response is bound to another admission, job, resource or order")
	}
	if response.Status != "cancelled" || response.Mode != x402order.Mode(c.resource != "") {
		return TreasuryX402Cancellation{}, errors.New("Treasury did not confirm cancellation of a order authorization")
	}
	return response, nil
}

func (c *TreasuryX402HTTPClient) post(ctx context.Context, path string, input any, output any) error {
	if c == nil || c.client == nil || c.tokens == nil {
		return errors.New("Treasury x402 order client is unavailable")
	}
	token, err := c.tokens.Token(ctx)
	if err != nil {
		return ErrTreasuryX402Unavailable
	}
	if strings.TrimSpace(token) == "" {
		return errors.New("Treasury x402 order service token is empty")
	}
	body, err := json.Marshal(input)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set(x402order.ModeHeader, x402order.Mode(c.resource != ""))
	request.Header.Set("Accept", "application/json")
	response, err := c.client.Do(request)
	if err != nil {
		return ErrTreasuryX402Unavailable
	}
	defer response.Body.Close()
	if response.StatusCode >= 500 || response.StatusCode == http.StatusTooManyRequests || response.StatusCode == http.StatusRequestTimeout {
		return ErrTreasuryX402Unavailable
	}
	if output == nil && response.StatusCode == http.StatusPaymentRequired {
		headers := response.Header.Values("Payment-Required")
		if len(headers) != 1 || len(headers[0]) > 64<<10 {
			return errors.New("invalid Treasury challenge header")
		}
		terms, ok := input.(TreasuryX402VerifyRequest)
		if !ok {
			return errors.New("missing Treasury quote terms")
		}
		if c.resource != "" {
			err = x402order.ValidateHostedChallenge(headers[0], terms.AmountMinor, terms.Currency, c.resource)
		} else {
			err = x402order.ValidateChallenge(headers[0], terms.AmountMinor, terms.Currency)
		}
		if err != nil {
			return err
		}
		return &ServiceOrderPaymentRequired{Header: headers[0]}
	}
	if output == nil || response.StatusCode != http.StatusPaymentRequired && response.StatusCode != http.StatusOK && response.StatusCode != http.StatusAccepted {
		return fmt.Errorf("Treasury x402 order endpoint returned HTTP %d", response.StatusCode)
	}
	if err := readTreasuryReceipt(response.Body, output); err != nil {
		return err
	}
	if response.StatusCode == http.StatusPaymentRequired {
		return errTreasuryRefusal
	}
	if response.StatusCode == http.StatusAccepted {
		// A queued operation must not release a hold, capture a payment or
		// authorize work, even if the body incorrectly asserts success.
		pending, ok := output.(*TreasuryX402Settlement)
		if !ok {
			return ErrTreasuryX402Unavailable
		}
		switch pending.Status {
		case "unknown", "in_progress", "calling", "settling", "recovering":
		default:
			return ErrTreasuryX402SettlementPending
		}
	}
	return nil
}

// Treasury receipts are flat, lowercase JSON objects. Never let duplicate
// fields, ambiguous aliases or a valid prefix authorize a financial transition.
func readTreasuryReceipt(source io.Reader, output any) error {
	const limit = 64 << 10
	raw, err := io.ReadAll(io.LimitReader(source, limit+1))
	if err != nil || len(raw) > limit || !utf8.Valid(raw) {
		return ErrTreasuryX402Unavailable
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if token, err := d.Token(); err != nil || token != json.Delim('{') {
		return ErrTreasuryX402Unavailable
	}
	seen := map[string]bool{}
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok || name == "" || strings.ToLower(name) != name || seen[name] {
			return ErrTreasuryX402Unavailable
		}
		seen[name] = true
		var value json.RawMessage
		if d.Decode(&value) != nil || bytes.Equal(value, []byte("null")) {
			return ErrTreasuryX402Unavailable
		}
	}
	if token, err := d.Token(); err != nil || token != json.Delim('}') || d.Decode(new(any)) != io.EOF {
		return ErrTreasuryX402Unavailable
	}
	d = json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(output) != nil {
		return ErrTreasuryX402Unavailable
	}
	return nil
}
