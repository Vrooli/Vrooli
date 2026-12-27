package keystore

import (
	"context"
	"encoding/json"
	"strings"
	"sync"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/config"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
)

// Authority is this API's single construction path for the credential
// authority, and the only one. It is a variable so a test can inject a host
// condition that cannot be produced on a real machine — a platform with no
// credential backend at all. Production code never reassigns it.
//
// Owning the seam here rather than reaching for the control-plane package's
// own test hook is what keeps the onboarding API's internal coupling at its
// declared ceiling.
var Authority = credentialauthority.Default

// credentialClientContextKey carries the one request-scoped client-init result
// through readiness status probes. Repeating a failed client construction for
// every descriptor needlessly rechecks the same unavailable provider.
type credentialClientContextKey struct{}

// clientOptions builds the client the onboarding API uses.
//
// Three fields decide what the client can answer, and each one is load-bearing
// on its own. Root is what makes List and Inventory read the control-plane
// population instead of returning nothing. StateDir is what makes Doctor read
// the recovery receipt instead of skipping its whole recovery block. Descriptors
// is the manifest fallback for a transport that has no repository to walk.
//
// Bundle mode has neither a repository root nor a control-plane runtime home,
// so both paths stay empty there and the client degrades exactly as it does on
// a desktop install rather than reading paths that do not exist.
func clientOptions() (credentialclient.ClientOptions, error) {
	return clientOptionsFor(nil)
}

func clientOptionsFor(scope *credentialclient.Scope) (credentialclient.ClientOptions, error) {
	authority, err := Authority()
	if err != nil {
		return credentialclient.ClientOptions{}, err
	}
	options := credentialclient.ClientOptions{Authority: authority}
	roots, rootsErr := installation.ResolveRoots()
	if rootsErr != nil || strings.TrimSpace(roots.RepoRoot) == "" {
		return options, nil
	}
	options.Root = roots.RepoRoot
	if stateDir, stateErr := config.VrooliPath(repocontract.HomeKeyState); stateErr == nil {
		options.StateDir = stateDir
	}
	scopeRoot := options.Root
	descriptorScope := credentialclient.Scope{IncludeProject: true}
	if scope != nil {
		descriptorScope = *scope
		options.DescriptorScope = &descriptorScope
	}
	options.Descriptors = func() ([]credentialclient.CredentialRef, error) {
		return credentialclient.DescriptorsForScope(scopeRoot, descriptorScope)
	}
	return options, nil
}

func open() (credentialclient.Client, error) {
	options, err := clientOptions()
	if err != nil {
		return nil, err
	}
	return credentialclient.NewClient(options)
}

type credentialClientInitResult struct {
	client credentialclient.Client
	err    error
}

type credentialClientInitFlight struct {
	done   chan struct{}
	result credentialClientInitResult
}

var credentialClientInitMu sync.Mutex
var credentialClientInitActive *credentialClientInitFlight

// clientWithin bounds synchronous provider discovery for
// readiness. Overlapping requests share the in-flight construction, so a
// stalled synchronous provider does not leave one blocked goroutine per
// readiness poll. Each caller still applies its own response deadline.
func clientWithin(ctx context.Context) (credentialclient.Client, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	credentialClientInitMu.Lock()
	flight := credentialClientInitActive
	if flight == nil {
		flight = &credentialClientInitFlight{done: make(chan struct{})}
		credentialClientInitActive = flight
		go func() {
			client, err := open()
			credentialClientInitMu.Lock()
			flight.result = credentialClientInitResult{client: client, err: err}
			if credentialClientInitActive == flight {
				credentialClientInitActive = nil
			}
			close(flight.done)
			credentialClientInitMu.Unlock()
		}()
	}
	credentialClientInitMu.Unlock()

	select {
	case <-flight.done:
		return flight.result.client, flight.result.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Recheck discards the cached backend-availability verdict.
//
// The authority caches that probe for the process lifetime, which is right for
// a short CLI invocation and wrong for the onboarding API: it is started by the
// control plane and can outlive several store state changes, so a screen opened
// hours later would otherwise report every credential unsupported because of
// the store state at start. Callers invoke this once per request, never once
// per credential.
func Recheck() {
	if authority, err := Authority(); err == nil {
		authority.Recheck()
	}
}

func doctorJSON(ctx context.Context) ([]byte, error) {
	options, err := clientOptions()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(options.Root) != "" {
		models, modelsErr := installation.Apps()
		if modelsErr != nil {
			return nil, modelsErr
		}
		closure, closureErr := installation.ClosureOfChosen(options.Root, models)
		if closureErr != nil {
			return nil, closureErr
		}
		scope := credentialclient.Scope{IncludeProject: installation.IsRepository(), IncludeManaged: true, Scenarios: []string{}, Resources: []string{}}
		for _, member := range closure.Scenarios {
			scope.Scenarios = append(scope.Scenarios, member.Name)
		}
		for _, member := range closure.Resources {
			scope.Resources = append(scope.Resources, member.Name)
		}
		options, err = clientOptionsFor(&scope)
		if err != nil {
			return nil, err
		}
	}
	client, err := credentialclient.NewClient(options)
	if err != nil {
		return nil, err
	}
	response, err := client.Doctor(ctx)
	if err != nil {
		return nil, err
	}
	return json.Marshal(response)
}

func provision(ctx context.Context, logicalID, field, value string) (credentialclient.ProvisionResponse, error) {
	client, err := open()
	if err != nil {
		return credentialclient.ProvisionResponse{}, err
	}
	return client.Provision(ctx, credentialclient.ProvisionRequest{Identity: logicalID, Field: field, Value: value})
}

// authorityStatusJSON reads one address's metadata straight from the
// authority, in the same shape the in-process client returns. It reports false
// when there is no authority to ask or the identity does not parse.
func authorityStatusJSON(logicalID, field string) ([]byte, bool) {
	authority, err := Authority()
	if err != nil || authority == nil {
		return nil, false
	}
	identity, err := credentialauthority.ParseIdentity(logicalID)
	if err != nil {
		return nil, false
	}
	status := authority.Status(identity, field)
	data, err := json.Marshal(credentialclient.CredentialStatus{
		Identity: string(status.Identity), Field: status.Field, Version: status.Version, Configured: status.Configured,
		Provider: status.Provider, ProviderState: string(status.ProviderState), ProviderDetail: status.ProviderDetail,
	})
	if err != nil {
		return nil, false
	}
	return data, true
}

func statusJSON(ctx context.Context, logicalID, field string) ([]byte, error) {
	attempt, hasAttempt := ctx.Value(credentialClientContextKey{}).(credentialClientInitResult)
	client := attempt.client
	if client == nil {
		clientErr := attempt.err
		if !hasAttempt || clientErr == nil {
			client, clientErr = open()
		}
		if clientErr != nil {
			// The client refuses to exist while its store is unavailable —
			// exactly when readiness must say why. Status is metadata-only, so
			// ask the authority itself: an absent store then reads as
			// "absent, run `vrooli credentials store init`" instead of
			// "credential transport is unavailable".
			if direct, ok := authorityStatusJSON(logicalID, field); ok {
				return direct, nil
			}
			return nil, clientErr
		}
	}
	status, err := client.Status(ctx, logicalID, field)
	if err != nil {
		return nil, err
	}
	return json.Marshal(status)
}
