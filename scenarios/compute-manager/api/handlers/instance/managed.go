package instance

import (
	"context"
	"strings"

	"compute-manager/internal/ownership"
	"compute-manager/internal/rental"

	"connectrpc.com/connect"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
)

// What only Deployment Manager may do: take one approved server, join it to
// Bridge and ask for a later end, each once per key it chose.

var forDeployment = rental.Actor{Owner: ownership.DeploymentManager, Service: true}

func (s *service) AcquireInstance(ctx context.Context, req *connect.Request[instancev1.AcquireInstanceRequest]) (*connect.Response[instancev1.AcquireInstanceResponse], error) {
	if err := requireLifecycle(ctx); err != nil {
		return nil, err
	}
	key, err := stableKey(req.Msg.GetIdempotencyKey())
	if err != nil {
		return nil, err
	}
	order, err := s.order(req.Msg, forDeployment.Owner)
	if err != nil {
		return nil, err
	}
	order.Key = key
	if _, err := s.engine.Order(ctx, order); err != nil {
		return nil, rental.Answered(err)
	}
	r, receipt, err := s.acquired(ctx, key)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&instancev1.AcquireInstanceResponse{Instance: s.instance(r), SpendReceipt: spendProto(receipt)}), nil
}

// acquired reads a server and the receipt that proves it was approved.
func (s *service) acquired(ctx context.Context, key string) (*rental.Rental, rental.SpendReceipt, error) {
	receipt, err := s.spend(ctx, forDeployment.Owner, key)
	if err != nil {
		return nil, receipt, err
	}
	if receipt.RequestState != "fulfilled" {
		return nil, receipt, unclear()
	}
	r, err := s.engine.Rental(ctx, forDeployment, receipt.RentalID)
	return r, receipt, rental.Answered(err)
}

func (s *service) GetAcquireReceipt(ctx context.Context, req *connect.Request[instancev1.GetAcquireReceiptRequest]) (*connect.Response[instancev1.GetAcquireReceiptResponse], error) {
	if err := requireLifecycle(ctx); err != nil {
		return nil, err
	}
	key := strings.TrimSpace(req.Msg.GetIdempotencyKey())
	receipt, err := s.spend(ctx, forDeployment.Owner, key)
	if err != nil {
		return nil, err
	}
	if receipt.RequestState == "refused" {
		reason := receipt.Reason
		if op, err := s.engine.OrderOperation(ctx, key); err == nil && op.Reason != "" {
			reason = op.Reason
		}
		return connect.NewResponse(&instancev1.GetAcquireReceiptResponse{SpendReceipt: spendProto(receipt), State: "blocked", Reason: reason}), nil
	}
	r, receipt, err := s.acquired(ctx, key)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&instancev1.GetAcquireReceiptResponse{Instance: s.instance(r), SpendReceipt: spendProto(receipt), State: "acquired"}), nil
}

func (s *service) EnrollInstance(ctx context.Context, req *connect.Request[instancev1.EnrollInstanceRequest]) (*connect.Response[instancev1.EnrollInstanceResponse], error) {
	if err := requireLifecycle(ctx); err != nil {
		return nil, err
	}
	key, err := stableKey(req.Msg.GetIdempotencyKey())
	if err != nil {
		return nil, err
	}
	acquisition, id := strings.TrimSpace(req.Msg.GetAcquisitionIdempotencyKey()), strings.TrimSpace(req.Msg.GetInstanceId())
	if acquisition == "" || id == "" {
		return nil, refused(connect.CodeInvalidArgument, "the acquisition key and the instance ID are required")
	}
	r, _, err := s.acquired(ctx, acquisition)
	if err != nil || r.ID != id {
		return nil, refused(connect.CodeFailedPrecondition, "enrollment requires the exact acquired instance and its receipt")
	}
	// Part of the records Deployment Manager holds, so the names stay.
	facts := digest(struct{ AcquisitionKey, InstanceID string }{acquisition, id})
	join, err := s.engine.Enroll(ctx, key, facts, r)
	if err != nil {
		return nil, rental.Answered(err)
	}
	if r, err = s.engine.Rental(ctx, forDeployment, id); err != nil {
		return nil, rental.Answered(err)
	}
	return connect.NewResponse(&instancev1.EnrollInstanceResponse{Instance: s.instance(r), Receipt: enrollmentProto(join, acquisition)}), nil
}

