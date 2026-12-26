package instance

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	internalinstance "compute-manager/internal/instance"
	"compute-manager/internal/integration"
	internalintent "compute-manager/internal/intent"
	"compute-manager/internal/module"
	"compute-manager/internal/ownership"
	"compute-manager/internal/provider"
	"compute-manager/internal/provider/adoptedvps"
	akashprovider "compute-manager/internal/provider/akash"
	akashclient "compute-manager/internal/provider/akash/client"
	qemuprovider "compute-manager/internal/provider/localqemu"
	"compute-manager/internal/provision"
	"github.com/vrooli/api-core/authn"

	"connectrpc.com/connect"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	instanceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance/instance_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/gorilla/mux"
)

type service struct {
	instanceconnect.UnimplementedInstanceServiceHandler
	mu             sync.Mutex
	provider       provider.Provider
	providers      *provider.Registry
	items          map[string]*instancev1.Instance
	now            func() time.Time
	repo           *internalinstance.Repository
	provisioner    *provision.Service
	reservationIDs map[string]string

	enroller                EnrollmentClient
	firstTouchAuth          authn.Provider
	deploymentLifecycleAuth authn.Provider
	onboardingURL           func(context.Context) (string, error)
}

type bridgeMachineArchiver interface {
	ArchiveMachine(context.Context, string) error
}

func NewModule(p provider.Provider, now func() time.Time) (module.Module, error) {
	return NewModuleWithRepository(p, now, nil)
}

func NewModuleWithRepository(p provider.Provider, now func() time.Time, repo *internalinstance.Repository) (module.Module, error) {
	return NewModuleWithDependencies(p, now, repo, nil)
}

func NewModuleWithDependencies(p provider.Provider, now func() time.Time, repo *internalinstance.Repository, provisioner *provision.Service) (module.Module, error) {
	return NewModuleWithRuntime(p, now, repo, provisioner, nil, nil)
}

func NewModuleWithRuntime(p provider.Provider, now func() time.Time, repo *internalinstance.Repository, provisioner *provision.Service, bootstrap func(context.Context, time.Time) (string, error), enroller EnrollmentClient) (module.Module, error) {
	return NewModuleWithRuntimeProviders(provider.NewRegistry(p), now, repo, provisioner, bootstrap, enroller)
}

func NewModuleWithRuntimeProviders(registry *provider.Registry, now func() time.Time, repo *internalinstance.Repository, provisioner *provision.Service, bootstrap func(context.Context, time.Time) (string, error), enroller EnrollmentClient) (module.Module, error) {
	return NewModuleWithRuntimeProvidersAndFirstTouchAuth(registry, now, repo, provisioner, bootstrap, enroller, nil, nil)
}

func NewModuleWithRuntimeProvidersAndFirstTouchAuth(registry *provider.Registry, now func() time.Time, repo *internalinstance.Repository, provisioner *provision.Service, bootstrap func(context.Context, time.Time) (string, error), enroller EnrollmentClient, firstTouchAuth authn.Provider, onboardingURL func(context.Context) (string, error),
) (module.Module, error) {
	return NewModuleWithRuntimeProvidersAndLifecycleAuth(registry, now, repo, provisioner, bootstrap, enroller, firstTouchAuth, onboardingURL, nil)
}

func NewModuleWithRuntimeProvidersAndLifecycleAuth(registry *provider.Registry, now func() time.Time, repo *internalinstance.Repository, provisioner *provision.Service, bootstrap func(context.Context, time.Time) (string, error), enroller EnrollmentClient, firstTouchAuth authn.Provider, onboardingURL func(context.Context) (string, error), deploymentLifecycleAuth authn.Provider,
) (module.Module, error) {
	if registry == nil {
		return module.Module{}, errors.New("instance provider registry is required")
	}
	p, err := registry.Primary()
	if err != nil {
		// Test and embedded callers may register a provider under another name.
		return module.Module{}, err
	}
	if now == nil {
		now = time.Now
	}
	if provisioner != nil && bootstrap != nil {
		runtime := *provisioner
		runtime.Bootstrap = bootstrap
		provisioner = &runtime
	}
	s := &service{provider: p, providers: registry, items: make(map[string]*instancev1.Instance), reservationIDs: make(map[string]string), now: now, repo: repo, provisioner: provisioner, enroller: enroller, firstTouchAuth: firstTouchAuth, deploymentLifecycleAuth: deploymentLifecycleAuth, onboardingURL: onboardingURL}
	path, handler := instanceconnect.NewInstanceServiceHandler(s)
	return module.Module{Name: "instance", Mount: func(r *mux.Router) {
		firstTouchPath := instanceconnect.InstanceServiceSubmitAdoptionCredentialProcedure
		if firstTouchAuth == nil {
			r.Path(firstTouchPath).Handler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				http.Error(w, "first-touch authorization is unavailable", http.StatusServiceUnavailable)
			}))
		} else {
			r.Path(firstTouchPath).Handler(authn.Middleware(authn.Config{Providers: []authn.Provider{firstTouchAuth}})(handler))
		}
		for _, protectedPath := range []string{instanceconnect.InstanceServiceAcquireInstanceProcedure, instanceconnect.InstanceServiceGetAcquireReceiptProcedure, instanceconnect.InstanceServiceEnrollInstanceProcedure, instanceconnect.InstanceServiceGetEnrollmentReceiptProcedure, instanceconnect.InstanceServiceRequestRenewalProcedure, instanceconnect.InstanceServiceGetRenewalReceiptProcedure} {
			if deploymentLifecycleAuth == nil {
				r.Path(protectedPath).Handler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					http.Error(w, "deployment lifecycle authorization is unavailable", http.StatusServiceUnavailable)
				}))
			} else {
				r.Path(protectedPath).Handler(authn.Middleware(authn.Config{Providers: []authn.Provider{deploymentLifecycleAuth}})(handler))
			}
		}
		// Lifecycle JWTs have a dedicated audience. Human requests retain the
		// principal verified by the outer server middleware.
		if deploymentLifecycleAuth != nil {
			lifecycle := authn.Middleware(authn.Config{Providers: []authn.Provider{deploymentLifecycleAuth}})(handler)
			for _, route := range []string{instanceconnect.InstanceServiceGetInstanceProcedure, instanceconnect.InstanceServiceGetSpendReceiptProcedure, instanceconnect.InstanceServiceDestroyInstanceProcedure, instanceconnect.InstanceServiceGetDestroyReceiptProcedure} {
				r.Path(route).HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if _, err := authn.RequireHuman(r.Context()); err != nil && r.Header.Get("Authorization") != "" && r.Header.Get("X-Vrooli-Local-Session") == "" && r.Header.Get("Cf-Access-Jwt-Assertion") == "" {
						lifecycle.ServeHTTP(w, r)
						return
					}
					handler.ServeHTTP(w, r)
				})
			}
		}
		r.PathPrefix(path).Handler(handler)
	}, Endpoints: Endpoints}, nil
}

func (s *service) providerFor(name string) (provider.Provider, error) {
	if strings.TrimSpace(name) == "" {
		return s.provider, nil
	}
	return s.providers.Get(name)
}

func (s *service) RequestInstance(ctx context.Context, req *connect.Request[instancev1.RequestInstanceRequest]) (*connect.Response[instancev1.RequestInstanceResponse], error) {
	owner, err := ownership.HumanWriter(ctx)
	if err != nil {
		return nil, err
	}
	// A legacy requester label may assert the authenticated owner, never select it.
	if claimed := req.Msg.GetRequestedBy(); claimed != "" && claimed != owner {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("requested_by must match the verified owner"))
	}
	selected, err := s.providerFor(req.Msg.GetProvider())
	if err != nil || selected == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("provider is unavailable"))
	}
	var confirmation *provision.Confirmation
	if provision.DirectCloud(selected.Name()) {
		review, err := s.reviewCloud(ctx, req.Header(), req.Msg, owner)
		if connect.CodeOf(err) == connect.CodeFailedPrecondition {
			return nil, s.changedReviewError(ctx, owner, req.Msg.GetIdempotencyKey())
		}
		if err != nil {
			return nil, err
		}
		if review.Digest == "" || review.Digest != req.Msg.ReviewDigest {
			return nil, s.changedReviewError(ctx, owner, req.Msg.GetIdempotencyKey())
		}
		confirmation = &provision.Confirmation{Seconds: req.Msg.LifetimeSeconds, Digest: review.Digest}
	} else if req.Msg.ReviewDigest != "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("review digest requires the reviewed cloud provider"))
	}
	return s.requestInstance(ctx, req, owner, true, confirmation)
}

