package instance

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"compute-manager/internal/rental"

	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func digest(value any) string {
	raw, _ := json.Marshal(value)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func stamp(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}

func instanceState(r *rental.Rental) instancev1.InstanceState {
	switch r.State {
	case rental.Held:
		return instancev1.InstanceState_INSTANCE_STATE_REQUESTED
	case rental.Starting, rental.Returning:
		if r.ServerID != "" {
			return instancev1.InstanceState_INSTANCE_STATE_RUNNING
		}
		return instancev1.InstanceState_INSTANCE_STATE_CREATING
	case rental.On, rental.Leaving:
		return instancev1.InstanceState_INSTANCE_STATE_RUNNING
	case rental.Ending, rental.Parking:
		return instancev1.InstanceState_INSTANCE_STATE_DRAINING
	case rental.StillCharging:
		return instancev1.InstanceState_INSTANCE_STATE_ORPHANED
	case rental.Parked, rental.Ended, rental.NeverStarted:
		return instancev1.InstanceState_INSTANCE_STATE_DESTROYED
	}
	return instancev1.InstanceState_INSTANCE_STATE_UNKNOWN
}

func (s *service) instance(r *rental.Rental) *instancev1.Instance {
	out := &instancev1.Instance{
		Id: r.ID, Provider: r.Provider, ProviderInstanceId: r.ServerID, State: instanceState(r),
		Region: r.Region, Size: r.Size, Image: r.Image, Address: r.Address, SshUser: r.Spec.SSHUser, SshPort: int32(r.Spec.SSHPort),
		BridgeMachineId: r.MachineID, Tenant: r.Owner, DisplayName: r.Name, SpendIdempotencyKey: r.RequestKey,
		RemainingSeconds: int64(s.engine.Left(r).Seconds()),
		CreatedAt:        stamp(r.CreatedAt), RunningAt: stamp(r.StartedAt), ExpiresAt: stamp(r.EndsAt), DestroyedAt: stamp(r.EndedAt),
		Cores: r.Hardware().GetCores(), MemoryBytes: r.Hardware().GetMemoryBytes(),
	}
	return out
}

func spendProto(r rental.SpendReceipt) *instancev1.SpendReceipt {
	return &instancev1.SpendReceipt{
		IdempotencyKey: r.Key, Provider: r.Provider, OfferId: r.OfferID, Region: r.Region, Size: r.Size, Ipv4: r.IPv4, Term: r.Term,
		Currency: r.Currency, ServerMinorPerMonth: r.ServerMinor, Ipv4MinorPerMonth: r.IPv4Minor, TotalMinorPerMonth: r.MonthlyMinor, TaxBasis: r.TaxBasis,
		SourceUrl: r.SourceURL, SourceVersion: r.SourceVersion, ObservedAt: stamp(r.ObservedAt), ExpiresAt: stamp(r.ExpiresAt), QuoteState: r.State, QuoteReason: r.Reason,
		CapCurrency: r.Cap.Currency, CapMonthlyMinor: r.Cap.MonthlyMinor, CapTaxBasis: r.Cap.TaxBasis, AdmissionDecision: r.State, AdmissionReason: r.Reason,
		CreatedAt: stamp(r.CreatedAt), RequestState: r.RequestState, InstanceId: r.RentalID,
		PriceProvenanceJson: r.Provenance, PriceProvenanceFingerprint: r.Fingerprint, PayerReference: r.PayerReference(),
	}
}

func enrollmentProto(j rental.Join, acquisition string) *instancev1.EnrollmentReceipt {
	states := map[string]instancev1.EnrollmentState{
		rental.JoinWorking: instancev1.EnrollmentState_ENROLLMENT_STATE_ENROLLING, rental.JoinReady: instancev1.EnrollmentState_ENROLLMENT_STATE_READY,
		rental.JoinBlocked: instancev1.EnrollmentState_ENROLLMENT_STATE_BLOCKED, rental.JoinUnclear: instancev1.EnrollmentState_ENROLLMENT_STATE_AMBIGUOUS,
	}
	return &instancev1.EnrollmentReceipt{IdempotencyKey: j.Key, AcquisitionIdempotencyKey: acquisition, InstanceId: j.RentalID, State: states[j.State], BridgeMachineId: j.MachineID, BridgeOperationId: j.OperationID, Reason: j.Reason, CreatedAt: stamp(j.CreatedAt), UpdatedAt: stamp(j.UpdatedAt)}
}

// releaseByKey is the receipt for one key another app chose.
func releaseByKey(op *rental.Operation, r *rental.Rental) *instancev1.ReleaseReceipt {
	out := release(r)
	out.IdempotencyKey, out.Reason = op.RequestKey, op.Reason
	out.CreatedAt, out.UpdatedAt = stamp(op.CreatedAt), stamp(op.UpdatedAt)
	switch op.State {
	case rentalv1.OperationState_OPERATION_STATE_DONE:
		out.State = instancev1.ReleaseState_RELEASE_STATE_RELEASED
	case rentalv1.OperationState_OPERATION_STATE_REFUSED, rentalv1.OperationState_OPERATION_STATE_CANCELLED:
		out.State = instancev1.ReleaseState_RELEASE_STATE_REFUSED
	case rentalv1.OperationState_OPERATION_STATE_RETRYING:
		out.State = instancev1.ReleaseState_RELEASE_STATE_AMBIGUOUS
	default:
		out.State = instancev1.ReleaseState_RELEASE_STATE_PENDING
	}
	return out
}

// release is how far a rental's end is, whatever started it. It has no state
// while nothing ends it.
func release(r *rental.Rental) *instancev1.ReleaseReceipt {
	out := &instancev1.ReleaseReceipt{Owner: r.Owner, InstanceId: r.ID, Provider: r.Provider, ProviderInstanceId: r.ServerID, Action: "release", Reason: r.Failure, CreatedAt: stamp(r.EndingSince), UpdatedAt: stamp(r.UpdatedAt)}
	switch r.State {
	case rental.Ending:
		out.State = instancev1.ReleaseState_RELEASE_STATE_PENDING
	case rental.StillCharging:
		out.State = instancev1.ReleaseState_RELEASE_STATE_AMBIGUOUS
	case rental.Ended:
		out.State = instancev1.ReleaseState_RELEASE_STATE_RELEASED
	}
	return out
}

// releaseReview binds a release to the exact computer that was looked at.
func releaseReview(r *rental.Rental) string {
	if r.ServerID == "" || !r.State.Running() && r.State != rental.Starting {
		return ""
	}
	return digest([]string{r.Owner, r.ID, r.Provider, r.ServerID, r.MachineID, r.ReservationID, string(r.State), r.CreatedAt.UTC().Format(time.RFC3339Nano), r.EndsAt.UTC().Format(time.RFC3339Nano)})
}

// quoteBinding is what a renewal is bound to. Deployment Manager works out the
// same digest from the spend receipt, so names and order stay as they are.
type quoteBinding struct {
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

func quoteFingerprint(r rental.SpendReceipt) string {
	return digest(quoteBinding{
		SpendKey: r.Key, Provider: r.Provider, OfferID: r.OfferID, Region: r.Region, Size: r.Size, Term: r.Term, Currency: r.Currency,
		ServerMinor: r.ServerMinor, IPv4Minor: r.IPv4Minor, TotalMinor: r.MonthlyMinor, TaxBasis: r.TaxBasis, SourceURL: r.SourceURL, SourceVersion: r.SourceVersion,
		ObservedAt: r.ObservedAt.UTC().Format(time.RFC3339Nano), QuoteExpiresAt: r.ExpiresAt.UTC().Format(time.RFC3339Nano), QuoteState: r.State, QuoteReason: r.Reason,
		CapCurrency: r.Cap.Currency, CapMonthlyMinor: r.Cap.MonthlyMinor, CapTaxBasis: r.Cap.TaxBasis, Decision: r.State, AdmissionReason: r.Reason, ProvenanceFingerprint: r.Fingerprint,
	})
}

func renewalProto(r rental.Renewal) *instancev1.RenewalReceipt {
	states := map[string]instancev1.RenewalState{"pending": instancev1.RenewalState_RENEWAL_STATE_PENDING, "renewed": instancev1.RenewalState_RENEWAL_STATE_RENEWED, "refused": instancev1.RenewalState_RENEWAL_STATE_REFUSED}
	return &instancev1.RenewalReceipt{IdempotencyKey: r.Key, Owner: r.Owner, InstanceId: r.RentalID, Provider: r.Provider, ProviderInstanceId: r.ServerID, PriorExpiresAt: stamp(r.Prior), RequestedUntil: stamp(r.Requested), SpendIdempotencyKey: r.SpendKey, QuoteFingerprint: r.Fingerprint, State: states[r.State], Reason: r.Reason, CreatedAt: stamp(r.CreatedAt), UpdatedAt: stamp(r.UpdatedAt)}
}
