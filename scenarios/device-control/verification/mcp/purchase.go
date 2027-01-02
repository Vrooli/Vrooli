package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
	"github.com/vrooli/vrooli/scenarios/treasury/x402order"
)

const paidMode = "production"

var errWalletRequired = errors.New("the host wallet must authorize this exact x402 check before checkout can proceed")

// One host plan binds exactly one buyer, seller and input across processes.
// Neither a tool argument nor service discovery can replace these values.
type purchase struct {
	Origin                 string         `json:"origin"`
	Amount                 int64          `json:"amount_minor"`
	PayTo                  string         `json:"pay_to"`
	Payer                  string         `json:"payer"`
	Key                    string         `json:"idempotency_key"`
	Input                  contract.Input `json:"job_input"`
	wallet, marker, digest string
}

func readPlan(path, wallet string, cap int64) (*purchase, error) {
	invalid := errors.New("use an owner-only x402 plan with a single HTTPS check, seller, payer, recipient and exact price within the positive host budget")
	if !filepath.IsAbs(path) || (wallet != "" && (!filepath.IsAbs(wallet) || wallet == path || wallet == path+".buyer" || wallet == path+".submitted")) || cap <= 0 {
		return nil, invalid
	}
	raw, err := readBounded(path, contract.MaxInputBytes+maxControlBytes, true)
	var p purchase
	if err != nil || exactJSON(raw, &p) != nil || !x402order.HostedResource(p.Origin+orderPath) ||
		p.Amount <= 0 || p.Amount > cap || !evmAddress(p.PayTo) || !evmAddress(p.Payer) || strings.EqualFold(p.PayTo, p.Payer) ||
		!contract.ValidKey(p.Key) || p.Input.Validate() != nil || p.Input.Fixture() {
		return nil, invalid
	}
	p.digest = contract.Digest(raw)
	p.wallet, p.marker = wallet, path+".submitted"
	return &p, nil
}

func (a *adapter) bindPurchase(p *purchase, path string, cap int64) error {
	if !a.remote || a.imported != nil || a.client == nil || p == nil || p.Origin != a.base || p.Amount > cap {
		return errors.New("x402 requires the exact configured public seller")
	}
	a.purchase, a.cap, a.readOnly = p, cap, false
	a.client.Timeout = 2 * time.Minute
	if err := a.resumeSession(path + ".buyer"); err != nil {
		return err
	}
	a.resumable = true
	return nil
}

func (a *adapter) mode() string {
	if a.remote {
		return paidMode
	}
	return sandboxMode
}

func (p *purchase) matches(in contract.Input, key string) bool {
	return p == nil || (key == p.Key && in.Fingerprint() == p.Input.Fingerprint())
}

// This is a public review for the caller's wallet. There is no signing
// operation, private key, merchant credential or payment authority in MCP.
type walletRequest struct {
	terms
	Resource    string `json:"resource"`
	Network     string `json:"network"`
	Asset       string `json:"asset"`
	Payer       string `json:"payer"`
	PayTo       string `json:"pay_to"`
	InputSHA256 string `json:"input_sha256"`
	SiteBinding string `json:"site_binding"`
	Required    string `json:"payment_required"`
	ID          string `json:"request_sha256,omitempty"`
}

func (a *adapter) reviewPayment(header string) (walletRequest, error) {
	p := a.purchase
	q := walletRequest{terms: terms{tool, 1, p.Amount, "USD"}, Resource: p.Origin + orderPath, Network: x402order.Network, Asset: x402order.BaseUSDC, Payer: p.Payer, PayTo: p.PayTo, InputSHA256: p.Input.Fingerprint(), Required: header}
	proof := a.derive("buyer", p.Key)
	binding, err := contract.SiteBinding(contract.Digest([]byte(proof)), p.Input)
	if err != nil {
		return walletRequest{}, err
	}
	q.SiteBinding = binding
	if _, err := q.requirements(); err != nil {
		return walletRequest{}, err
	}
	raw, _ := json.Marshal(q)
	q.ID = contract.Digest(raw)
	return q, nil
}

func (a *adapter) requireSite(ctx context.Context) error {
	p := a.purchase
	_, ready, err := a.site(ctx, p.Input, p.Key, false)
	if err != nil {
		return err
	}
	if !ready {
		return errors.New("the exact HTTPS check requires ready capacity and a current buyer grant")
	}
	return nil
}

func (a *adapter) unsigned(ctx context.Context, body []byte) (walletRequest, error) {
	if err := a.requireSite(ctx); err != nil {
		return walletRequest{}, err
	}
	p := a.purchase
	_, _, err := a.exchange(ctx, http.MethodPost, orderPath, body, a.derive("buyer", p.Key), jsonType, maxReportBytes, "")
	var required paymentRequired
	if !errors.As(err, &required) {
		return walletRequest{}, errors.New("no fresh x402 challenge, recover the original order before authorizing any payment")
	}
	return a.reviewPayment(string(required))
}

func (a *adapter) walletChallenge(ctx context.Context) (walletRequest, error) {
	p := a.purchase
	if p == nil {
		return walletRequest{}, errors.New("no host x402 plan")
	}
	if _, err := os.Lstat(p.marker); !errors.Is(err, os.ErrNotExist) {
		return walletRequest{}, errors.New("payment already submitted, recover with the same plan")
	}
	price, err := a.quote(ctx)
	if err != nil {
		return walletRequest{}, err
	}
	if err = a.acceptQuote(price, terms{}); err != nil {
		return walletRequest{}, err
	}
	return a.unsigned(ctx, a.orderBody(p.Input, p.Key))
}

type submission struct {
	Challenge     string `json:"payment_required"`
	SignatureHash string `json:"signature_sha256"`
}

// Reserve the exact wallet response before dispatch. After a lost reply
// the same proof can recover, but a second authorization cannot be spent.
func (a *adapter) authorizedPayment(ctx context.Context, body []byte, created bool) (string, error) {
	p := a.purchase
	var signed struct {
		ID        string `json:"request_sha256"`
		Signature string `json:"payment_signature"`
	}
	raw, err := readBounded(p.wallet, contract.MaxHeaderBytes, true)
	if err != nil || exactJSON(raw, &signed) != nil || !proofPattern.MatchString(signed.ID) {
		return "", errors.New("the host wallet must approve the x402 challenge in its private authorization file")
	}
	digest := contract.Digest([]byte(signed.Signature))
	var q walletRequest
	_, err = os.Lstat(p.marker)
	fresh := errors.Is(err, os.ErrNotExist)
	if fresh {
		if created {
			return "", errors.New("recover using the original buyer files")
		}
		q, err = a.unsigned(ctx, body)
	} else {
		state, readErr := readBounded(p.marker, contract.MaxHeaderBytes, true)
		var old submission
		if readErr != nil || exactJSON(state, &old) != nil || old.SignatureHash != digest {
			return "", errors.New("a retry requires the original wallet authorization")
		}
		q, err = a.reviewPayment(old.Challenge)
	}
	if err != nil {
		return "", err
	}
	if q.ID != signed.ID || body != nil && !q.accepts(signed.Signature, time.Now()) {
		return "", errors.New("wallet response does not authorize the exact current check and seller terms")
	}
	if !fresh && body != nil {
		if err := a.requireSite(ctx); err != nil {
			return "", err
		}
	}
	if fresh {
		claim, _ := json.Marshal(submission{q.Required, digest})
		if writePrivate(p.marker, claim) != nil {
			return "", errors.New("cannot reserve this exact authorization, recover with the same plan")
		}
	}
	return signed.Signature, nil
}