func (s *service) requestInstance(ctx context.Context, req *connect.Request[instancev1.RequestInstanceRequest], owner string, enroll bool, confirmation *provision.Confirmation) (*connect.Response[instancev1.RequestInstanceResponse], error) {
	if req.Msg.GetSize() == "" || req.Msg.GetRegion() == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("region and size are required"))
	}
	spec := provider.Spec{Region: req.Msg.GetRegion(), Size: req.Msg.GetSize(), Image: req.Msg.GetImage(), Memory: req.Msg.GetMemory(), CPUs: int(req.Msg.GetCpus()), SSHUser: req.Msg.GetSshUser(), SSHPort: int(req.Msg.GetSshPort()), Profile: req.Msg.GetProfile(), SSHAuthorizedKey: req.Msg.GetSshAuthorizedKey()}
	requestedLifetime := time.Duration(req.Msg.GetLifetimeSeconds()) * time.Second
	if requestedLifetime <= 0 {
		requestedLifetime = time.Hour
	}
	expiresAt := s.now().UTC().Add(requestedLifetime)
	spec.Tags = map[string]string{
		"vrooli-managed": "compute-manager",
		"vrooli-tenant":  owner,
		"vrooli-expiry":  expiresAt.Format(time.RFC3339Nano),
		"vrooli-request": req.Msg.GetIdempotencyKey(),
	}

	selected, err := s.providerFor(req.Msg.GetProvider())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if selected.Name() == "local-qemu" {
		if err := qemuprovider.ValidateAuthorizedPublicKey(spec.SSHAuthorizedKey); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
	}
	if selected.Name() == akashprovider.Name {
		if err := bindAkashBid(req.Msg, &spec); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		spec.Tags["akash-lifetime-seconds"] = strconv.FormatInt(int64(requestedLifetime/time.Second), 10)
	} else if hasAkashBid(req.Msg) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("Akash selected-bid fields are valid only for the Akash provider"))
	}
	if s.provisioner == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("spend admission is not configured; provider calls are disabled"))
	}
	if selected.Name() == akashprovider.Name && s.provisioner.Intents.Store != nil {
		existing, lookupErr := s.provisioner.Intents.Store.GetByIDOrKey(ctx, strings.TrimSpace(req.Msg.GetIdempotencyKey()))
		if lookupErr == nil {
			return s.replayAkashRequest(ctx, existing, selected, req.Msg, spec)
		}
		if !errors.Is(lookupErr, internalintent.ErrNotFound) {
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("Akash intent readback is unavailable"))
		}
	}
	var created provider.Instance
	reservationID := ""
	if s.provisioner != nil {
		amount := requestedLifetime.Minutes()
		purchase := internalintent.Request{IdempotencyKey: req.Msg.GetIdempotencyKey(), RequestedBy: owner, Provider: selected.Name(), Spec: spec, Enroll: enroll}
		var record internalintent.Record
		var instance provider.Instance
		var provisionErr error
		if confirmation != nil {
			record, instance, provisionErr = s.provisioner.CreateReviewed(ctx, purchase, *confirmation, selected)
		} else {
			record, instance, provisionErr = s.provisioner.CreateWithProvider(ctx, purchase, amount, selected)
		}
		if errors.Is(provisionErr, provision.ErrReviewChanged) {
			return nil, s.changedReviewError(ctx, owner, req.Msg.GetIdempotencyKey())
		}
		if provisionErr != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, provisionErr)
		}
		created = instance
		reservationID = record.ReservationID
		if created.ID == "" && record.InstanceID != "" {
			created, err = selected.Describe(ctx, record.InstanceID)
		}
	}
	if selected.Name() == akashprovider.Name {
		// A lease record is not yet a Bridge-enrolled host. Keep acquisition and
		// target enrollment as distinct lifecycle steps for the CD6 consumer.
		enroll = false
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	now := s.now().UTC()
	item := &instancev1.Instance{Id: created.ID, Provider: selected.Name(), ProviderInstanceId: created.ID, State: instancev1.InstanceState_INSTANCE_STATE_RUNNING, Region: created.Region, Size: created.Size, Image: created.Image, Address: created.Address, SshUser: created.SSHUser, SshPort: int32(created.SSHPort), SpendIdempotencyKey: strings.TrimSpace(req.Msg.GetIdempotencyKey()), CreatedAt: timestamppb.New(created.CreatedAt), RunningAt: timestamppb.New(now)}
	item.Tenant = owner
	item.ExpiresAt = timestamppb.New(expiresAt)
	if reservationID != "" {
		s.mu.Lock()
		s.reservationIDs[item.Id] = reservationID
		s.mu.Unlock()
	}
	// Persist the exact provider target and admission binding before any Bridge
	// effect. Legacy RequestInstance still performs its historical enrollment
	// inline, but a restart can now recover the owner record first.
	s.mu.Lock()
	s.items[item.Id] = item
	s.mu.Unlock()
	// Cloud fulfillment already committed the original record. Rewriting it
	// here could undo a concurrent release or an enrollment retry.
	if s.repo != nil && !(provision.DirectCloud(selected.Name()) && s.provisioner != nil) {
		persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := s.repo.Save(persist, s.toRecord(item)); err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.New("provider instance exists but its Compute Manager record could not be persisted"))
		}
	}
	if enroll && item.Address != "" && selected.Name() != "local-qemu" {
		if s.repo != nil {
			record := s.toRecord(item)
			if err := s.enqueueEnrollment(ctx, record); err != nil {
				return nil, connect.NewError(connect.CodeInternal, errors.New("instance exists but enrollment was interrupted. Check the original instance before retrying"))
			}
			current, err := s.repo.Get(ctx, item.Id)
			if err != nil || current.Tenant != owner || current.ProviderInstanceID != item.ProviderInstanceId || current.Provider != item.Provider {
				return nil, connect.NewError(connect.CodeAborted, errors.New("instance changed during enrollment"))
			}
			item = fromRecord(current)
		} else if s.enroller != nil {
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("durable instance storage is required for Bridge enrollment"))
		}
	}
	return connect.NewResponse(&instancev1.RequestInstanceResponse{Instance: item}), nil
}

func hasAkashBid(req *instancev1.RequestInstanceRequest) bool {
	return req.GetAkashDseq() != "" || req.GetAkashGseq() != 0 || req.GetAkashOseq() != 0 || req.GetAkashBidProvider() != "" || req.GetAkashRateAmount() != "" || req.GetAkashRateDenom() != ""
}

func bindAkashBid(req *instancev1.RequestInstanceRequest, spec *provider.Spec) error {
	if len(strings.TrimSpace(req.GetIdempotencyKey())) < 16 {
		return errors.New("Akash lease intent requires a stable idempotency key of at least 16 characters")
	}
	if req.GetRegion() != akashclient.NetworkSandbox2 || req.GetSize() != "lease" {
		return errors.New("Akash lease requests require region sandbox-2 and size lease")
	}
	dseq := strings.TrimSpace(req.GetAkashDseq())
	gseq, oseq := req.GetAkashGseq(), req.GetAkashOseq()
	providerAddress := strings.TrimSpace(req.GetAkashBidProvider())
	rate := akashclient.Rate{Amount: strings.TrimSpace(req.GetAkashRateAmount()), Denom: strings.TrimSpace(req.GetAkashRateDenom())}
	if dseq == "" || gseq == 0 || oseq == 0 || providerAddress == "" {
		return errors.New("Akash lease requires the complete selected bid tuple: dseq, gseq, oseq, and provider")
	}
	if _, err := strconv.ParseUint(dseq, 10, 64); err != nil {
		return errors.New("Akash dseq must be an unsigned decimal integer")
	}
	if err := rate.Validate(); err != nil {
		return fmt.Errorf("Akash exact bid rate is required: %w", err)
	}
	spec.Tags["akash-dseq"] = dseq
	spec.Tags["akash-gseq"] = strconv.FormatUint(uint64(gseq), 10)
	spec.Tags["akash-oseq"] = strconv.FormatUint(uint64(oseq), 10)
	spec.Tags["akash-provider"] = providerAddress
	spec.Tags["akash-rate-amount"] = rate.Amount
	spec.Tags["akash-rate-denom"] = rate.Denom
	return nil
}

func (s *service) replayAkashRequest(ctx context.Context, record internalintent.Record, selected provider.Provider, req *instancev1.RequestInstanceRequest, spec provider.Spec) (*connect.Response[instancev1.RequestInstanceResponse], error) {
	refuseRebind := func() (*connect.Response[instancev1.RequestInstanceResponse], error) {
		return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("Akash idempotency key is bound to different owner, bid tuple, rate, or request facts"))
	}
	facts, _ := record.Spec["akash_lease"].(map[string]any)
	if record.IdempotencyKey != req.GetIdempotencyKey() || record.Provider != akashprovider.Name || record.RequestedBy != spec.Tags["vrooli-tenant"] || record.Spec["region"] != spec.Region || record.Spec["size"] != spec.Size || record.Spec["image"] != spec.Image || facts == nil {
		return refuseRebind()
	}
	for key, value := range map[string]string{
		"dseq": spec.Tags["akash-dseq"], "gseq": spec.Tags["akash-gseq"], "oseq": spec.Tags["akash-oseq"],
		"provider": spec.Tags["akash-provider"], "rate_amount": spec.Tags["akash-rate-amount"],
		"rate_denom": spec.Tags["akash-rate-denom"], "lifetime_seconds": spec.Tags["akash-lifetime-seconds"],
	} {
		if facts[key] != value {
			return refuseRebind()
		}
	}
	if record.State == internalintent.StateOpen {
		if _, err := s.provisioner.Intents.RecoverOpen(ctx); err != nil {
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("Akash exact lease recovery is unavailable; create will not be repeated"))
		}
		var err error
		record, err = s.provisioner.Intents.Store.GetByIDOrKey(ctx, record.IdempotencyKey)
		if err != nil {
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("Akash intent readback after recovery is unavailable"))
		}
	}
	if record.State == internalintent.StateRefused {
		reason := "Akash admission was durably refused; create was not attempted"
		if receipt, err := s.provisioner.GetSpendReceipt(ctx, record.IdempotencyKey); err == nil {
			if receipt.AdmissionReason != "" {
				reason += ": " + receipt.AdmissionReason
			} else if receipt.QuoteReason != "" {
				reason += ": " + receipt.QuoteReason
			}
		}
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New(reason))
	}
	if record.State != internalintent.StateFulfilled || record.InstanceID == "" {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("Akash request outcome remains ambiguous; exact recovery is required and create will not be repeated"))
	}
	receipt, err := s.provisioner.GetSpendReceipt(ctx, record.IdempotencyKey)
	if err != nil || receipt.Decision != "approved" || receipt.RequestState != string(internalintent.StateFulfilled) || receipt.InstanceID != record.InstanceID {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("Akash replay is missing an approved spend receipt for the exact instance"))
	}
	if err := s.provisioner.ValidateAkashQuoteReplay(ctx, record, receipt); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("Akash replay quote no longer matches its fresh persisted source and conversion facts"))
	}
	if s.repo == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("Akash instance readback is unavailable"))
	}
	stored, err := s.repo.Get(ctx, record.InstanceID)
	if err == nil {
		if stored.Provider != akashprovider.Name || stored.Tenant != record.RequestedBy || stored.SpendIdempotencyKey != record.IdempotencyKey {
			return refuseRebind()
		}
		item := fromRecord(stored)
		s.mu.Lock()
		s.items[item.Id] = item
		s.mu.Unlock()
		return connect.NewResponse(&instancev1.RequestInstanceResponse{Instance: item}), nil
	}
	created, err := selected.Describe(ctx, record.InstanceID)
	if err != nil || created.ID != record.InstanceID || created.Tags["vrooli-intent-id"] != record.ID {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("Akash exact lease target could not be read back from the persisted intent"))
	}
	lifetimeSeconds, parseErr := strconv.ParseInt(fmt.Sprint(facts["lifetime_seconds"]), 10, 64)
	if parseErr != nil || lifetimeSeconds <= 0 {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("Akash intent has no valid persisted lifetime"))
	}
	now := s.now().UTC()
	item := &instancev1.Instance{Id: created.ID, Provider: akashprovider.Name, ProviderInstanceId: created.ID, State: instancev1.InstanceState_INSTANCE_STATE_RUNNING, Region: created.Region, Size: created.Size, Image: created.Image, Address: created.Address, SshUser: created.SSHUser, SshPort: int32(created.SSHPort), Tenant: record.RequestedBy, SpendIdempotencyKey: record.IdempotencyKey, CreatedAt: timestamppb.New(created.CreatedAt), RunningAt: timestamppb.New(now), ExpiresAt: timestamppb.New(record.CreatedAt.Add(time.Duration(lifetimeSeconds) * time.Second))}
	if err := s.repo.Save(ctx, s.toRecord(item)); err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("recovered Akash target could not be persisted"))
	}
	s.mu.Lock()
	s.items[item.Id] = item
	s.mu.Unlock()
	return connect.NewResponse(&instancev1.RequestInstanceResponse{Instance: item}), nil
}

