// Package instance serves the lifecycle other apps manage: a server for a
// deployment, a local virtual machine, a chosen bid. It says who may ask and
// speaks the contract. The rental engine does the rest.
package instance

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"compute-manager/internal/module"
	"compute-manager/internal/ownership"
	"compute-manager/internal/plain"
	"compute-manager/internal/provider"
	"compute-manager/internal/rental"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	instanceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance/instance_v1connect"
	"google.golang.org/protobuf/proto"
)

const (
	lifecycleSubject = "service:deployment-manager-compute-lifecycle"
	// LifecycleAudience is the one audience Deployment Manager's own token has.
	LifecycleAudience = "scenario-authenticator:compute-manager-deployment-lifecycle"
	lifecycleScope    = "compute-manager:deployment-lifecycle"
)

type service struct {
	instanceconnect.UnimplementedInstanceServiceHandler
	engine   *rental.Engine
	profiles map[string]profile
}

// NewModule serves InstanceService. Lifecycle proves Deployment Manager's own
// token; without it those calls answer "unavailable".
func NewModule(engine *rental.Engine, lifecycle authn.Provider) (module.Module, error) {
	profiles, err := readProfiles()
	return newModule(engine, lifecycle, profiles), err
}

func newModule(engine *rental.Engine, lifecycle authn.Provider, profiles map[string]profile) module.Module {
	path, handler := instanceconnect.NewInstanceServiceHandler(&service{engine: engine, profiles: profiles})
	var forDeployments http.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "deployment lifecycle authorization is unavailable", http.StatusServiceUnavailable)
	})
	if lifecycle != nil {
		forDeployments = authn.Middleware(authn.Config{Providers: []authn.Provider{lifecycle}})(handler)
	}
	return module.Module{Name: "instance", Mount: func(r *mux.Router) {
		for _, route := range []string{
			instanceconnect.InstanceServiceAcquireInstanceProcedure, instanceconnect.InstanceServiceGetAcquireReceiptProcedure,
			instanceconnect.InstanceServiceEnrollInstanceProcedure, instanceconnect.InstanceServiceGetEnrollmentReceiptProcedure,
			instanceconnect.InstanceServiceRequestRenewalProcedure, instanceconnect.InstanceServiceGetRenewalReceiptProcedure,
		} {
			r.Path(route).Handler(forDeployments)
		}
		// People and Deployment Manager both use these. Its token has its own
		// audience, so the app's outer check cannot have accepted it.
		for _, route := range []string{
			instanceconnect.InstanceServiceGetInstanceProcedure, instanceconnect.InstanceServiceGetSpendReceiptProcedure,
			instanceconnect.InstanceServiceDestroyInstanceProcedure, instanceconnect.InstanceServiceGetDestroyReceiptProcedure,
		} {
			r.Path(route).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				h := r.Header
				if _, err := authn.RequireHuman(r.Context()); lifecycle != nil && err != nil && h.Get("Authorization") != "" && h.Get("X-Vrooli-Local-Session") == "" && h.Get("Cf-Access-Jwt-Assertion") == "" {
					forDeployments.ServeHTTP(w, r)
					return
				}
				handler.ServeHTTP(w, r)
			})
		}
		r.PathPrefix(path).Handler(handler)
	}, Endpoints: Endpoints}
}

func refused(code connect.Code, reason string) error {
	return connect.NewError(code, errors.New(reason))
}

func requireLifecycle(ctx context.Context) error {
	p, err := authn.RequireService(ctx)
	if err != nil || !p.Verified || p.Subject != lifecycleSubject || p.Audience != LifecycleAudience || len(p.Scopes) != 1 || p.Scopes[0] != lifecycleScope {
		return refused(connect.CodePermissionDenied, "exact Deployment Manager lifecycle authority is required")
	}
	return nil
}

// caller is Deployment Manager, or a person that check accepts. Each sees only
// their own instances here.
func caller(ctx context.Context, check func(context.Context) (string, error)) (rental.Actor, error) {
	if _, err := authn.RequireService(ctx); err == nil {
		return rental.Actor{Owner: ownership.DeploymentManager, Service: true}, requireLifecycle(ctx)
	}
	owner, err := check(ctx)
	return rental.Actor{Owner: owner}, err
}

func stableKey(raw string) (string, error) {
	key := strings.TrimSpace(raw)
	if len(key) < 16 || len(key) > 128 {
		return "", refused(connect.CodeInvalidArgument, "idempotency_key must contain 16-128 characters")
	}
	return key, nil
}

