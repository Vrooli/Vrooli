package x402

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/vrooli/vrooli/scenarios/treasury/x402order"
	"io"
	"net/http"
	"net/url"
	"strings"
)

type HTTPFacilitator struct {
	client *http.Client
	base   *url.URL
}

func (f *HTTPFacilitator) LocalOnly() bool { return f != nil && isLoopback(f.base.Hostname()) }

func NewHTTPFacilitator(baseURL string, client *http.Client) (*HTTPFacilitator, error) {
	base, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || base.Hostname() == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return nil, fmt.Errorf("%w: facilitator URL must be absolute and contain no credentials, query, or fragment", ErrInvalid)
	}
	if base.Scheme != "https" && !(base.Scheme == "http" && isLoopback(base.Hostname())) {
		return nil, fmt.Errorf("%w: facilitator URL must use HTTPS except on loopback", ErrInvalid)
	}
	if client == nil {
		return nil, fmt.Errorf("%w: HTTP client is required", ErrInvalid)
	}
	return &HTTPFacilitator{client: noRedirectClient(client), base: base}, nil
}

// Require a facilitator that advertises the exact v2 network before the
// operator can declare an approved service price. No buyer input is sent.
func (f *HTTPFacilitator) supportsServiceOrders(ctx context.Context) error {
	endpoint := *f.base
	endpoint.Path = strings.TrimRight(endpoint.Path, "/") + "/supported"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return err
	}
	res, err := f.client.Do(request)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var supported struct {
		Kinds []struct {
			Version         int `json:"x402Version"`
			Scheme, Network string
		} `json:"kinds"`
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 65537))
	if err == nil && res.StatusCode == http.StatusOK && len(body) <= 65536 && json.Unmarshal(body, &supported) == nil {
		for _, k := range supported.Kinds {
			if k.Version == 2 && k.Scheme == "exact" && k.Network == x402order.Network {
				return nil
			}
		}
	}
	return fmt.Errorf("%w: facilitator does not advertise exact v2 Base", ErrInvalid)
}

func (f *HTTPFacilitator) Verify(ctx context.Context, payload, requirements json.RawMessage) (VerifyResult, error) {
	response, status, err := f.call(ctx, "verify", payload, requirements)
	if err != nil {
		return VerifyResult{}, err
	}
	if status < 200 || status >= 300 {
		return VerifyResult{}, fmt.Errorf("facilitator verify returned HTTP %d", status)
	}
	fields, valid, err := facilitatorFields(response, "isValid")
	if err != nil {
		return VerifyResult{}, err
	}
	payer, _ := fields["payer"].(string)
	reason, _ := fields["invalidReason"].(string)
	if valid && (payer == "" || fields["invalidReason"] != nil) {
		return VerifyResult{}, errors.New("facilitator verification contradicted its payer or rejection")
	}
	return VerifyResult{Valid: valid, Payer: payer, Reason: reason}, nil
}

func (f *HTTPFacilitator) Settle(ctx context.Context, payload, requirements json.RawMessage) (SettleResult, error) {
	response, status, err := f.call(ctx, "settle", payload, requirements)
	if err != nil {
		return SettleResult{}, err
	}
	fields, err := paymentObject(response)
	if err != nil {
		return SettleResult{}, errors.New("ambiguous facilitator response")
	}
	receipt, parseErr := settlementFields(fields)
	var want requirement
	if err := json.Unmarshal(requirements, &want); err != nil {
		return SettleResult{}, err
	}
	result := SettleResult{Payer: receipt.Payer, Transaction: receipt.Transaction, Network: receipt.Network}
	ok := status >= 200 && status < 300
	switch {
	case parseErr == nil && ok && receipt.Success && receipt.ErrorReason == "" &&
		receipt.Transaction != "" && (receipt.Amount == "" || receipt.Amount == want.Amount):
		result.Success = true
	case receipt.Transaction != "" || fields["errorReason"] == settlementPending:
		// Even a non-2xx or contradictory response can identify a
		// broadcast. Keep the hold and independently prove the exact tx.
		result.Reason = settlementPending
	case parseErr == nil && (ok || status == http.StatusPaymentRequired) && receipt.refused(want, receipt.Payer):
		result.Reason = receipt.ErrorReason
	default:
		return SettleResult{}, fmt.Errorf("facilitator settle returned no conclusive outcome (HTTP %d)", status)
	}
	return result, nil
}

func (f *HTTPFacilitator) call(ctx context.Context, operation string, payload, requirements json.RawMessage) ([]byte, int, error) {
	if !json.Valid(payload) || !json.Valid(requirements) {
		return nil, 0, errors.New("invalid facilitator request JSON")
	}
	body, err := json.Marshal(map[string]any{"x402Version": 2, "paymentPayload": payload, "paymentRequirements": requirements})
	if err != nil {
		return nil, 0, err
	}
	endpoint := *f.base
	endpoint.Path = strings.TrimRight(endpoint.Path, "/") + "/" + operation
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := f.client.Do(request)
	if err != nil {
		return nil, 0, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		return nil, 0, err
	}
	if len(data) > maxResponseBytes {
		return nil, 0, errors.New("facilitator response exceeds limit")
	}
	return data, response.StatusCode, nil
}