const (
	deploymentLifecycleSubject  = "service:deployment-manager-compute-lifecycle"
	deploymentLifecycleAudience = "scenario-authenticator:compute-manager-deployment-lifecycle"
	deploymentLifecycleScope    = "compute-manager:deployment-lifecycle"
)

func (s *service) requireDeploymentLifecycle(ctx context.Context) error {
	principal, err := authn.RequireService(ctx)
	if err != nil || !principal.Verified || principal.Subject != deploymentLifecycleSubject || principal.Audience != deploymentLifecycleAudience || len(principal.Scopes) != 1 || principal.Scopes[0] != deploymentLifecycleScope {
		return connect.NewError(connect.CodePermissionDenied, errors.New("exact Deployment Manager lifecycle authority is required"))
	}
	if s.deploymentLifecycleAuth == nil {
		return connect.NewError(connect.CodeUnavailable, errors.New("deployment lifecycle authorization is unavailable"))
	}
	if _, err := authn.RequireCapability(ctx, deploymentLifecycleScope); err != nil {
		return connect.NewError(connect.CodePermissionDenied, errors.New("Deployment Manager lifecycle capability is required"))
	}
	return nil
}

func (s *service) instanceOwner(ctx context.Context, human func(context.Context) (string, error)) (string, error) {
	if _, err := authn.RequireService(ctx); err == nil {
		if err := s.requireDeploymentLifecycle(ctx); err != nil {
			return "", err
		}
		return ownership.DeploymentManager, nil
	}
	return human(ctx)
}

type acquisitionFingerprint struct {
	Profile, Region string
	LifetimeSeconds int64
}

func requestDigest(value any) string {
	raw, _ := json.Marshal(value)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func (s *service) AcquireInstance(ctx context.Context, req *connect.Request[instancev1.AcquireInstanceRequest]) (*connect.Response[instancev1.AcquireInstanceResponse], error) {
	if err := s.requireDeploymentLifecycle(ctx); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("acquire request is required"))
	}
	key := strings.TrimSpace(req.Msg.GetIdempotencyKey())
	profile, region := strings.TrimSpace(req.Msg.GetProfileId()), strings.ToLower(strings.TrimSpace(req.Msg.GetRegion()))
	lifetime := req.Msg.GetLifetimeSeconds()
	if len(key) < 16 || len(key) > 128 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("idempotency_key must contain 16-128 characters"))
	}
	if profile != "web-console/staging" || (region != "nbg1" && region != "fsn1") {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("only the approved web-console/staging CX23 profile in nbg1 or fsn1 is supported"))
	}
	if lifetime <= 0 {
		lifetime = int64((24 * time.Hour) / time.Second)
	}
	if s.repo == nil || s.provisioner == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("durable acquisition and spend admission are required"))
	}
	digest := requestDigest(acquisitionFingerprint{Profile: profile, Region: region, LifetimeSeconds: lifetime})
	var storedDigest, instanceID, state string
	err := s.repo.DB.QueryRowContext(ctx, `SELECT request_digest,instance_id,state FROM managed_acquisitions WHERE idempotency_key=?`, key).Scan(&storedDigest, &instanceID, &state)
	if err == nil {
		if storedDigest != digest {
			return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("acquisition idempotency key is bound to different request facts"))
		}
		if state == "acquired" && instanceID != "" {
			return s.acquireReceipt(ctx, key, instanceID)
		}
		// A row is written before the provider call. Never issue a second create
		// for an incomplete key; receipt/readback reconciliation is required.
		if recoveredID, recoverErr := s.recoverAcquisition(ctx, key, region); recoverErr == nil && recoveredID != "" {
			_, err = s.repo.DB.ExecContext(ctx, `UPDATE managed_acquisitions SET instance_id=?,state='acquired',reason='',updated_at=? WHERE idempotency_key=?`, recoveredID, s.now().UTC().Format(time.RFC3339Nano), key)
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, errors.New("recovered acquisition could not be persisted"))
			}
			return s.acquireReceipt(ctx, key, recoveredID)
		}
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("acquisition outcome is ambiguous; readback is required and create will not be repeated"))
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, connect.NewError(connect.CodeInternal, errors.New("acquisition receipt lookup failed"))
	}
	now := s.now().UTC().Format(time.RFC3339Nano)
	if _, err := s.repo.DB.ExecContext(ctx, `INSERT INTO managed_acquisitions(idempotency_key,request_digest,state,created_at,updated_at) VALUES(?,?,'acquiring',?,?)`, key, digest, now, now); err != nil {
		return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("acquisition key is already in use"))
	}
	request := connect.NewRequest(&instancev1.RequestInstanceRequest{IdempotencyKey: key, Provider: "hetzner", Region: region, Size: "cx23", Image: "ubuntu-24.04", LifetimeSeconds: lifetime, SshUser: "root"})
	created, err := s.requestInstance(ctx, request, "deployment-manager", false, nil)
	if err != nil {
		if !s.hasManagedIntent(ctx, key) {
			return nil, err
		}
		if receipt, receiptErr := s.provisioner.GetSpendReceipt(ctx, key); receiptErr == nil && (receipt.Decision != "approved" || receipt.RequestState == "refused") {
			reason := strings.TrimSpace(receipt.AdmissionReason)
			if reason == "" {
				reason = strings.TrimSpace(receipt.QuoteReason)
			}
			_, _ = s.repo.DB.ExecContext(ctx, `UPDATE managed_acquisitions SET state='blocked',reason=?,updated_at=? WHERE idempotency_key=? AND request_digest=?`, reason, s.now().UTC().Format(time.RFC3339Nano), key, digest)
		}
		return nil, err
	}
	instanceID = created.Msg.GetInstance().GetId()
	if _, err := s.repo.DB.ExecContext(ctx, `UPDATE managed_acquisitions SET instance_id=?,state='acquired',updated_at=? WHERE idempotency_key=? AND request_digest=?`, instanceID, s.now().UTC().Format(time.RFC3339Nano), key, digest); err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("acquired instance could not be bound to its idempotency receipt"))
	}
	return s.acquireReceipt(ctx, key, instanceID)
}

func (s *service) acquireReceipt(ctx context.Context, key, instanceID string) (*connect.Response[instancev1.AcquireInstanceResponse], error) {
	instanceResp, err := s.GetInstance(ctx, connect.NewRequest(&instancev1.GetInstanceRequest{Id: instanceID}))
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("persisted acquired instance is unavailable"))
	}
	receiptResp, err := s.GetSpendReceipt(ctx, connect.NewRequest(&instancev1.GetSpendReceiptRequest{IdempotencyKey: key}))
	if err != nil || receiptResp.Msg.GetReceipt().GetInstanceId() != instanceID || receiptResp.Msg.GetReceipt().GetAdmissionDecision() != "approved" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("stored spend admission does not prove this exact acquired instance"))
	}
	return connect.NewResponse(&instancev1.AcquireInstanceResponse{Instance: instanceResp.Msg.GetInstance(), SpendReceipt: receiptResp.Msg.GetReceipt()}), nil
}

func (s *service) hasManagedIntent(ctx context.Context, key string) bool {
	if s.provisioner == nil || s.provisioner.Intents.Store == nil {
		return false
	}
	binding, err := s.provisioner.Intents.Store.GetByIDOrKey(ctx, key)
	return err == nil && binding.IdempotencyKey == key && binding.RequestedBy == "deployment-manager" && binding.Provider == "hetzner"
}

func (s *service) recoverAcquisition(ctx context.Context, key, region string) (string, error) {
	if !s.hasManagedIntent(ctx, key) {
		return "", errors.New("matching managed intent not found")
	}
	// Provider List is a read-only reconciliation of the already-durable
	// intent tag. It may complete an interrupted create, but never repeats it.
	if _, err := s.provisioner.Intents.RecoverOpen(ctx); err != nil {
		return "", err
	}
	receipt, err := s.provisioner.GetSpendReceipt(ctx, key)
	if err != nil || receipt.Decision != "approved" || receipt.Provider != "hetzner" || receipt.Region != region || receipt.Size != "cx23" {
		return "", errors.New("matching approved receipt not found")
	}
	if receipt.InstanceID == "" {
		return "", errors.New("receipt has no provider instance reference")
	}
	// Intent fulfillment commits the original deadline and hold. Rebuilding
	// the record from a fresh Describe would silently extend the rental.
	item, err := s.repo.Get(ctx, receipt.InstanceID)
	if err != nil || item.Provider != "hetzner" || item.ProviderInstanceID != receipt.InstanceID || item.SpendIdempotencyKey != key || item.Tenant != "deployment-manager" || item.ReservationID == "" || item.ExpiresAt.IsZero() {
		return "", errors.New("matching expiring rental unavailable")
	}
	return item.ID, nil
}

