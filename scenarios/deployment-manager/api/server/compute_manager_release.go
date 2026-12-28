package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"connectrpc.com/connect"
	"deployment-manager/releases"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/serviceprincipal"
	"github.com/vrooli/api-core/servicetoken"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	instanceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance/instance_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	deploymentManagerComputeLifecyclePrincipal = "deployment-manager-compute-lifecycle"
	computeLifecycleResource                   = "compute-manager-deployment-lifecycle"
	computeLifecycleScope                      = "compute-manager:deployment-lifecycle"
)

type cloudComputeLifecycle struct {
	resolve func(context.Context) (string, error)
	client  *http.Client
	tokens  *servicetoken.Tokens
	now     func() time.Time
}

func newCloudComputeLifecycle() *cloudComputeLifecycle {
	a := &cloudComputeLifecycle{
		resolve: func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "compute-manager")
		},
		now: time.Now,
	}
	a.tokens = servicetoken.New(servicetoken.Config{
		Name:   "deployment-manager Compute Manager lifecycle",
		Expect: servicetoken.ExpectIdentity(deploymentManagerComputeLifecyclePrincipal, serviceprincipal.AudiencePrefix+computeLifecycleResource, computeLifecycleScope),
		Credential: func(context.Context) (string, error) {
			authority, err := credentialauthority.Default()
			if err != nil {
				return "", err
			}
			id, err := credentialauthority.ParseIdentity(serviceprincipal.CredentialIdentity(deploymentManagerComputeLifecyclePrincipal, computeLifecycleResource))
			if err != nil {
				return "", err
			}
			return authority.Require(id, "credential")
		},
	}, servicetoken.WithExchanger(servicetoken.AuthenticatorExchanger(&http.Client{Timeout: 5 * time.Second}, func(ctx context.Context) (string, error) {
		if base := strings.TrimSpace(os.Getenv("SCENARIO_AUTHENTICATOR_API_URL")); base != "" {
			return strings.TrimRight(base, "/"), nil
		}
		return discovery.ResolveScenarioURLDefault(ctx, "scenario-authenticator")
	})))
	return a
}

func (a *cloudComputeLifecycle) cmClient(ctx context.Context, timeout time.Duration) (instanceconnect.InstanceServiceClient, error) {
	if a == nil || a.resolve == nil || a.tokens == nil {
		return nil, fmt.Errorf("Compute Manager lifecycle identity is unavailable")
	}
	base, err := a.resolve(ctx)
	if err != nil || strings.TrimSpace(base) == "" {
		return nil, fmt.Errorf("Compute Manager is unavailable: %v", err)
	}
	client := a.client
	if client == nil {
		client = http.DefaultClient
	}
	clientCopy := *client
	clientCopy.Timeout = timeout
	return instanceconnect.NewInstanceServiceClient(&clientCopy, strings.TrimRight(base, "/"), connect.WithInterceptors(a.tokens.Interceptor())), nil
}

func (a *cloudComputeLifecycle) ReleaseCloudCompute(ctx context.Context, request releases.CloudReleaseRequest) (*releases.CloudReleaseResult, error) {
	if strings.TrimSpace(request.IdempotencyKey) == "" || strings.TrimSpace(request.InstanceID) == "" || len(request.IdempotencyKey) < 16 || len(request.IdempotencyKey) > 128 {
		return nil, fmt.Errorf("exact CM release key and instance are required")
	}
	service, err := a.cmClient(ctx, 30*time.Second)
	if err != nil {
		return nil, err
	}

	response, err := destroyReceipt(ctx, service, request)
	if err != nil {
		return nil, err
	}
	return releaseResult(request, response)
}

func destroyReceipt(ctx context.Context, service instanceconnect.InstanceServiceClient, request releases.CloudReleaseRequest) (*instancev1.GetDestroyReceiptResponse, error) {
	read := func() (*instancev1.GetDestroyReceiptResponse, error) {
		response, err := service.GetDestroyReceipt(ctx, connect.NewRequest(&instancev1.GetDestroyReceiptRequest{IdempotencyKey: request.IdempotencyKey}))
		if connect.CodeOf(err) == connect.CodeNotFound {
			return nil, releases.ErrRetirementMissing
		}
		if err != nil {
			return nil, fmt.Errorf("exact CM release receipt lookup failed: %w", err)
		}
		if response == nil {
			return nil, fmt.Errorf("CM release read returned no response")
		}
		return response.Msg, nil
	}
	prior, err := read()
	if !request.AllowRelease || !errors.Is(err, releases.ErrRetirementMissing) {
		return prior, err
	}
	if err := verifyRetirementTarget(ctx, service, request); err != nil {
		return nil, err
	}
	_, destroyErr := service.DestroyInstance(ctx, connect.NewRequest(&instancev1.DestroyInstanceRequest{Id: request.InstanceID, IdempotencyKey: request.IdempotencyKey}))
	// The immediate response is not proof. Always reconcile the exact key.
	receipt, readErr := read()
	if readErr != nil && destroyErr != nil {
		return nil, fmt.Errorf("destroy reply uncertain (%v) and exact CM release readback unavailable: %w", destroyErr, readErr)
	}
	return receipt, readErr
}

