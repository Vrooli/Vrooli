package instance

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	internalinstance "compute-manager/internal/instance"
	"compute-manager/internal/ownership"
	"connectrpc.com/connect"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// renewalQuoteBinding is the cross-service canonical SHA-256 preimage. Keep
// the field names and order stable so DM can verify it from SpendReceipt.
type renewalQuoteBinding struct {
	SpendKey              string `json:"spend_idempotency_key"`
	Provider              string `json:"provider"`
	OfferID               string `json:"offer_id"`
	Region                string `json:"region"`
	Size                  string `json:"size"`
	Term                  string `json:"term"`
	Currency              string `json:"currency"`
	ServerMinor           int64  `json:"server_minor_per_month"`
	IPv4Minor             int64  `json:"ipv4_minor_per_month"`
	TotalMinor            int64  `json:"total_minor_per_month"`
	TaxBasis              string `json:"tax_basis"`
	SourceURL             string `json:"source_url"`
	SourceVersion         string `json:"source_version"`
	ObservedAt            string `json:"observed_at"`
	QuoteExpiresAt        string `json:"quote_expires_at"`
	QuoteState            string `json:"quote_state"`
	QuoteReason           string `json:"quote_reason"`
	CapCurrency           string `json:"cap_currency"`
	CapMonthlyMinor       int64  `json:"cap_monthly_minor"`
	CapTaxBasis           string `json:"cap_tax_basis"`
	Decision              string `json:"admission_decision"`
	AdmissionReason       string `json:"admission_reason"`
	ProvenanceFingerprint string `json:"price_provenance_fingerprint"`
}

func (s *service) RequestRenewal(ctx context.Context, req *connect.Request[instancev1.RequestRenewalRequest]) (*connect.Response[instancev1.RequestRenewalResponse], error) {
	if err := s.requireDeploymentLifecycle(ctx); err != nil {
		return nil, err
	}
	key, id := strings.TrimSpace(req.Msg.GetIdempotencyKey()), strings.TrimSpace(req.Msg.GetInstanceId())
	if len(key) < 16 || len(key) > 128 || id == "" || req.Msg.GetRequestedUntil() == nil || !req.Msg.GetRequestedUntil().IsValid() {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("renewal requires a 16-128 character idempotency key, instance_id and valid requested_until"))
	}
	if s.repo == nil || s.provisioner == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("durable instance and spend receipt storage are required"))
	}
	record, err := s.repo.Get(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, connect.NewError(connect.CodeNotFound, err)
		}
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	if record.Tenant != ownership.DeploymentManager {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("instance not found"))
	}
	if record.State != instancev1.InstanceState_INSTANCE_STATE_RUNNING.String() || record.ExpiresAt.IsZero() {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("renewal requires a running owned instance with a persisted expiry"))
	}
	requested := req.Msg.GetRequestedUntil().AsTime().UTC()
	if !requested.After(record.ExpiresAt) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("requested_until must extend the current persisted expiry"))
	}
	spend, err := s.provisioner.GetSpendReceipt(ctx, record.SpendIdempotencyKey)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("persisted acquisition quote/admission receipt is unavailable"))
	}
	if spend.Owner != record.Tenant || spend.InstanceID != record.ID || spend.Provider != record.Provider || spend.Decision != "approved" || spend.QuoteState != "approved" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("persisted quote/admission does not authorize this instance provider"))
	}
	quote, _ := json.Marshal(renewalQuoteBinding{SpendKey: spend.IdempotencyKey, Provider: spend.Provider, OfferID: spend.OfferID, Region: spend.Region, Size: spend.Size, Term: spend.Term, Currency: spend.Currency, ServerMinor: spend.ServerMinor, IPv4Minor: spend.IPv4Minor, TotalMinor: spend.MonthlyMinor, TaxBasis: spend.TaxBasis, SourceURL: spend.SourceURL, SourceVersion: spend.SourceVersion, ObservedAt: spend.ObservedAt.UTC().Format(time.RFC3339Nano), QuoteExpiresAt: spend.ExpiresAt.UTC().Format(time.RFC3339Nano), QuoteState: spend.QuoteState, QuoteReason: spend.QuoteReason, CapCurrency: spend.CapCurrency, CapMonthlyMinor: spend.CapMonthly, CapTaxBasis: spend.CapTaxBasis, Decision: spend.Decision, AdmissionReason: spend.AdmissionReason, ProvenanceFingerprint: spend.PriceProvenanceFingerprint})
	sum := sha256.Sum256(quote)
	reason := "provider adapter has no exact, idempotent lease-renewal capability; no provider call was made"
	switch record.Provider {
	case "hetzner":
		reason = "Hetzner Cloud servers have no expiring lease to renew and remain billable until deleted; this requested_until is only Compute Manager's auto-destroy deadline, and the stored monthly acquisition admission does not authorize an incremental renewal term"
	case "adopted-vps":
		reason = "adopted VPS lease is externally owned; Compute Manager cannot renew or change its paid host lease"
	}
	want := internalinstance.Renewal{Key: key, Owner: record.Tenant, InstanceID: record.ID, Provider: record.Provider, ProviderInstanceID: record.ProviderInstanceID, PriorExpiresAt: record.ExpiresAt, RequestedUntil: requested, SpendKey: record.SpendIdempotencyKey, QuoteFingerprint: hex.EncodeToString(sum[:]), State: "refused", Reason: reason, CreatedAt: s.now().UTC()}
	r, _, err := s.repo.BeginRenewal(ctx, want)
	if err != nil {
		return nil, connect.NewError(connect.CodeAlreadyExists, err)
	}
	return connect.NewResponse(&instancev1.RequestRenewalResponse{Receipt: renewalProto(r)}), nil
}