type enrollmentFingerprint struct{ AcquisitionKey, InstanceID string }

func (s *service) EnrollInstance(ctx context.Context, req *connect.Request[instancev1.EnrollInstanceRequest]) (*connect.Response[instancev1.EnrollInstanceResponse], error) {
	if err := s.requireDeploymentLifecycle(ctx); err != nil {
		return nil, err
	}
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("enrollment request is required"))
	}
	key := strings.TrimSpace(req.Msg.GetIdempotencyKey())
	acquireKey, instanceID := strings.TrimSpace(req.Msg.GetAcquisitionIdempotencyKey()), strings.TrimSpace(req.Msg.GetInstanceId())
	if len(key) < 16 || len(key) > 128 || acquireKey == "" || instanceID == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("idempotency key, acquisition key, and instance ID are required"))
	}
	if s.repo == nil || s.provisioner == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("enrollment receipt and spend admission storage are unavailable"))
	}
	var boundID, acquisitionState string
	if err := s.repo.DB.QueryRowContext(ctx, `SELECT instance_id,state FROM managed_acquisitions WHERE idempotency_key=?`, acquireKey).Scan(&boundID, &acquisitionState); err != nil || acquisitionState != "acquired" || boundID != instanceID {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("enrollment requires the exact durably acquired instance and receipt"))
	}
	spendReceipt, receiptErr := s.provisioner.GetSpendReceipt(ctx, acquireKey)
	if receiptErr != nil || spendReceipt.Decision != "approved" || spendReceipt.RequestState != "fulfilled" || spendReceipt.InstanceID != instanceID {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("enrollment requires the matching fulfilled spend admission receipt"))
	}
	item, err := s.loadInstance(ctx, instanceID)
	if err != nil || item.SpendIdempotencyKey != acquireKey {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("persisted target does not match the acquisition receipt or is already enrolled"))
	}
	digest := requestDigest(enrollmentFingerprint{AcquisitionKey: acquireKey, InstanceID: instanceID})
	var oldDigest string
	err = s.repo.DB.QueryRowContext(ctx, `SELECT request_digest FROM managed_enrollments WHERE idempotency_key=?`, key).Scan(&oldDigest)
	if err == nil && oldDigest != digest {
		return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("enrollment key is bound to different target facts"))
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, connect.NewError(connect.CodeInternal, errors.New("enrollment receipt lookup failed"))
	}
	if errors.Is(err, sql.ErrNoRows) {
		if item.BridgeMachineId != "" {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("target already has a Bridge machine under another enrollment receipt"))
		}
		if !s.provisioner.Effects.AllowsMutation(item.Provider) {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("rental enrollment is disabled"))
		}
		now := s.now().UTC().Format(time.RFC3339Nano)
		result, err := s.repo.DB.ExecContext(ctx, `INSERT INTO managed_enrollments(idempotency_key,request_digest,acquisition_idempotency_key,instance_id,state,created_at,updated_at)
		 SELECT ?,?,?,?,'ENROLLING',?,? WHERE NOT EXISTS (SELECT 1 FROM managed_enrollments WHERE instance_id=? OR acquisition_idempotency_key=?)`, key, digest, acquireKey, instanceID, now, now, instanceID, acquireKey)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.New("enrollment claim failed"))
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("use the original enrollment receipt for this acquisition"))
		}
		return s.advanceEnrollment(ctx, key, item, true)
	}
	return s.advanceEnrollment(ctx, key, item, false)
}

func (s *service) advanceEnrollment(ctx context.Context, key string, item *instancev1.Instance, first bool) (*connect.Response[instancev1.EnrollInstanceResponse], error) {
	var state, machineID, opID string
	if err := s.repo.DB.QueryRowContext(ctx, `SELECT upper(state),bridge_machine_id,bridge_operation_id FROM managed_enrollments WHERE idempotency_key=? AND instance_id=? AND acquisition_idempotency_key=?`, key, item.Id, item.SpendIdempotencyKey).Scan(&state, &machineID, &opID); err != nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("enrollment receipt not found"))
	}
	if state == "READY" || state == "BLOCKED" {
		return s.enrollmentResponse(ctx, key, item.Id)
	}
	bridge, ok := s.enroller.(rentalBridge)
	if !ok {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("Bridge enrollment and readback are unavailable"))
	}
	uncertain := func(reason string) (*connect.Response[instancev1.EnrollInstanceResponse], error) {
		return s.setEnrollmentState(ctx, key, item.Id, instancev1.EnrollmentState_ENROLLMENT_STATE_AMBIGUOUS, reason)
	}
	blocked := func() (*connect.Response[instancev1.EnrollInstanceResponse], error) {
		return s.setEnrollmentState(ctx, key, item.Id, instancev1.EnrollmentState_ENROLLMENT_STATE_BLOCKED, "Rental changed, expired, or entered release. Check the original acquisition.")
	}
	target, err := s.repo.Get(ctx, item.Id)
	if err != nil || target.Tenant != "deployment-manager" || target.Provider != "hetzner" || target.Address != item.Address || target.SpendIdempotencyKey != item.SpendIdempotencyKey || !target.CreatedAt.Equal(item.CreatedAt.AsTime()) || target.ProviderInstanceID != item.ProviderInstanceId {
		return blocked()
	}
	active := func() bool {
		ok, err := s.repo.EnrollmentActive(ctx, target, machineID, s.now())
		return err == nil && ok
	}
	if !active() {
		return blocked()
	}
	if machineID == "" {
		machineID, err = bridge.RegisterRental(ctx, target.Address, target.CreatedAt, !first)
		if err != nil || machineID == "" {
			return uncertain("Fresh Bridge identity unconfirmed. Retry reads the original machine only.")
		}
		if _, err = s.repo.DB.ExecContext(ctx, `UPDATE managed_enrollments SET bridge_machine_id=?,updated_at=? WHERE idempotency_key=? AND bridge_machine_id IN ('',?)`, machineID, s.now().UTC().Format(time.RFC3339Nano), key, machineID); err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.New("Bridge machine identity could not be persisted"))
		}
	}
	if opID == "" {
		evidence, found, err := bridge.FindOnboarding(ctx, item.Address, machineID)
		if err != nil {
			return uncertain("Bridge onboarding readback is unavailable")
		}
		if found {
			if !matchesOnboarding(evidence, item.Address, item.SshUser, machineID) {
				return uncertain("Bridge onboarding evidence differs from the rental")
			}
			opID = evidence.OperationID
		} else if first {
			if !active() {
				return blocked()
			}
			opID, err = bridge.StartOnboarding(ctx, item.Address, item.SshUser, machineID)
			if err != nil || opID == "" {
				return uncertain("Bridge onboarding outcome is unknown. Retry reads the original operation only.")
			}
		} else {
			return uncertain("No Bridge onboarding evidence was found. Check the original operation.")
		}
		if _, err := s.repo.DB.ExecContext(ctx, `UPDATE managed_enrollments SET bridge_operation_id=?,updated_at=? WHERE idempotency_key=? AND bridge_machine_id=? AND bridge_operation_id IN ('',?)`, opID, s.now().UTC().Format(time.RFC3339Nano), key, machineID, opID); err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.New("Bridge operation identity could not be persisted"))
		}
	}
	evidence, err := bridge.GetOnboarding(ctx, opID)
	if err != nil || evidence.OperationID != opID || !matchesOnboarding(evidence, item.Address, item.SshUser, machineID) {
		return uncertain("Bridge onboarding evidence did not match the persisted target")
	}
	switch evidence.State {
	case "ONBOARDING_STATE_SUCCEEDED":
		if bound, err := s.repo.BindEnrollment(ctx, target, machineID, s.now()); err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.New("ready Bridge identity could not be persisted"))
		} else if !bound {
			return blocked()
		}
		return s.setEnrollmentState(ctx, key, item.Id, instancev1.EnrollmentState_ENROLLMENT_STATE_READY, "")
	case "ONBOARDING_STATE_FAILED", "ONBOARDING_STATE_CANCELLED":
		return s.setEnrollmentState(ctx, key, item.Id, instancev1.EnrollmentState_ENROLLMENT_STATE_BLOCKED, "Bridge onboarding stopped. Review the operation and rental expiry.")
	}
	return s.setEnrollmentState(ctx, key, item.Id, instancev1.EnrollmentState_ENROLLMENT_STATE_ENROLLING, "Bridge onboarding is still in progress")
}

func (s *service) setEnrollmentState(ctx context.Context, key, instanceID string, state instancev1.EnrollmentState, reason string) (*connect.Response[instancev1.EnrollInstanceResponse], error) {
	_, err := s.repo.DB.ExecContext(ctx, `UPDATE managed_enrollments SET state=?,reason=?,updated_at=? WHERE idempotency_key=? AND upper(state) NOT IN ('READY','BLOCKED')`, enrollmentStateDB(state), reason, s.now().UTC().Format(time.RFC3339Nano), key)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("enrollment state could not be persisted"))
	}
	return s.enrollmentResponse(ctx, key, instanceID)
}

func enrollmentStateDB(state instancev1.EnrollmentState) string {
	return strings.TrimPrefix(state.String(), "ENROLLMENT_STATE_")
}

func (s *service) enrollmentResponse(ctx context.Context, key, instanceID string) (*connect.Response[instancev1.EnrollInstanceResponse], error) {
	response, err := s.GetEnrollmentReceipt(ctx, connect.NewRequest(&instancev1.GetEnrollmentReceiptRequest{IdempotencyKey: key}))
	if err != nil {
		return nil, err
	}
	if response.Msg.GetInstance().GetId() != instanceID {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("enrollment receipt target changed"))
	}
	return connect.NewResponse(&instancev1.EnrollInstanceResponse{Instance: response.Msg.GetInstance(), Receipt: response.Msg.GetReceipt()}), nil
}