func (s *service) RequestInstance(ctx context.Context, req *connect.Request[instancev1.RequestInstanceRequest]) (*connect.Response[instancev1.RequestInstanceResponse], error) {
	owner, err := ownership.Owner(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	m := req.Msg
	if claimed := m.GetRequestedBy(); claimed != "" && claimed != owner {
		return nil, refused(connect.CodePermissionDenied, "requested_by must match the verified owner")
	}
	if m.GetProvider() == "" || m.GetRegion() == "" || m.GetSize() == "" || strings.TrimSpace(m.GetIdempotencyKey()) == "" {
		return nil, refused(connect.CodeInvalidArgument, "provider, region, size and idempotency_key are required")
	}
	if _, err := s.engine.Providers.Get(m.GetProvider()); err != nil {
		return nil, refused(connect.CodeInvalidArgument, "provider is unavailable")
	}
	lifetime := time.Duration(m.GetLifetimeSeconds()) * time.Second
	if lifetime <= 0 {
		lifetime = time.Hour
	}
	spec := provider.Spec{Region: m.GetRegion(), Size: m.GetSize(), Image: m.GetImage(), Memory: m.GetMemory(), CPUs: int(m.GetCpus()), SSHUser: m.GetSshUser(), SSHPort: int(m.GetSshPort()), Profile: m.GetProfile(), SSHAuthorizedKey: m.GetSshAuthorizedKey()}
	facts := proto.Clone(m).(*instancev1.RequestInstanceRequest)
	facts.RequestedBy = ""
	raw, err := proto.MarshalOptions{Deterministic: true}.Marshal(facts)
	if err != nil {
		return nil, refused(connect.CodeInvalidArgument, "the request cannot be read")
	}
	r, err := s.engine.Order(ctx, rental.Order{Key: strings.TrimSpace(m.GetIdempotencyKey()), Digest: digest(raw), Owner: owner, Provider: m.GetProvider(), Purpose: rental.ForService, Name: m.GetSize(), Spec: spec, Lifetime: lifetime})
	if err != nil {
		return nil, rental.Answered(err)
	}
	if r.ServerID == "" {
		return nil, unclear()
	}
	return connect.NewResponse(&instancev1.RequestInstanceResponse{Instance: s.instance(r)}), nil
}

func unclear() error {
	return refused(connect.CodeUnavailable, "the provider has not said whether it made this server. Ask again with the same key. It is never ordered twice")
}

func (s *service) ListInstances(ctx context.Context, _ *connect.Request[instancev1.ListInstancesRequest]) (*connect.Response[instancev1.ListInstancesResponse], error) {
	owner, err := ownership.Human(ctx)
	if err != nil {
		return nil, err
	}
	list, err := s.engine.Rentals(ctx, rental.Actor{Owner: owner}, true)
	if err != nil {
		return nil, rental.Answered(err)
	}
	out := &instancev1.ListInstancesResponse{}
	for _, r := range list {
		out.Instances = append(out.Instances, s.instance(r))
	}
	return connect.NewResponse(out), nil
}

func (s *service) GetInstance(ctx context.Context, req *connect.Request[instancev1.GetInstanceRequest]) (*connect.Response[instancev1.GetInstanceResponse], error) {
	who, err := caller(ctx, ownership.Human)
	if err != nil {
		return nil, err
	}
	r, err := s.engine.Rental(ctx, who, req.Msg.GetId())
	if err != nil {
		return nil, rental.Answered(err)
	}
	out := connect.NewResponse(&instancev1.GetInstanceResponse{Instance: s.instance(r)})
	out.Header().Set("Cache-Control", "private, no-store")
	// The lifecycle owner must also see pending retirement before it hands
	// a running server to a deployment. Only the human owner can review it.
	if ending := release(r); ending.State != instancev1.ReleaseState_RELEASE_STATE_UNSPECIFIED {
		out.Msg.ReleaseReceipt = ending
	} else if !who.Service {
		if writer, err := ownership.Owner(ctx, req.Header()); err == nil && writer == who.Owner {
			out.Msg.ReleaseReview = releaseReview(r)
		}
	}
	return out, nil
}

func (s *service) GetSpendReceipt(ctx context.Context, req *connect.Request[instancev1.GetSpendReceiptRequest]) (*connect.Response[instancev1.GetSpendReceiptResponse], error) {
	who, err := caller(ctx, ownership.Human)
	if err != nil {
		return nil, err
	}
	receipt, err := s.spend(ctx, who.Owner, req.Msg.GetIdempotencyKey())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&instancev1.GetSpendReceiptResponse{Receipt: spendProto(receipt)}), nil
}

func (s *service) spend(ctx context.Context, owner, rawKey string) (rental.SpendReceipt, error) {
	key := strings.TrimSpace(rawKey)
	if key == "" {
		return rental.SpendReceipt{}, refused(connect.CodeInvalidArgument, "idempotency key is required")
	}
	receipt, err := s.engine.Spend(ctx, key)
	if err == nil && receipt.Owner != owner {
		err = rental.ErrNotFound
	}
	return receipt, rental.Answered(err)
}