func (s *service) GetRenewalReceipt(ctx context.Context, req *connect.Request[instancev1.GetRenewalReceiptRequest]) (*connect.Response[instancev1.GetRenewalReceiptResponse], error) {
	if err := s.requireDeploymentLifecycle(ctx); err != nil {
		return nil, err
	}
	if s.repo == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("durable renewal receipt storage is required"))
	}
	r, err := s.repo.GetRenewal(ctx, strings.TrimSpace(req.Msg.GetIdempotencyKey()))
	if errors.Is(err, internalinstance.ErrRenewalNotFound) {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	if r.Owner != ownership.DeploymentManager {
		return nil, connect.NewError(connect.CodeNotFound, internalinstance.ErrRenewalNotFound)
	}
	return connect.NewResponse(&instancev1.GetRenewalReceiptResponse{Receipt: renewalProto(r)}), nil
}

func renewalProto(r internalinstance.Renewal) *instancev1.RenewalReceipt {
	states := map[string]instancev1.RenewalState{"pending": instancev1.RenewalState_RENEWAL_STATE_PENDING, "renewed": instancev1.RenewalState_RENEWAL_STATE_RENEWED, "refused": instancev1.RenewalState_RENEWAL_STATE_REFUSED, "failed": instancev1.RenewalState_RENEWAL_STATE_FAILED, "ambiguous": instancev1.RenewalState_RENEWAL_STATE_AMBIGUOUS}
	return &instancev1.RenewalReceipt{IdempotencyKey: r.Key, Owner: r.Owner, InstanceId: r.InstanceID, Provider: r.Provider, ProviderInstanceId: r.ProviderInstanceID, PriorExpiresAt: timestamppb.New(r.PriorExpiresAt), RequestedUntil: timestamppb.New(r.RequestedUntil), SpendIdempotencyKey: r.SpendKey, QuoteFingerprint: r.QuoteFingerprint, State: states[r.State], Reason: r.Reason, CreatedAt: timestamppb.New(r.CreatedAt), UpdatedAt: timestamppb.New(r.UpdatedAt)}
}