func (s *service) GetAcquireReceipt(ctx context.Context, req *connect.Request[instancev1.GetAcquireReceiptRequest]) (*connect.Response[instancev1.GetAcquireReceiptResponse], error) {
	if err := s.requireDeploymentLifecycle(ctx); err != nil {
		return nil, err
	}
	var instanceID, state, reason string
	if s.repo == nil || strings.TrimSpace(req.Msg.GetIdempotencyKey()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("acquisition idempotency key is required"))
	}
	if err := s.repo.DB.QueryRowContext(ctx, `SELECT instance_id,state,reason FROM managed_acquisitions WHERE idempotency_key=?`, strings.TrimSpace(req.Msg.GetIdempotencyKey())).Scan(&instanceID, &state, &reason); err != nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("acquisition receipt not found"))
	}
	if state == "blocked" {
		receipt, err := s.GetSpendReceipt(ctx, connect.NewRequest(&instancev1.GetSpendReceiptRequest{IdempotencyKey: strings.TrimSpace(req.Msg.GetIdempotencyKey())}))
		if err != nil {
			return nil, err
		}
		return connect.NewResponse(&instancev1.GetAcquireReceiptResponse{SpendReceipt: receipt.Msg.GetReceipt(), State: "blocked", Reason: reason}), nil
	}
	if state != "acquired" || instanceID == "" {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("acquisition has no completed durable instance receipt"))
	}
	response, err := s.acquireReceipt(ctx, strings.TrimSpace(req.Msg.GetIdempotencyKey()), instanceID)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&instancev1.GetAcquireReceiptResponse{Instance: response.Msg.GetInstance(), SpendReceipt: response.Msg.GetSpendReceipt(), State: "acquired"}), nil
}

func (s *service) GetEnrollmentReceipt(ctx context.Context, req *connect.Request[instancev1.GetEnrollmentReceiptRequest]) (*connect.Response[instancev1.GetEnrollmentReceiptResponse], error) {
	if err := s.requireDeploymentLifecycle(ctx); err != nil {
		return nil, err
	}
	if s.repo == nil || strings.TrimSpace(req.Msg.GetIdempotencyKey()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("enrollment idempotency key is required"))
	}
	var receipt instancev1.EnrollmentReceipt
	var state, createdAt, updatedAt string
	err := s.repo.DB.QueryRowContext(ctx, `SELECT idempotency_key,acquisition_idempotency_key,instance_id,state,bridge_machine_id,bridge_operation_id,reason,created_at,updated_at FROM managed_enrollments WHERE idempotency_key=?`, strings.TrimSpace(req.Msg.GetIdempotencyKey())).Scan(&receipt.IdempotencyKey, &receipt.AcquisitionIdempotencyKey, &receipt.InstanceId, &state, &receipt.BridgeMachineId, &receipt.BridgeOperationId, &receipt.Reason, &createdAt, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("enrollment receipt not found"))
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("enrollment receipt read failed"))
	}
	receipt.State = instancev1.EnrollmentState(instancev1.EnrollmentState_value["ENROLLMENT_STATE_"+strings.ToUpper(state)])
	if created, parseErr := time.Parse(time.RFC3339Nano, createdAt); parseErr == nil {
		receipt.CreatedAt = timestamppb.New(created)
	}
	if updated, parseErr := time.Parse(time.RFC3339Nano, updatedAt); parseErr == nil {
		receipt.UpdatedAt = timestamppb.New(updated)
	}
	item, err := s.loadInstance(ctx, receipt.InstanceId)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&instancev1.GetEnrollmentReceiptResponse{Receipt: &receipt, Instance: item}), nil
}

func (s *service) GetSpendReceipt(ctx context.Context, req *connect.Request[instancev1.GetSpendReceiptRequest]) (*connect.Response[instancev1.GetSpendReceiptResponse], error) {
	owner, err := s.instanceOwner(ctx, ownership.Human)
	if err != nil {
		return nil, err
	}
	return s.ownedSpendReceipt(ctx, req, owner)
}

func (s *service) ownedSpendReceipt(ctx context.Context, req *connect.Request[instancev1.GetSpendReceiptRequest], owner string) (*connect.Response[instancev1.GetSpendReceiptResponse], error) {
	if s.provisioner == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("spend receipt lookup is unavailable"))
	}
	key := strings.TrimSpace(req.Msg.GetIdempotencyKey())
	if key == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("idempotency key is required"))
	}
	receipt, err := s.provisioner.GetSpendReceipt(ctx, key)
	if errors.Is(err, provision.ErrSpendReceiptNotFound) {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("could not read persisted spend receipt"))
	}
	if receipt.Owner != owner {
		return nil, connect.NewError(connect.CodeNotFound, provision.ErrSpendReceiptNotFound)
	}
	var observedAt, expiresAt, createdAt *timestamppb.Timestamp
	if !receipt.ObservedAt.IsZero() {
		observedAt = timestamppb.New(receipt.ObservedAt)
	}
	if !receipt.ExpiresAt.IsZero() {
		expiresAt = timestamppb.New(receipt.ExpiresAt)
	}
	if !receipt.CreatedAt.IsZero() {
		createdAt = timestamppb.New(receipt.CreatedAt)
	}
	return connect.NewResponse(&instancev1.GetSpendReceiptResponse{Receipt: &instancev1.SpendReceipt{
		IdempotencyKey: receipt.IdempotencyKey, Provider: receipt.Provider, OfferId: receipt.OfferID, Region: receipt.Region, Size: receipt.Size, Ipv4: receipt.IPv4, Term: receipt.Term, Currency: receipt.Currency, ServerMinorPerMonth: receipt.ServerMinor, Ipv4MinorPerMonth: receipt.IPv4Minor, TotalMinorPerMonth: receipt.MonthlyMinor, TaxBasis: receipt.TaxBasis, SourceUrl: receipt.SourceURL, SourceVersion: receipt.SourceVersion, ObservedAt: observedAt, ExpiresAt: expiresAt, QuoteState: receipt.QuoteState, QuoteReason: receipt.QuoteReason, CapCurrency: receipt.CapCurrency, CapMonthlyMinor: receipt.CapMonthly, CapTaxBasis: receipt.CapTaxBasis, AdmissionDecision: receipt.Decision, AdmissionReason: receipt.AdmissionReason, CreatedAt: createdAt, RequestState: receipt.RequestState, InstanceId: receipt.InstanceID, PriceProvenanceJson: receipt.PriceProvenanceJSON, PriceProvenanceFingerprint: receipt.PriceProvenanceFingerprint, PayerReference: receipt.PayerReference,
	}}), nil
}

func (s *service) ListInstances(ctx context.Context, _ *connect.Request[instancev1.ListInstancesRequest]) (*connect.Response[instancev1.ListInstancesResponse], error) {
	owner, err := ownership.Human(ctx)
	if err != nil {
		return nil, err
	}
	if s.repo != nil {
		records, err := s.repo.ListOwned(ctx, owner)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		items := make([]*instancev1.Instance, 0, len(records))
		for _, record := range records {
			items = append(items, fromRecord(record))
		}
		return connect.NewResponse(&instancev1.ListInstancesResponse{Instances: items}), nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	items := make([]*instancev1.Instance, 0, len(s.items))
	for _, item := range s.items {
		if item.GetTenant() != owner {
			continue
		}
		items = append(items, item)
	}
	return connect.NewResponse(&instancev1.ListInstancesResponse{Instances: items}), nil
}

func (s *service) GetInstance(ctx context.Context, req *connect.Request[instancev1.GetInstanceRequest]) (*connect.Response[instancev1.GetInstanceResponse], error) {
	owner, err := s.instanceOwner(ctx, ownership.Human)
	if err != nil {
		return nil, err
	}
	item, record, err := s.ownedInstance(ctx, req.Msg.GetId(), owner)
	if err != nil {
		return nil, err
	}
	out := connect.NewResponse(&instancev1.GetInstanceResponse{Instance: item})
	out.Header().Set("Cache-Control", "private, no-store")
	if record == nil || owner == ownership.DeploymentManager {
		return out, nil
	}
	receipt, err := s.repo.TargetRelease(ctx, *record)
	if err == nil {
		out.Msg.ReleaseReceipt = releaseProto(receipt)
		if receipt.State != "refused" {
			return out, nil
		}
	} else if !errors.Is(err, internalinstance.ErrReleaseNotFound) {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("release status unavailable"))
	}
	if writer, err := ownership.HumanWriter(ctx); err == nil && writer == owner {
		out.Msg.ReleaseReview = releaseReview(*record)
	}
	return out, nil
}

func (s *service) ownedInstance(ctx context.Context, id, owner string) (*instancev1.Instance, *internalinstance.Record, error) {
	if s.repo != nil {
		record, err := s.repo.Get(ctx, id)
		if err != nil || record.Tenant != owner {
			return nil, nil, connect.NewError(connect.CodeNotFound, errors.New("instance not found"))
		}
		return fromRecord(record), &record, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.items[id]
	if !ok || item.GetTenant() != owner {
		return nil, nil, connect.NewError(connect.CodeNotFound, errors.New("instance not found"))
	}
	return item, nil, nil
}

func (s *service) ExtendInstance(ctx context.Context, req *connect.Request[instancev1.ExtendInstanceRequest]) (*connect.Response[instancev1.ExtendInstanceResponse], error) {
	owner, err := ownership.HumanWriter(ctx)
	if err != nil {
		return nil, err
	}
	item, _, err := s.ownedInstance(ctx, req.Msg.GetId(), owner)
	if err != nil {
		return nil, err
	}
	if req.Msg.GetUntil() == nil || !req.Msg.GetUntil().IsValid() {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("until is required"))
	}
	if item.State == instancev1.InstanceState_INSTANCE_STATE_DESTROYED {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("destroyed instances cannot be extended"))
	}
	until := req.Msg.GetUntil().AsTime().UTC()
	currentExpiry := item.ExpiresAt.AsTime().UTC()
	if !until.After(currentExpiry) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("until must extend the current expiry"))
	}
	return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("legacy expiry extension is unsupported: use RequestRenewal for a durable quote-bound receipt; provider renewal remains refused until incremental spend is authorized"))
}

