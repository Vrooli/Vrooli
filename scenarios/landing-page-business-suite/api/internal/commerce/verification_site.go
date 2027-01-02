package commerce

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/verification"
)

var ErrVerificationSiteDenied = errors.New("the website has not authorized this buyer and check")

// The verifier receives an opaque tenant identifier, never the private
// buyer bearer or the digest LPBS uses to authorize the result.
type verificationScope struct {
	owner string
	site  string
}

func scopeForVerification(digest string, input verification.Input) (verificationScope, error) {
	owner, err := verification.OwnerFor(digest)
	if err != nil {
		return verificationScope{}, ErrServiceOrderBuyerProof
	}
	scope := verificationScope{owner: owner}
	if !input.Fixture() {
		scope.site, err = verification.SiteBinding(digest, input)
	}
	return scope, err
}

// VerificationSiteChallenge is a public challenge for one exact input.
// It neither establishes site ownership nor allocates a job or a payment.
func VerificationSiteChallenge(proof string, input verification.Input) (verification.SiteGrant, error) {
	scope, err := scopeForVerification(serviceOrderBuyerDigest(proof), input)
	if err != nil {
		return verification.SiteGrant{}, err
	}
	return verification.SiteGrantFor(scope.site, input, time.Now().UTC().Add(time.Hour).Truncate(time.Second))
}

func (s *ServiceOrders) VerificationSitePreflight(ctx context.Context, proof string, input verification.Input) (verification.Preflight, error) {
	if s.production && input.Fixture() {
		return verification.Preflight{}, ErrVerificationPending
	}
	scope, err := scopeForVerification(serviceOrderBuyerDigest(proof), input)
	if err != nil {
		return verification.Preflight{}, err
	}
	verifier := s.verificationWorker()
	if verifier == nil {
		return verification.Preflight{}, ErrVerificationPending
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	body, err := json.Marshal(input)
	if err != nil {
		return verification.Preflight{}, err
	}
	raw, err := verifier.request(ctx, http.MethodPost, verification.PreflightPath, "", scope, body, "application/json", 1024)
	if err != nil {
		return verification.Preflight{}, ErrVerificationPending
	}
	var result verification.Preflight
	decoder := json.NewDecoder(bytes.NewReader(raw.data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&result) != nil || decoder.Decode(new(any)) != io.EOF || !result.Valid() {
		return verification.Preflight{}, ErrVerificationPending
	}
	return result, nil
}

// A fresh checkout must pass the exact buyer and target check before a
// challenge or hold. Reconciliation of an already authorized order must
// remain possible after revocation or expiry.
func (s *ServiceOrders) preflightCheckout(ctx context.Context, request BeginServiceOrderRequest, digest string) (*ServiceOrder, error) {
	input, err := verification.ParseInput(request.JobInput)
	if err != nil {
		return nil, err
	}
	order, err := s.Get(ctx, byOrderID("", request.IdempotencyKey))
	if err == nil {
		if order.TermsSHA256 != digest {
			return nil, ErrServiceOrderIdempotencyConflict
		}
		if order.State != ServiceOrderCreated {
			return publicOrder(order), nil
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	capacity := s.VerificationCapacity(ctx)
	if !capacity.Valid() || capacity.Status != "ready" {
		return nil, ErrVerificationPending
	}
	if input.Fixture() {
		if s.production {
			return nil, errors.New("paid checks require website authorization")
		}
		return nil, nil
	}
	check, err := s.VerificationSitePreflight(ctx, request.PrivateResultToken, input)
	if err != nil {
		return nil, err
	}
	switch check.Status {
	case "ready":
		return nil, nil
	case "denied":
		return nil, ErrVerificationSiteDenied
	default:
		return nil, ErrVerificationPending
	}
}

func (order *ServiceOrder) bindSite(digest string) error {
	if order.OfferID != WebsiteVerificationOffer {
		return nil
	}
	input, err := verification.ParseInput(order.JobInput)
	if err != nil {
		return err
	}
	order.workerScope, err = scopeForVerification(digest, input)
	return err
}