func (s *service) GetEnrollmentReceipt(ctx context.Context, req *connect.Request[instancev1.GetEnrollmentReceiptRequest]) (*connect.Response[instancev1.GetEnrollmentReceiptResponse], error) {
	if err := requireLifecycle(ctx); err != nil {
		return nil, err
	}
	key := strings.TrimSpace(req.Msg.GetIdempotencyKey())
	if key == "" {
		return nil, refused(connect.CodeInvalidArgument, "enrollment idempotency key is required")
	}
	join, err := s.engine.JoinByKey(ctx, key)
	if err != nil {
		return nil, rental.Answered(err)
	}
	r, err := s.engine.Rental(ctx, forDeployment, join.RentalID)
	if err != nil {
		return nil, rental.Answered(err)
	}
	return connect.NewResponse(&instancev1.GetEnrollmentReceiptResponse{Instance: s.instance(r), Receipt: enrollmentProto(join, r.RequestKey)}), nil
}

func (s *service) RequestRenewal(ctx context.Context, req *connect.Request[instancev1.RequestRenewalRequest]) (*connect.Response[instancev1.RequestRenewalResponse], error) {
	if err := requireLifecycle(ctx); err != nil {
		return nil, err
	}
	key, err := stableKey(req.Msg.GetIdempotencyKey())
	if err != nil {
		return nil, err
	}
	until := req.Msg.GetRequestedUntil()
	if req.Msg.GetInstanceId() == "" || until == nil || !until.IsValid() {
		return nil, refused(connect.CodeInvalidArgument, "renewal requires an instance_id and a valid requested_until")
	}
	r, err := s.engine.Rental(ctx, forDeployment, strings.TrimSpace(req.Msg.GetInstanceId()))
	if err != nil {
		return nil, rental.Answered(err)
	}
	receipt, err := s.spend(ctx, forDeployment.Owner, r.RequestKey)
	if err != nil || receipt.RentalID != r.ID {
		return nil, refused(connect.CodeFailedPrecondition, "the receipt this instance was ordered with is unavailable")
	}
	want := rental.Renewal{Key: key, Owner: forDeployment.Owner, RentalID: r.ID, Requested: until.AsTime().UTC(), Fingerprint: quoteFingerprint(receipt)}
	if _, err := s.engine.RenewalByKey(ctx, key); err != nil {
		if !r.State.Running() || r.EndsAt.IsZero() {
			return nil, refused(connect.CodeFailedPrecondition, "renewal requires a running instance with an end")
		}
		if !want.Requested.After(r.EndsAt) {
			return nil, refused(connect.CodeInvalidArgument, "requested_until must be later than the current end")
		}
	}
	got, err := s.engine.Renew(ctx, want)
	if err != nil {
		return nil, rental.Answered(err)
	}
	return connect.NewResponse(&instancev1.RequestRenewalResponse{Receipt: renewalProto(got)}), nil
}

func (s *service) GetRenewalReceipt(ctx context.Context, req *connect.Request[instancev1.GetRenewalReceiptRequest]) (*connect.Response[instancev1.GetRenewalReceiptResponse], error) {
	if err := requireLifecycle(ctx); err != nil {
		return nil, err
	}
	got, err := s.engine.RenewalByKey(ctx, strings.TrimSpace(req.Msg.GetIdempotencyKey()))
	if err == nil && got.Owner != forDeployment.Owner {
		err = rental.ErrNotFound
	}
	if err != nil {
		return nil, rental.Answered(err)
	}
	return connect.NewResponse(&instancev1.GetRenewalReceiptResponse{Receipt: renewalProto(got)}), nil
}