// Bind an explicit review to the exact deployment, lease and Bridge link.
// The owner must still have write authority when the request arrives.
func releaseReview(r internalinstance.Record) string {
	if r.Provider == "" || r.ProviderInstanceID == "" {
		return ""
	}
	switch fromRecord(r).State {
	case instancev1.InstanceState_INSTANCE_STATE_RUNNING, instancev1.InstanceState_INSTANCE_STATE_ORPHANED, instancev1.InstanceState_INSTANCE_STATE_UNKNOWN:
	case instancev1.InstanceState_INSTANCE_STATE_REQUESTED:
		if r.Provider != adoptedvps.Name {
			return ""
		}
	default:
		return ""
	}
	return requestDigest([]string{r.Tenant, r.ID, r.Provider, r.ProviderInstanceID, r.BridgeMachineID, r.ReservationID, r.State, r.CreatedAt.UTC().Format(time.RFC3339Nano), r.ExpiresAt.UTC().Format(time.RFC3339Nano)})
}

func (s *service) DestroyInstance(ctx context.Context, req *connect.Request[instancev1.DestroyInstanceRequest]) (*connect.Response[instancev1.DestroyInstanceResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("release request is required"))
	}
	key := strings.TrimSpace(req.Msg.GetIdempotencyKey())
	if len(key) < 16 || len(key) > 128 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("release idempotency_key must contain 16-128 characters"))
	}
	actor, err := s.instanceOwner(ctx, ownership.HumanWriter)
	if err != nil {
		return nil, err
	}
	if s.repo == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("durable release receipt storage is required"))
	}
	record, err := s.repo.Get(ctx, req.Msg.GetId())
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	item := fromRecord(record)
	if actor != item.GetTenant() {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("release requires the instance owner"))
	}
	if review := req.Msg.GetReleaseReview(); review != "" && review != releaseReview(record) {
		// A completed operation can change the instance itself. An exact retry
		// may read that receipt but must never claim a new target.
		existing, err := s.repo.GetRelease(ctx, key)
		if err != nil || existing.Owner != actor || existing.InstanceID != record.ID || existing.Provider != record.Provider || existing.ProviderInstanceID != record.ProviderInstanceID || existing.Action != "release" {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("release target changed, review the current instance"))
		}
		return connect.NewResponse(&instancev1.DestroyInstanceResponse{Instance: item, Receipt: releaseProto(existing)}), nil
	}
	want := internalinstance.Release{Key: key, Owner: item.GetTenant(), InstanceID: item.GetId(), Provider: item.GetProvider(), ProviderInstanceID: item.GetProviderInstanceId(), Action: "release", State: "pending", CreatedAt: s.now().UTC()}
	var release internalinstance.Release
	var first bool
	if req.Msg.GetReleaseReview() != "" {
		release, first, err = s.repo.BeginReviewedRelease(ctx, want, record)
	} else {
		release, first, err = s.repo.BeginRelease(ctx, want, record.ReservationID)
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeAlreadyExists, err)
	}
	if first || release.State == "pending" || (release.State == "ambiguous" && record.Provider == adoptedvps.Name) {
		release, err = s.releaseTarget(ctx, record, release, first || (provision.DirectCloud(record.Provider) && release.Reason == "" && req.Msg.GetReleaseReview() != ""))
		if err != nil {
			return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("release result unavailable, check the original receipt: %w", err))
		}
		s.mu.Lock()
		delete(s.items, record.ID)
		s.mu.Unlock()
		record, err = s.repo.Get(ctx, record.ID)
		if err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
		item = fromRecord(record)
	}
	return connect.NewResponse(&instancev1.DestroyInstanceResponse{Instance: item, Receipt: releaseProto(release)}), nil
}

func (s *service) releaseTarget(ctx context.Context, record internalinstance.Record, claim internalinstance.Release, first bool) (internalinstance.Release, error) {
	// Persist after a disconnected client without extending the provider request.
	finish := func(state, reason string) (internalinstance.Release, error) {
		persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if state == "released" {
			return s.repo.FinishLocalRelease(persist, record, claim, s.now().UTC())
		}
		return s.repo.SetReleaseState(persist, claim.Key, state, reason, s.now().UTC())
	}
	switch record.Provider {
	case adoptedvps.Name:
		// The external VPS stays with its owner. Retrying may inspect the exact
		// attachment, but must never repeat an uncertain archive operation.
		if record.BridgeMachineID == "" {
			return finish("released", "")
		}
		if !first {
			if reader, ok := s.enroller.(interface {
				MachineLifecycle(context.Context, string) (string, error)
			}); ok {
				if life, err := reader.MachineLifecycle(ctx, record.BridgeMachineID); err == nil && life == "archived" {
					return finish("released", "")
				}
			}
			return finish("ambiguous", "Bridge archive unconfirmed, no archive replayed")
		}
		archiver, ok := s.enroller.(bridgeMachineArchiver)
		if !ok {
			return finish("refused", "Bridge archive unavailable, attachment unchanged")
		}
		if err := archiver.ArchiveMachine(ctx, record.BridgeMachineID); err != nil {
			return finish("ambiguous", "Bridge archive may have succeeded, check attachment status")
		}
		return finish("released", "")
	case "operator-owned":
		return finish("released", "")
	}
	if !first {
		if provision.DirectCloud(record.Provider) && claim.Reason != "" {
			// Another caller may still be awaiting provider readback.
			return claim, nil
		}
		return s.repo.UnconfirmedRelease(ctx, claim, record, s.now().UTC())
	}
	if provision.DirectCloud(record.Provider) && (s.provisioner == nil || s.provisioner.Effects == nil || !s.provisioner.Effects.AllowsMutation(record.Provider)) {
		return finish("refused", "Provider changes are disabled. This rental may continue billing.")
	}
	selected, err := s.providerFor(record.Provider)
	if err != nil || selected.Name() != record.Provider {
		return finish("refused", "no matching provider available")
	}
	if verifier, ok := selected.(provider.AbsenceVerifier); ok {
		var finalize func(context.Context, string, float64) error
		if s.provisioner != nil {
			finalize = s.provisioner.FinalizeReservation
		}
		return s.repo.ReleaseRental(ctx, claim, verifier, record.ReservationID, record.CreatedAt, s.now, finalize)
	}
	if provision.DirectCloud(record.Provider) {
		return finish("refused", "Provider absence checks are unavailable. This rental may continue billing.")
	}
	if err := selected.Destroy(ctx, record.ProviderInstanceID); err != nil {
		return s.repo.UnconfirmedRelease(ctx, claim, record, s.now().UTC())
	}
	if record.Provider != "local-qemu" {
		return s.repo.UnconfirmedRelease(ctx, claim, record, s.now().UTC())
	}
	if record.ReservationID != "" {
		if s.provisioner == nil || record.CreatedAt.IsZero() || s.provisioner.FinalizeReservation(ctx, record.ReservationID, max(1, s.now().UTC().Sub(record.CreatedAt).Minutes())) != nil {
			return finish("failed", "local guest removed but reservation settlement unresolved")
		}
	}
	return finish("released", "")
}

func releaseProto(r internalinstance.Release) *instancev1.ReleaseReceipt {
	states := map[string]instancev1.ReleaseState{"pending": instancev1.ReleaseState_RELEASE_STATE_PENDING, "released": instancev1.ReleaseState_RELEASE_STATE_RELEASED, "refused": instancev1.ReleaseState_RELEASE_STATE_REFUSED, "failed": instancev1.ReleaseState_RELEASE_STATE_FAILED, "ambiguous": instancev1.ReleaseState_RELEASE_STATE_AMBIGUOUS}
	return &instancev1.ReleaseReceipt{IdempotencyKey: r.Key, Owner: r.Owner, InstanceId: r.InstanceID, Provider: r.Provider, ProviderInstanceId: r.ProviderInstanceID, Action: r.Action, State: states[r.State], Reason: r.Reason, CreatedAt: timestamppb.New(r.CreatedAt), UpdatedAt: timestamppb.New(r.UpdatedAt)}
}
func (s *service) GetDestroyReceipt(ctx context.Context, req *connect.Request[instancev1.GetDestroyReceiptRequest]) (*connect.Response[instancev1.GetDestroyReceiptResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("release receipt request is required"))
	}
	key := strings.TrimSpace(req.Msg.GetIdempotencyKey())
	if key == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("idempotency_key is required"))
	}
	actor, err := s.instanceOwner(ctx, ownership.Human)
	if err != nil {
		return nil, err
	}
	if s.repo == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("release storage unavailable"))
	}
	r, err := s.repo.GetRelease(ctx, key)
	if errors.Is(err, internalinstance.ErrReleaseNotFound) {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	if actor != r.Owner {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("release requires the instance owner"))
	}
	// A receipt proves a prior effect. Only a missing key permits an initial
	// dispatch, so a missing or rebound instance must never return NotFound.
	record, err := s.repo.Get(ctx, r.InstanceID)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("release target unavailable"))
	}
	if record.Provider != r.Provider || record.ProviderInstanceID != r.ProviderInstanceID || record.Tenant != r.Owner {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("release target identity changed"))
	}
	return connect.NewResponse(&instancev1.GetDestroyReceiptResponse{Receipt: releaseProto(r), Instance: fromRecord(record)}), nil
}

func (s *service) SnapshotInstance(ctx context.Context, req *connect.Request[instancev1.SnapshotInstanceRequest]) (*connect.Response[instancev1.SnapshotInstanceResponse], error) {
	item, err := s.findInstance(ctx, req.Msg.GetId())
	if err != nil {
		return nil, err
	}
	selected, err := s.providerFor(item.Provider)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	capability, ok := selected.(provider.SnapshotResetProvider)
	if !ok {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("selected provider does not support test snapshots"))
	}
	if err := capability.Snapshot(ctx, item.Id, req.Msg.GetName()); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&instancev1.SnapshotInstanceResponse{Instance: item}), nil
}