func (s *service) DestroyInstance(ctx context.Context, req *connect.Request[instancev1.DestroyInstanceRequest]) (*connect.Response[instancev1.DestroyInstanceResponse], error) {
	who, err := caller(ctx, func(ctx context.Context) (string, error) { return ownership.Owner(ctx, req.Header()) })
	if err != nil {
		return nil, err
	}
	key, err := stableKey(req.Msg.GetIdempotencyKey())
	if err != nil {
		return nil, err
	}
	r, err := s.engine.Rental(ctx, who, req.Msg.GetId())
	if err != nil {
		return nil, rental.Answered(err)
	}
	if review := req.Msg.GetReleaseReview(); review != "" && review != releaseReview(r) {
		// The end changes the computer itself. A retry of the same key may still
		// read its receipt, and a new key needs a new look.
		if op, err := s.engine.OrderOperation(ctx, key); err != nil || op.RentalID != r.ID || op.Owner != who.Owner {
			return nil, refused(connect.CodeFailedPrecondition, "release target changed, review the current instance")
		}
	}
	op, r, err := s.engine.EndByKey(ctx, who, key, r.ID)
	if err != nil {
		return nil, rental.Answered(err)
	}
	return connect.NewResponse(&instancev1.DestroyInstanceResponse{Instance: s.instance(r), Receipt: releaseByKey(op, r)}), nil
}

func (s *service) GetDestroyReceipt(ctx context.Context, req *connect.Request[instancev1.GetDestroyReceiptRequest]) (*connect.Response[instancev1.GetDestroyReceiptResponse], error) {
	who, err := caller(ctx, ownership.Human)
	if err != nil {
		return nil, err
	}
	key := strings.TrimSpace(req.Msg.GetIdempotencyKey())
	if key == "" {
		return nil, refused(connect.CodeInvalidArgument, "idempotency_key is required")
	}
	op, err := s.engine.OrderOperation(ctx, key)
	if err != nil {
		return nil, rental.Answered(err)
	}
	if op.Owner != who.Owner {
		return nil, refused(connect.CodePermissionDenied, "release requires the instance owner")
	}
	// "Not found" lets the caller send a first release. Whatever else is wrong
	// here must never read like that.
	r, err := s.engine.Rental(ctx, who, op.RentalID)
	if err != nil || op.Change.GetEndNow() == nil {
		return nil, refused(connect.CodeFailedPrecondition, "this key does not belong to a release that can be read")
	}
	return connect.NewResponse(&instancev1.GetDestroyReceiptResponse{Receipt: releaseByKey(op, r), Instance: s.instance(r)}), nil
}

func (s *service) SnapshotInstance(ctx context.Context, req *connect.Request[instancev1.SnapshotInstanceRequest]) (*connect.Response[instancev1.SnapshotInstanceResponse], error) {
	r, err := s.onSnapshots(ctx, req.Header(), req.Msg.GetId(), func(p provider.SnapshotResetProvider, server string) error {
		return p.Snapshot(ctx, server, req.Msg.GetName())
	})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&instancev1.SnapshotInstanceResponse{Instance: s.instance(r)}), nil
}

func (s *service) ResetInstance(ctx context.Context, req *connect.Request[instancev1.ResetInstanceRequest]) (*connect.Response[instancev1.ResetInstanceResponse], error) {
	r, err := s.onSnapshots(ctx, req.Header(), req.Msg.GetId(), func(p provider.SnapshotResetProvider, server string) error {
		return p.Reset(ctx, server, req.Msg.GetName())
	})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&instancev1.ResetInstanceResponse{Instance: s.instance(r)}), nil
}

// onSnapshots runs one test-recovery step on a virtual machine that is on.
func (s *service) onSnapshots(ctx context.Context, header http.Header, id string, do func(provider.SnapshotResetProvider, string) error) (*rental.Rental, error) {
	owner, err := ownership.Owner(ctx, header)
	if err != nil {
		return nil, err
	}
	r, err := s.engine.Rental(ctx, rental.Actor{Owner: owner}, id)
	if err != nil {
		return nil, rental.Answered(err)
	}
	if r.ServerID == "" || r.State.Over() || r.State == rental.Ending || r.State == rental.StillCharging {
		return nil, refused(connect.CodeFailedPrecondition, "this instance is not on")
	}
	from, err := s.engine.Providers.Get(r.Provider)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, plain.New(plain.Of(err, "this provider is not known here")))
	}
	snapshots, ok := from.(provider.SnapshotResetProvider)
	if !ok {
		return nil, refused(connect.CodeUnimplemented, "this provider has no test snapshots")
	}
	if err := do(snapshots, r.ServerID); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, plain.New(plain.Of(err, plain.Fault)))
	}
	return r, nil
}
