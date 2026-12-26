package instance

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

	"compute-manager/internal/intent"
	"compute-manager/internal/meter"
	"compute-manager/internal/ownership"
	"compute-manager/internal/provider"
	"compute-manager/internal/provision"
	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func (s *service) reviewCloud(ctx context.Context, header http.Header, m *v1.RequestInstanceRequest, owner string) (provision.Review, error) {
	if err := ownership.RequireProviderOperator(ctx, header); err != nil {
		return provision.Review{}, err
	}
	invalid := func(message string) (provision.Review, error) {
		return provision.Review{}, connect.NewError(connect.CodeInvalidArgument, errors.New(message))
	}
	if m == nil || !provision.DirectCloud(m.Provider) {
		return invalid("select an explicit cloud provider")
	}
	if m.RequestedBy != "" && m.RequestedBy != owner {
		return provision.Review{}, connect.NewError(connect.CodePermissionDenied, errors.New("requested_by must match the verified owner"))
	}
	if m.LifetimeSeconds <= 0 || m.LifetimeSeconds > math.MaxInt64/int64(time.Second) {
		return invalid("lifetime_seconds must be a positive representable duration")
	}
	for _, field := range []string{m.IdempotencyKey, m.Region, m.Size, m.Image} {
		if field == "" || strings.TrimSpace(field) != field {
			return invalid("an exact idempotency key, region, size and image are required")
		}
	}
	// Do not silently accept extra creation parameters outside the reviewed selection.
	if !proto.Equal(m, &v1.RequestInstanceRequest{IdempotencyKey: m.IdempotencyKey, Provider: m.Provider, Region: m.Region, Size: m.Size, Image: m.Image, LifetimeSeconds: m.LifetimeSeconds, RequestedBy: m.RequestedBy, ReviewDigest: m.ReviewDigest}) {
		return invalid("unexpected parameters for a provider account purchase")
	}
	if s.provisioner == nil {
		return provision.Review{}, connect.NewError(connect.CodeFailedPrecondition, errors.New("spend admission is unavailable"))
	}
	selected, err := s.providerFor(m.Provider)
	if err != nil || selected == nil || selected.Name() != m.Provider {
		return invalid("provider is unavailable")
	}
	review, err := s.provisioner.Review(ctx, intent.Request{IdempotencyKey: m.IdempotencyKey, RequestedBy: owner, Provider: m.Provider, Spec: provider.Spec{Region: m.Region, Size: m.Size, Image: m.Image}}, m.LifetimeSeconds)
	if err != nil {
		return provision.Review{}, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return review, nil
}

func (s *service) PreviewInstance(ctx context.Context, req *connect.Request[v1.PreviewInstanceRequest]) (*connect.Response[v1.PreviewInstanceResponse], error) {
	owner, err := ownership.Human(ctx)
	if err != nil {
		return nil, err
	}
	m := req.Msg.GetSelection()
	review, err := s.reviewCloud(ctx, req.Header(), m, owner)
	if err != nil {
		return nil, err
	}
	// Session verification is read-only. Admission checks again with the
	// same credential used for the actual subscription reservation.
	if billing := s.provisioner.Billing; review.Digest != "" && billing != nil {
		if err := billing.CheckComputeMinutes(ctx, review.PayerID, review.Minutes); err != nil {
			review.Digest = ""
			review.Quote.PayerBinding = ""
			review.Unavailable = "Verify the linked subscription and available compute minutes before ordering."
			if errors.Is(err, meter.ErrInsufficientCredits) {
				review.Unavailable = "The requested lifetime exceeds the remaining subscription compute minutes."
			}
		}
	}
	q := review.Quote
	// A session lookup can outlive a fresh price observation.
	if !s.now().Before(q.ExpiresAt) {
		return nil, connect.NewError(connect.CodeFailedPrecondition, provision.ErrReviewChanged)
	}
	return connect.NewResponse(&v1.PreviewInstanceResponse{
		PayerReference: q.PayerReference(), ReviewDigest: review.Digest, Provider: q.Provider, Region: q.Region, Size: q.Size, Image: m.Image, LifetimeSeconds: m.LifetimeSeconds,
		Currency: q.Currency, TaxBasis: q.TaxBasis, ServerMinorPerMonth: q.ServerMinor, Ipv4MinorPerMonth: q.IPv4Minor, TotalMinorPerMonth: q.MonthlyMinor,
		CapMonthlyMinor: s.provisioner.MoneyCap.MonthlyMinor, SourceUrl: q.SourceURL, SourceVersion: q.SourceVersion,
		ObservedAt: timestamppb.New(q.ObservedAt), ExpiresAt: timestamppb.New(q.ExpiresAt), WithinCap: q.State == "approved", OfferId: q.OfferID,
		PurchaseReady: review.Digest != "", UnavailableReason: review.Unavailable,
	}), nil
}

// Aborted authorizes the client to discard the key and preview a new order.
// Even an expired quote can have a durable decision from a previous attempt.
func (s *service) changedReviewError(ctx context.Context, owner, key string) error {
	unavailable := connect.NewError(connect.CodeUnavailable, errors.New("cannot verify order status; keep the request reference"))
	if s.provisioner == nil || s.provisioner.Intents.Store == nil {
		return unavailable
	}
	record, err := s.provisioner.Intents.Store.GetByIDOrKey(ctx, key)
	if errors.Is(err, intent.ErrNotFound) {
		return connect.NewError(connect.CodeAborted, provision.ErrReviewChanged)
	}
	if err != nil || record.RequestedBy != owner || record.IdempotencyKey != key {
		return unavailable
	}
	return connect.NewError(connect.CodeAlreadyExists, errors.New("order already recorded; check the receipt for this request"))
}
