package x402

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/vrooli/vrooli/scenarios/treasury/x402order"

	"treasury/internal/baseusdc"
	"treasury/internal/rail"
)

// One exact envelope only. net/http Header.Get would silently accept the
// first of two different receipts and ordinary JSON decoding the last field.
func paymentHeader(values []string) ([]byte, map[string]any, error) {
	if len(values) != 1 || len(values[0]) > base64.StdEncoding.EncodedLen(maxResponseBytes) {
		return nil, nil, errors.New("one bounded payment header is required")
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(values[0])
	if err != nil || len(raw) > maxResponseBytes || base64.StdEncoding.EncodeToString(raw) != values[0] {
		return nil, nil, errors.New("invalid payment header encoding")
	}
	fields, err := paymentObject(raw)
	if err != nil {
		return nil, nil, errors.New("ambiguous payment envelope")
	}
	return raw, fields, nil
}

func decodeSettleResponse(headers []string) (settleResponse, error) {
	_, fields, err := paymentHeader(headers)
	if err != nil {
		return settleResponse{}, err
	}
	return settlementFields(fields)
}

func settlementFields(fields map[string]any) (settleResponse, error) {
	var result settleResponse
	var success, present, network bool
	result.ErrorReason, _ = fields["errorReason"].(string)
	result.Success, success = fields["success"].(bool)
	result.Transaction, present = fields["transaction"].(string)
	result.Network, network = fields["network"].(string)
	if !success || !present || !network || result.Network == "" {
		return result, errors.New("incomplete settlement fields")
	}
	for name, target := range map[string]*string{"payer": &result.Payer, "errorReason": &result.ErrorReason, "amount": &result.Amount} {
		if raw, ok := fields[name]; ok {
			text, ok := raw.(string)
			if !ok || text == "" {
				return result, errors.New("invalid settlement field")
			}
			*target = text
		}
	}
	result.Transaction = strings.ToLower(result.Transaction)
	return result, nil
}

func (r settleResponse) complete(want requirement, payer string) bool {
	return r.Success && r.ErrorReason == "" && r.Network == want.Network &&
		strings.EqualFold(r.Payer, payer) && x402order.CanonicalTransactionHash(r.Transaction) &&
		(r.Amount == "" || r.Amount == want.Amount)
}

func (r settleResponse) refused(want requirement, payer string) bool {
	if r.Success || r.Transaction != "" || r.Network != want.Network || r.Payer != "" && !strings.EqualFold(r.Payer, payer) || r.Amount != "" {
		return false
	}
	switch r.ErrorReason {
	case "insufficient_funds", "invalid_payload", "invalid_network", "invalid_payment_requirements", "invalid_scheme", "unsupported_scheme",
		"invalid_x402_version", "invalid_transaction_state", "invalid_exact_evm_payload_signature", "invalid_exact_evm_payload_recipient_mismatch",
		"invalid_exact_evm_payload_authorization_valid_after", "invalid_exact_evm_payload_authorization_valid_before", "invalid_exact_evm_payload_authorization_value_mismatch":
		return true
	default:
		return false
	}
}

func uncertainPayment(payload string, receipt settleResponse, detail string) rail.Result {
	result := unknown(payload, detail)
	if x402order.CanonicalTransactionHash(receipt.Transaction) {
		result.BroadcastHash = receipt.Transaction
		result.Detail = "x402 broadcast requires independent receipt confirmation"
	} else if receipt.ErrorReason == settlementPending || receipt.Transaction != "" {
		result.Basis = rail.X402BroadcastUnresolved
		result.Detail = "a reported x402 broadcast has no usable transaction hash. Operator review required"
	}
	return result
}

func (a *Adapter) SetLocalBroadcastVerifier(verifier BroadcastVerifier) error {
	if !a.localFork || verifier == nil || !verifier.LocalOnly() {
		return errors.New("outbound fork receipts require numeric loopback")
	}
	a.broadcast = verifier
	return nil
}

// QueryOutcome verifies a known broadcast without redispatch. When a
// response was lost with no broadcast observation it may only replay the
// originally signed payload after revalidating its complete mandate.
func (a *Adapter) QueryOutcome(ctx context.Context, query rail.Query) (rail.Result, error) {
	credential, endpoint, err := parseCredential(query.Credential, query.Counterparty)
	if err != nil {
		return rail.Result{}, err
	}
	if !a.allowEndpoint(credential) {
		return rail.Result{}, errors.New("local-fork recovery requires local endpoints")
	}
	payload := query.ReceiptReference
	if payload == "" || paymentDigest(payload) != query.ExternalID {
		return rail.Result{}, fmt.Errorf("%w: exact signed payload and matching digest are required", ErrInvalid)
	}
	raw, _, err := paymentHeader([]string{payload})
	if err != nil {
		return rail.Result{}, err
	}
	var retained struct {
		Version  int             `json:"x402Version"`
		Resource *resourceInfo   `json:"resource"`
		Accepted json.RawMessage `json:"accepted"`
		Payload  struct {
			Authorization struct{ From, To, Value, Nonce string } `json:"authorization"`
		} `json:"payload"`
	}
	if json.Unmarshal(raw, &retained) != nil || retained.Version != 2 {
		return rail.Result{}, fmt.Errorf("%w: invalid retained x402 payload", ErrInvalid)
	}
	auth := retained.Payload.Authorization
	_, terms, _, err := selectRequirement(paymentRequired{Resource: retained.Resource, Accepts: []json.RawMessage{retained.Accepted}}, credential, endpoint, query.AmountMinor, query.Currency)
	if err != nil || !strings.EqualFold(auth.From, credential.Account) || !strings.EqualFold(auth.To, terms.PayTo) || auth.Value != terms.Amount ||
		len(auth.Nonce) != 66 || !strings.HasPrefix(auth.Nonce, "0x") {
		return rail.Result{}, fmt.Errorf("%w: retained payment no longer matches the exact endpoint, account or approved terms", ErrInvalid)
	}
	if _, err := hex.DecodeString(auth.Nonce[2:]); err != nil {
		return rail.Result{}, ErrInvalid
	}
	if query.BroadcastHash != "" {
		// Do not retry a paid resource when a broadcast is already known.
		// Only an explicitly isolated fork can supply fixture finality.
		u, _ := url.Parse(endpoint)
		proof := baseusdc.ExactAuthorization{Network: terms.Network, Asset: terms.Asset, TransactionHash: query.BroadcastHash, Payer: auth.From,
			PayTo: terms.PayTo, AtomicAmount: terms.Amount, Nonce: auth.Nonce}
		if a.broadcast == nil || !a.broadcast.LocalOnly() || !isLoopback(u.Hostname()) ||
			!x402order.CanonicalTransactionHash(query.BroadcastHash) || a.broadcast.VerifyExactAuthorization(ctx, proof) != nil {
			return uncertainPayment(payload, settleResponse{Transaction: query.BroadcastHash}, "pending x402 broadcast"), nil
		}
		return rail.Result{Outcome: rail.OutcomeSettled, ExternalID: query.BroadcastHash, ReceiptReference: query.ExternalID,
			BroadcastHash: query.BroadcastHash, Basis: "x402_fork_finalized_receipt", OccurredAt: a.now().UTC(), Detail: "finalized local fork proof matched exact retained authorization"}, nil
	}
	response, err := a.request(ctx, endpoint, payload, query.IdempotencyKey)
	if err != nil {
		return unknown(payload, "x402 recovery transport unavailable"), nil
	}
	defer response.Body.Close()
	receipt, err := decodeSettleResponse(response.Header.Values(paymentResponseHeader))
	if err != nil || response.StatusCode < 200 || response.StatusCode >= 300 || !receipt.complete(terms, auth.From) {
		// A refusal on replay cannot prove that the first dispatch failed.
		unknown := uncertainPayment(payload, receipt, "paid replay lacked a conclusive settlement receipt")
		if unknown.Basis != rail.X402BroadcastUnresolved {
			unknown.Basis = "x402_replay_inconclusive"
		}
		return unknown, nil
	}
	return rail.Result{Outcome: rail.OutcomeSettled, ExternalID: receipt.Transaction, ReceiptReference: query.ExternalID,
		Basis: a.confirmation(true), OccurredAt: a.now().UTC(), Detail: "exact signed payment replay returned a settlement receipt"}, nil
}

func confirmPaidResponse(response *http.Response, payload string, want requirement, payer string) (settleResponse, *rail.Result, error) {
	receipt, err := decodeSettleResponse(response.Header.Values(paymentResponseHeader))
	if err == nil && response.StatusCode >= 200 && response.StatusCode < 300 && receipt.complete(want, payer) {
		return receipt, nil, nil
	}
	if err == nil && response.StatusCode == http.StatusPaymentRequired && receipt.refused(want, payer) {
		res := failed("x402_payment_rejected", receipt.ErrorReason)
		return receipt, &res, nil
	}
	res := uncertainPayment(payload, receipt, "paid request lacked a conclusive, matching settlement receipt")
	if res.BroadcastHash != "" && receipt.ErrorReason == settlementPending {
		return receipt, &res, nil
	}
	return receipt, &res, fmt.Errorf("inconclusive x402 settlement response HTTP %d", response.StatusCode)
}

// Carry the negotiated identifier with the same protected signed payload on
// replay. Do not echo unhandled extensions as if Treasury implemented them.
func buyerExtensions(raw json.RawMessage, nonce [32]byte) (map[string]any, error) {
	selected := make(map[string]any)
	if len(raw) == 0 {
		return selected, nil
	}
	extensions, err := paymentObject(raw)
	if err != nil {
		return nil, errors.New("malformed payment extensions")
	}
	for name, value := range extensions {
		extension, ok := value.(map[string]any)
		if !ok {
			return nil, errors.New("malformed payment extension")
		}
		info, ok := extension["info"].(map[string]any)
		if !ok {
			return nil, errors.New("payment extension omitted its parameters")
		}
		required, known := info["required"].(bool)
		if _, present := info["required"]; present && !known {
			return nil, errors.New("ambiguous payment extension")
		}
		if name != "payment-identifier" {
			if required {
				return nil, errors.New("unsupported required payment extension")
			}
			continue
		}
		if _, exists := info["id"]; exists {
			return nil, errors.New("payment identifier must be buyer generated")
		}
		info["id"] = "pay_" + hex.EncodeToString(nonce[:])
		selected[name] = extension
	}
	return selected, nil
}