// Check the current owner and provider identity before the first request.
// No receipt lookup, including a lookup on an expired instance, enters here.
func verifyRetirementTarget(ctx context.Context, service instanceconnect.InstanceServiceClient, request releases.CloudReleaseRequest) error {
	current, err := service.GetInstance(ctx, connect.NewRequest(&instancev1.GetInstanceRequest{Id: request.InstanceID}))
	if err != nil || current == nil {
		return fmt.Errorf("could not verify the current server before retirement")
	}
	instance := current.Msg.GetInstance()
	if instance.GetTenant() != "deployment-manager" || instance.GetId() != request.InstanceID ||
		instance.GetProvider() != request.Provider || instance.GetProviderInstanceId() != request.ProviderInstanceID {
		return releases.ErrRetirementTarget
	}
	return nil
}

func releaseResult(request releases.CloudReleaseRequest, response *instancev1.GetDestroyReceiptResponse) (*releases.CloudReleaseResult, error) {
	if response == nil || response.GetReceipt() == nil {
		return nil, fmt.Errorf("CM release readback returned no receipt")
	}
	r := response.GetReceipt()
	if r.GetIdempotencyKey() != request.IdempotencyKey || r.GetOwner() != "deployment-manager" || r.GetInstanceId() != request.InstanceID || r.GetProvider() != request.Provider || r.GetProviderInstanceId() != request.ProviderInstanceID || r.GetAction() != "release" {
		return nil, releases.ErrRetirementTarget
	}
	encoded, err := protojson.Marshal(r)
	if err != nil {
		return nil, fmt.Errorf("encode exact CM release receipt: %w", err)
	}
	return &releases.CloudReleaseResult{Receipt: encoded}, nil
}

func (a *cloudComputeLifecycle) RenewCloudLease(ctx context.Context, request releases.CloudLeaseRenewalRequest) (*releases.CloudLeaseRenewalResult, error) {
	if strings.TrimSpace(request.IdempotencyKey) == "" || strings.TrimSpace(request.InstanceID) == "" || request.RequestedUntil.IsZero() {
		return nil, fmt.Errorf("exact CM renewal key, instance and requested expiry are required")
	}
	service, err := a.cmClient(ctx, 30*time.Second)
	if err != nil {
		return nil, err
	}

	read := func() (*instancev1.RenewalReceipt, error) { return renewalReceipt(ctx, service, request) }
	receipt, readErr := read()
	if connect.CodeOf(readErr) == connect.CodeNotFound {
		_, requestErr := service.RequestRenewal(ctx, connect.NewRequest(&instancev1.RequestRenewalRequest{IdempotencyKey: request.IdempotencyKey, InstanceId: request.InstanceID, RequestedUntil: timestamppb.New(request.RequestedUntil.UTC())}))
		// Regardless of the immediate reply, only exact keyed readback is evidence.
		receipt, readErr = read()
		if readErr != nil && requestErr != nil {
			return nil, fmt.Errorf("renewal reply uncertain (%v); exact CM readback unavailable: %w", requestErr, readErr)
		}
	}
	if readErr != nil {
		return nil, fmt.Errorf("exact CM renewal receipt lookup failed: %w", readErr)
	}
	encoded, err := protojson.Marshal(receipt)
	if err != nil {
		return nil, fmt.Errorf("encode exact CM renewal receipt: %w", err)
	}
	return &releases.CloudLeaseRenewalResult{Receipt: encoded}, nil
}

func renewalReceipt(ctx context.Context, service instanceconnect.InstanceServiceClient, request releases.CloudLeaseRenewalRequest) (*instancev1.RenewalReceipt, error) {
	response, err := service.GetRenewalReceipt(ctx, connect.NewRequest(&instancev1.GetRenewalReceiptRequest{IdempotencyKey: request.IdempotencyKey}))
	if err != nil {
		return nil, err
	}
	if response == nil || response.Msg.GetReceipt() == nil {
		return nil, fmt.Errorf("CM renewal readback returned no receipt")
	}
	return response.Msg.GetReceipt(), nil
}
