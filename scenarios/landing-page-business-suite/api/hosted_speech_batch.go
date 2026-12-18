package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/lpbsbatch"
	"github.com/vrooli/api-core/server"
	entitlementclient "github.com/vrooli/vrooli/packages/entitlementclient-go"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
	"landing-page-business-suite-api/internal/aidoor"
	"landing-page-business-suite-api/internal/businessaccount"
	"landing-page-business-suite-api/internal/intelligence"
	"landing-page-business-suite-api/internal/logx"
)

// HostedSpeechBatchDependencies is supplied by the owner composition. Each
// nil feature leaves its prepared-result routes unmounted.
type HostedSpeechBatchDependencies struct {
	Transcription   *HostedSpeechBatchPolicy
	PresetSynthesis *HostedSpeechBatchPolicy
}

type HostedSpeechBatchPolicy struct {
	Feature        aidoor.BatchFeature
	WorkTimeout    time.Duration
	DeliveryWindow time.Duration
}

type hostedSpeechBatch struct {
	id string
	HostedSpeechBatchPolicy
}

func (d HostedSpeechBatchDependencies) validate() ([]hostedSpeechBatch, error) {
	var configured []hostedSpeechBatch
	for _, candidate := range []struct {
		id     string
		policy *HostedSpeechBatchPolicy
	}{
		{lpbsbatch.TranscriptionFeature, d.Transcription},
		{lpbsbatch.PresetSynthesisFeature, d.PresetSynthesis},
	} {
		if candidate.policy == nil {
			continue
		}
		p := *candidate.policy
		if err := p.Feature.ValidateDelivery(p.WorkTimeout, p.DeliveryWindow); err != nil {
			return nil, fmt.Errorf("hosted speech %s: %w", candidate.id, err)
		}
		if p.Feature.AppKey != lpbsbatch.SpeechApp || p.Feature.ValidateOutput == nil {
			return nil, fmt.Errorf("hosted speech %s requires the Audio Tools app and an output validator", candidate.id)
		}
		if p.Feature.MaxInputBytes > lpbsbatch.MaxLPBSRequestBytes {
			return nil, fmt.Errorf("hosted speech %s exceeds the %d-byte input ceiling", candidate.id, lpbsbatch.MaxLPBSRequestBytes)
		}
		if candidate.id == lpbsbatch.PresetSynthesisFeature && !p.Feature.FullDelivery {
			return nil, fmt.Errorf("hosted speech %s requires full delivery", candidate.id)
		}
		ownerUnits := p.Feature.InputUnits
		p.Feature.InputUnits = func(raw json.RawMessage) (int64, error) {
			units, err := hostedSpeechUnits(candidate.id, raw)
			if err != nil {
				return 0, err
			}
			reported, err := ownerUnits(raw)
			if err != nil {
				return 0, err
			}
			if reported != int64(units) {
				return 0, errors.New("owner meter disagrees with canonical speech units")
			}
			return int64(units), nil
		}
		configured = append(configured, hostedSpeechBatch{id: candidate.id, HostedSpeechBatchPolicy: p})
	}
	return configured, nil
}

func hostedSpeechUnits(id string, raw json.RawMessage) (int, error) {
	if id == lpbsbatch.TranscriptionFeature {
		input, err := lpbsbatch.DecodeTranscriptionInput(raw)
		if err != nil {
			return 0, err
		}
		return input.Units()
	}
	input, err := lpbsbatch.DecodePresetSynthesisInput(raw)
	if err != nil {
		return 0, err
	}
	return input.Units()
}

func registerHostedSpeechBatchRoutes(s *Server, door *aidoor.Door) {
	for _, feature := range s.hostedSpeechBatches {
		batch := &aidoor.BatchDoor{
			Door:              door,
			Store:             aidoor.BatchStore{DB: s.primaryDB()},
			Features:          map[string]aidoor.BatchFeature{feature.id: feature.Feature},
			Authenticate:      s.hostedSpeechBatchActor,
			Sign:              s.userAuthService.SignAICreditAssertion,
			InsufficientFunds: intelligence.ErrInsufficientCredits,
			WorkTimeout:       feature.WorkTimeout,
			DeliveryWindow:    feature.DeliveryWindow,
		}
		authorized := s.requireUserAuth(batch.ServeHTTP)
		handler := func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			// The wallet, atomic delivery transaction, and recovery worker
			// all use the primary pool. A routed fixture request must not
			// spend from that pool.
			if database.IsTestMode(r.Context()) {
				writeJSONError(w, http.StatusServiceUnavailable, "batch authority unavailable in a routed test request", ApiErrorTypeServerError)
				return
			}
			authorized(w, r)
		}
		path := "/api/v1/features/" + feature.id + "/batch"
		if err := mountHostedSpeechBatchOperation(s.router, path, http.HandlerFunc(handler), feature.DeliveryWindow); err != nil {
			logx.Error("hosted_speech_batch_route_unavailable", map[string]interface{}{"feature": feature.id, "error": err.Error()})
		}
	}
}

func mountHostedSpeechBatchOperation(router *mux.Router, path string, handler http.Handler, deliveryWindow time.Duration) error {
	// Use the bounded delivery window for the POST response. The batch owner
	// keeps its independent work and cleanup deadlines once dispatch starts.
	post, err := server.WithOperationBudget(handler, deliveryWindow)
	if err != nil {
		return err
	}
	router.Handle(path, post).Methods(http.MethodPost)
	router.Handle(path, handler).Methods(http.MethodDelete)
	router.Handle(path+"/ack", handler).Methods(http.MethodPost)
	return nil
}

func (s *Server) hostedSpeechBatchActor(r *http.Request, app, feature string) (aidoor.BatchActor, error) {
	ctx := r.Context()
	actor, email := getUserID(ctx), getUserEmail(ctx)
	if actor == "" || email == "" {
		return aidoor.BatchActor{}, aidoor.ErrBatchUnauthenticated
	}
	if s.businessAccounts == nil || s.accountService == nil {
		return aidoor.BatchActor{}, errors.New("hosted speech account authority is unavailable")
	}
	// Prepared speech carries no account selector. Reuse the account owner's
	// deterministic personal-account and membership resolution.
	account, err := s.businessAccounts.ResolveForUser(ctx, actor, email, "")
	if errors.Is(err, businessaccount.ErrNotMember) || errors.Is(err, businessaccount.ErrNotFound) {
		return aidoor.BatchActor{}, aidoor.ErrBatchEntitlement
	}
	if err != nil {
		return aidoor.BatchActor{}, err
	}
	entitlement, err := s.accountService.GetEntitlementsForBusinessAccountContext(ctx, account.BillingEmail, account.ID)
	if err != nil {
		return aidoor.BatchActor{}, err
	}
	if entitlement == nil || len(entitlement.AppEntitlements) == 0 {
		return aidoor.BatchActor{}, aidoor.ErrBatchEntitlement
	}
	decision := monetization.FeatureDecisionForApp(entitlementclient.Payload{
		AppEntitlements: entitlement.AppEntitlements,
	}, app, feature, 0, monetization.Decision{})
	if !decision.Allowed {
		return aidoor.BatchActor{}, aidoor.ErrBatchEntitlement
	}
	return aidoor.BatchActor{Account: account.ID, Actor: actor, Tier: strings.TrimSpace(entitlement.PlanTier)}, nil
}