func (s *service) ResetInstance(ctx context.Context, req *connect.Request[instancev1.ResetInstanceRequest]) (*connect.Response[instancev1.ResetInstanceResponse], error) {
	item, err := s.findInstance(ctx, req.Msg.GetId())
	if err != nil {
		return nil, err
	}
	selected, err := s.providerFor(item.Provider)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	capability, ok := selected.(provider.SnapshotResetProvider)
	if !ok {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("selected provider does not support test reset"))
	}
	if err := capability.Reset(ctx, item.Id, req.Msg.GetName()); err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&instancev1.ResetInstanceResponse{Instance: item}), nil
}

func (s *service) findInstance(ctx context.Context, id string) (*instancev1.Instance, error) {
	if strings.TrimSpace(id) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("instance id is required"))
	}
	owner, err := ownership.HumanWriter(ctx)
	if err != nil {
		return nil, err
	}
	item, _, err := s.ownedInstance(ctx, id, owner)
	if err != nil {
		return nil, err
	}
	if item.State == instancev1.InstanceState_INSTANCE_STATE_DESTROYED {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("destroyed instances cannot be changed"))
	}
	return item, nil
}

// AdoptInstance enrolls an operator-owned host without creating or billing a
// provider resource. Trust and first touch remain delegated to vrooli-bridge.
func (s *service) AdoptInstance(ctx context.Context, req *connect.Request[instancev1.AdoptInstanceRequest]) (*connect.Response[instancev1.AdoptInstanceResponse], error) {
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("adoption request is required"))
	}
	host := strings.TrimSpace(req.Msg.GetHost())
	user := strings.TrimSpace(req.Msg.GetUser())
	key := strings.TrimSpace(req.Msg.GetIdempotencyKey())
	requestedBy, authErr := ownership.HumanWriter(ctx)
	if authErr != nil {
		return nil, authErr
	}
	if host == "" || user == "" || key == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("host, user, and idempotency_key are required"))
	}
	if s.provisioner == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("spend admission is not configured; adopted targets are disabled"))
	}
	// A lost response must be resolved from durable intent, instance, and
	// admission records. Do this before writing a declared offer or entering
	// provisioning: its generic existing-key path intentionally refuses to
	// repeat provider work.
	if s.provisioner.Intents.Store != nil {
		existing, lookupErr := s.provisioner.Intents.Store.GetByIDOrKey(ctx, key)
		if lookupErr == nil {
			return s.replayAdoption(ctx, existing, requestedBy, host, user, strings.TrimSpace(req.Msg.GetDisplayName()), req.Msg.GetMonthlyCostMinor(), req.Msg.GetCurrency(), req.Msg.GetTaxBasis())
		}
		if !errors.Is(lookupErr, internalintent.ErrNotFound) {
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("adoption intent readback is unavailable"))
		}
	}
	offerWriter, ok := s.provisioner.Prices.(interface {
		RecordAdoptedVPSOffer(context.Context, string, int64, string, string) (provider.PriceFact, error)
	})
	if !ok {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("declared adopted-vps offer writer is unavailable"))
	}
	fact, err := offerWriter.RecordAdoptedVPSOffer(ctx, key, req.Msg.GetMonthlyCostMinor(), req.Msg.GetCurrency(), req.Msg.GetTaxBasis())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	selected, err := s.providers.Get(adoptedvps.Name)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	spec := provider.Spec{Region: fact.Region, Size: fact.Size, SSHUser: user, AdoptedTarget: &provider.AdoptedTarget{Host: host, User: user, DisplayName: strings.TrimSpace(req.Msg.GetDisplayName())}, Tags: map[string]string{
		"vrooli-managed": "compute-manager",
		"vrooli-tenant":  requestedBy,
		"vrooli-request": key,
	}}
	intentRecord, created, err := s.provisioner.CreateWithProvider(ctx, internalintent.Request{IdempotencyKey: key, RequestedBy: requestedBy, Provider: selected.Name(), Spec: spec}, 1, selected)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	if created.ID == "" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("adopted-vps admission did not produce a target record"))
	}
	now := s.now().UTC()
	credentialStepRef := ""
	if s.onboardingURL != nil {
		if onboardingBase, resolveErr := s.onboardingURL(ctx); resolveErr == nil && strings.TrimSpace(onboardingBase) != "" {
			credentialStepRef = strings.TrimRight(onboardingBase, "/") + "/setup/credentials?target=local&adoption_id=" + url.QueryEscape(created.ID)
		}
	}
	item := &instancev1.Instance{Id: created.ID, Provider: selected.Name(), ProviderInstanceId: created.ID, State: instancev1.InstanceState_INSTANCE_STATE_REQUESTED, Region: fact.Region, Size: fact.Size, Address: created.Address, SshUser: created.SSHUser, SshPort: int32(created.SSHPort), DisplayName: strings.TrimSpace(req.Msg.GetDisplayName()), AdoptionState: "awaiting_secret", CredentialStepRef: credentialStepRef, AdoptionEvidenceVerified: false, SpendIdempotencyKey: key, Tenant: requestedBy, CreatedAt: timestamppb.New(now)}
	if intentRecord.ReservationID != "" {
		s.mu.Lock()
		s.reservationIDs[item.Id] = intentRecord.ReservationID
		s.mu.Unlock()
	}
	s.mu.Lock()
	s.items[item.Id] = item
	s.mu.Unlock()
	if s.repo != nil {
		if err := s.repo.Save(ctx, s.toRecord(item)); err != nil {
			return nil, connect.NewError(connect.CodeInternal, err)
		}
	}
	receipt, err := s.ownedSpendReceipt(ctx, connect.NewRequest(&instancev1.GetSpendReceiptRequest{IdempotencyKey: key}), requestedBy)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("adopted target was recorded but its spend receipt could not be read"))
	}
	return connect.NewResponse(&instancev1.AdoptInstanceResponse{Instance: item, SpendReceipt: receipt.Msg.GetReceipt()}), nil
}

func (s *service) replayAdoption(ctx context.Context, intentRecord internalintent.Record, owner, host, user, displayName string, monthlyMinor int64, currency, taxBasis string) (*connect.Response[instancev1.AdoptInstanceResponse], error) {
	refuse := func(message string) (*connect.Response[instancev1.AdoptInstanceResponse], error) {
		return nil, connect.NewError(connect.CodeAlreadyExists, errors.New(message))
	}
	storedTarget, _ := intentRecord.Spec["adopted_target"].(map[string]any)
	if intentRecord.Provider != adoptedvps.Name || intentRecord.RequestedBy != owner || intentRecord.Spec["region"] != "manual" || storedTarget == nil || storedTarget["host"] != host || storedTarget["user"] != user || storedTarget["display_name"] != displayName {
		return refuse("adoption idempotency key is bound to different owner or target facts")
	}
	if intentRecord.State != internalintent.StateFulfilled || intentRecord.InstanceID == "" {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("adoption outcome is incomplete; readback is required and provisioning will not be repeated"))
	}
	if s.repo == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("durable adopted target readback is unavailable"))
	}
	receiptResponse, err := s.ownedSpendReceipt(ctx, connect.NewRequest(&instancev1.GetSpendReceiptRequest{IdempotencyKey: intentRecord.IdempotencyKey}), owner)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("persisted adoption spend receipt is unavailable"))
	}
	receipt := receiptResponse.Msg.GetReceipt()
	if receipt == nil || receipt.GetProvider() != adoptedvps.Name || receipt.GetIdempotencyKey() != intentRecord.IdempotencyKey || receipt.GetRegion() != "manual" || receipt.GetSize() != intentRecord.Spec["size"] || receipt.GetCurrency() != strings.ToUpper(strings.TrimSpace(currency)) || receipt.GetServerMinorPerMonth() != monthlyMinor || receipt.GetTotalMinorPerMonth() != monthlyMinor || receipt.GetTaxBasis() != strings.TrimSpace(taxBasis) || receipt.GetAdmissionDecision() != "approved" || receipt.GetRequestState() != string(internalintent.StateFulfilled) || receipt.GetInstanceId() != intentRecord.InstanceID {
		return refuse("adoption idempotency key is bound to different cost or admission facts")
	}
	stored, err := s.repo.Get(ctx, intentRecord.InstanceID)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("persisted adopted target is unavailable"))
	}
	if stored.Provider != adoptedvps.Name || stored.Tenant != owner || stored.SpendIdempotencyKey != intentRecord.IdempotencyKey || stored.Address != host || stored.SSHUser != user || stored.DisplayName != displayName || stored.Region != receipt.GetRegion() || stored.Size != receipt.GetSize() {
		return refuse("persisted adopted target does not match its durable identity")
	}
	item := fromRecord(stored)
	if item.GetState() == instancev1.InstanceState_INSTANCE_STATE_DESTROYED {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("released adopted target cannot be reopened by replay"))
	}
	// Never synthesize readiness during retry. A ready record must retain the
	// exact evidence that made it ready; malformed state fails closed.
	if item.GetAdoptionState() == "ready" && (!item.GetAdoptionEvidenceVerified() || item.GetBridgeMachineId() == "" || item.GetBridgeOnboardingOpId() == "" || item.GetAdoptionEvidenceStatus() != "bridge_onboarding_succeeded") {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("ready adoption is missing exact persisted Bridge evidence"))
	}
	s.mu.Lock()
	s.items[item.GetId()] = item
	s.mu.Unlock()
	return connect.NewResponse(&instancev1.AdoptInstanceResponse{Instance: item, SpendReceipt: receipt}), nil
}

const (
	firstTouchPrincipalSubject = "service:compute-manager-adoption-first-touch"
	firstTouchAudience         = "scenario-authenticator:compute-manager-adoption-first-touch"
	firstTouchCapability       = "compute-manager:adopt"
)

type firstTouchBridge interface {
	CreateMachine(context.Context, string) (string, error)
	StartOnboardingWithPassword(context.Context, string, string, string, []byte) (string, error)
	GetOnboarding(context.Context, string) (integration.OnboardingEvidence, error)
	FindOnboarding(context.Context, string, string) (integration.OnboardingEvidence, bool, error)
}

// SubmitAdoptionCredential is callable only with the dedicated, exact
// service-principal token used by the Onboarding secret capability. The
// credential is request scoped, forwarded to Bridge, then cleared; all local
// writes contain only operation identity and Bridge read-back evidence.
func (s *service) SubmitAdoptionCredential(ctx context.Context, req *connect.Request[instancev1.SubmitAdoptionCredentialRequest]) (*connect.Response[instancev1.SubmitAdoptionCredentialResponse], error) {
	var passwordInput []byte
	if req != nil && req.Msg != nil {
		passwordInput = req.Msg.SshPassword
	}
	defer func() {
		for index := range passwordInput {
			passwordInput[index] = 0
		}
		if req != nil && req.Msg != nil {
			req.Msg.SshPassword = nil
		}
	}()
	principal, err := authn.RequireService(ctx)
	if err != nil || !principal.Verified || principal.Subject != firstTouchPrincipalSubject || principal.Audience != firstTouchAudience || len(principal.Scopes) != 1 || principal.Scopes[0] != firstTouchCapability {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("exact adopted-VPS first-touch service authority is required"))
	}
	if s.firstTouchAuth == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("adoption first-touch authorization is not configured"))
	}
	if _, err := authn.RequireCapability(ctx, firstTouchCapability); err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("adopted-VPS first-touch capability is required"))
	}
	if req == nil || req.Msg == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("first-touch request is required"))
	}
	instanceID := strings.TrimSpace(req.Msg.GetInstanceId())
	idempotencyKey := strings.TrimSpace(req.Msg.GetIdempotencyKey())
	if instanceID == "" || idempotencyKey == "" || len(idempotencyKey) < 16 || len(idempotencyKey) > 128 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("instance_id and an independent 16-128 character idempotency_key are required"))
	}
	if s.repo == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("adoption evidence storage is unavailable"))
	}
	bridge, ok := s.enroller.(firstTouchBridge)
	if !ok {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("Bridge first-touch and read-back are unavailable"))
	}
	item, err := s.loadInstance(ctx, instanceID)
	if err != nil {
		return nil, err
	}
	if item.Provider != adoptedvps.Name || item.AdoptionState == "released" || item.AdoptionState == "failed" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("target is not eligible for adopted-VPS first touch"))
	}
	if item.AdoptionState == "ready" && item.AdoptionEvidenceVerified {
		return connect.NewResponse(&instancev1.SubmitAdoptionCredentialResponse{Instance: item, EvidenceVerified: true}), nil
	}
	if item.AdoptionAttemptKey != "" && item.AdoptionAttemptKey != idempotencyKey {
		return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("a different first-touch attempt is already recorded for this target"))
	}
	if item.AdoptionState == "awaiting_secret" {
		if len(req.Msg.GetSshPassword()) == 0 {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("SSH credential is required for the initial first-touch attempt"))
		}
		item.AdoptionAttemptKey = idempotencyKey
		item.AdoptionState = "bridge_enrolling"
		item.AdoptionEvidenceStatus = "awaiting_bridge_readback"
		if err := s.saveAdoption(ctx, item); err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.New("first-touch intent could not be persisted"))
		}
		if item.BridgeMachineId == "" {
			machineID, createErr := bridge.CreateMachine(ctx, item.Address)
			if createErr != nil || strings.TrimSpace(machineID) == "" {
				return nil, connect.NewError(connect.CodeUnavailable, errors.New("Bridge machine identity could not be established"))
			}
			item.BridgeMachineId = machineID
			if err := s.saveAdoption(ctx, item); err != nil {
				return nil, connect.NewError(connect.CodeInternal, errors.New("Bridge machine identity could not be persisted"))
			}
		}
		password := append([]byte(nil), req.Msg.GetSshPassword()...)
		opID, startErr := bridge.StartOnboardingWithPassword(ctx, item.Address, item.SshUser, item.BridgeMachineId, password)
		if startErr != nil || strings.TrimSpace(opID) == "" {
			// The attempt is durable and deliberately not replayed automatically.
			// A later call reattaches through Bridge read-back before any new effect.
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("Bridge first touch was submitted; refresh its persisted status before retrying"))
		}
		item.BridgeOnboardingOpId = opID
		if err := s.saveAdoption(ctx, item); err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.New("Bridge operation identity could not be persisted"))
		}
	}
	if item.BridgeOnboardingOpId == "" {
		evidence, found, readErr := bridge.FindOnboarding(ctx, item.Address, item.BridgeMachineId)
		if readErr != nil {
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("Bridge read-back is unavailable; no first-touch retry was issued"))
		}
		if !found {
			return connect.NewResponse(&instancev1.SubmitAdoptionCredentialResponse{Instance: item, EvidenceVerified: false}), nil
		}
		item.BridgeOnboardingOpId = evidence.OperationID
		if err := s.saveAdoption(ctx, item); err != nil {
			return nil, connect.NewError(connect.CodeInternal, errors.New("Bridge operation read-back could not be persisted"))
		}
	}
	evidence, err := bridge.GetOnboarding(ctx, item.BridgeOnboardingOpId)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("Bridge onboarding evidence is unavailable"))
	}
	if evidence.MachineID != item.BridgeMachineId || evidence.Host != item.Address || evidence.User != item.SshUser || evidence.OperationID != item.BridgeOnboardingOpId {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("Bridge read-back does not match the persisted adopted target"))
	}
	if evidence.State == "ONBOARDING_STATE_SUCCEEDED" {
		item.AdoptionState = "ready"
		item.AdoptionEvidenceVerified = true
		item.AdoptionEvidenceStatus = "bridge_onboarding_succeeded"
		item.AdoptionEvidenceObservedAt = timestamppb.New(s.now().UTC())
		item.State = instancev1.InstanceState_INSTANCE_STATE_RUNNING
		item.RunningAt = item.AdoptionEvidenceObservedAt
	}
	if err := s.saveAdoption(ctx, item); err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("Bridge evidence could not be persisted"))
	}
	return connect.NewResponse(&instancev1.SubmitAdoptionCredentialResponse{Instance: item, EvidenceVerified: item.AdoptionEvidenceVerified}), nil
}

func (s *service) loadInstance(ctx context.Context, id string) (*instancev1.Instance, error) {
	if s.repo != nil {
		record, err := s.repo.Get(ctx, id)
		if err != nil {
			return nil, connect.NewError(connect.CodeNotFound, errors.New("adopted target was not found"))
		}
		return fromRecord(record), nil
	}
	return nil, connect.NewError(connect.CodeNotFound, errors.New("adopted target was not found"))
}

func (s *service) saveAdoption(ctx context.Context, item *instancev1.Instance) error {
	if err := s.repo.Save(ctx, s.toRecord(item)); err != nil {
		return err
	}
	s.mu.Lock()
	s.items[item.Id] = item
	s.mu.Unlock()
	return nil
}

func toRecord(item *instancev1.Instance) internalinstance.Record {
	return internalinstance.Record{ID: item.Id, Provider: item.Provider, ProviderInstanceID: item.ProviderInstanceId, State: item.State.String(), Region: item.Region, Size: item.Size, Image: item.Image, Address: item.Address, SSHUser: item.SshUser, SSHPort: int(item.SshPort), BridgeMachineID: item.BridgeMachineId, Tenant: item.Tenant, DisplayName: item.DisplayName, AdoptionState: item.AdoptionState, CredentialStepRef: item.CredentialStepRef, AdoptionEvidenceVerified: item.AdoptionEvidenceVerified, SpendIdempotencyKey: item.SpendIdempotencyKey, AdoptionAttemptKey: item.AdoptionAttemptKey, BridgeOnboardingOpID: item.BridgeOnboardingOpId, AdoptionEvidenceStatus: item.AdoptionEvidenceStatus, AdoptionEvidenceObservedAt: timestampTime(item.AdoptionEvidenceObservedAt), ExpiresAt: item.ExpiresAt.AsTime(), CreatedAt: item.CreatedAt.AsTime(), RunningAt: timestampTime(item.RunningAt), DestroyedAt: timestampTime(item.DestroyedAt)}
}

func (s *service) toRecord(item *instancev1.Instance) internalinstance.Record {
	record := toRecord(item)
	s.mu.Lock()
	record.ReservationID = s.reservationIDs[item.Id]
	s.mu.Unlock()
	return record
}

func fromRecord(item internalinstance.Record) *instancev1.Instance {
	result := &instancev1.Instance{Id: item.ID, Provider: item.Provider, ProviderInstanceId: item.ProviderInstanceID, Region: item.Region, Size: item.Size, Image: item.Image, Address: item.Address, SshUser: item.SSHUser, SshPort: int32(item.SSHPort), BridgeMachineId: item.BridgeMachineID, Tenant: item.Tenant, DisplayName: item.DisplayName, AdoptionState: item.AdoptionState, CredentialStepRef: item.CredentialStepRef, AdoptionEvidenceVerified: item.AdoptionEvidenceVerified, SpendIdempotencyKey: item.SpendIdempotencyKey, AdoptionAttemptKey: item.AdoptionAttemptKey, BridgeOnboardingOpId: item.BridgeOnboardingOpID, AdoptionEvidenceStatus: item.AdoptionEvidenceStatus, CreatedAt: timestamppb.New(item.CreatedAt), ExpiresAt: timestamppb.New(item.ExpiresAt)}
	if !item.RunningAt.IsZero() && item.RunningAt.Unix() != 0 {
		result.RunningAt = timestamppb.New(item.RunningAt)
	}
	if !item.DestroyedAt.IsZero() && item.DestroyedAt.Unix() != 0 {
		result.DestroyedAt = timestamppb.New(item.DestroyedAt)
	}
	if !item.AdoptionEvidenceObservedAt.IsZero() {
		result.AdoptionEvidenceObservedAt = timestamppb.New(item.AdoptionEvidenceObservedAt)
	}
	name := "INSTANCE_STATE_" + strings.ToUpper(strings.TrimPrefix(item.State, "INSTANCE_STATE_"))
	result.State = instancev1.InstanceState(instancev1.InstanceState_value[name])
	return result
}

func timestampTime(value *timestamppb.Timestamp) time.Time {
	if value == nil {
		return time.Time{}
	}
	return value.AsTime()
}
