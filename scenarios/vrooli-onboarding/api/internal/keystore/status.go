package keystore

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/internal/credentialspec"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	readinessdomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/readiness"
)

const (
	evidenceUnavailable = "unavailable"
	Unverified          = "unverified"
	Pending             = "pending"
	deferred            = "deferred"
	statusBudget        = time.Second
	// Readiness should provide a useful first interaction even when the
	// recovery doctor is inspecting a slow or locked native store. A complete
	// diagnosis remains available through the dedicated credentials surface;
	// readiness reports the timeout as an explicit retryable condition.
	DoctorBudget                     = time.Second
	readinessDoctorInitialGrace      = 50 * time.Millisecond
	credentialDiagnosisCacheTTL      = 15 * time.Second
	credentialStoreReadinessCacheTTL = 15 * time.Second
)

type DiagnosisAnswer struct {
	Recovery readinessdomain.Recovery `json:"recovery"`
}

type credentialStoreReadinessCacheState struct {
	sync.Mutex
	// turn counts how often the answer was dropped. A look that began before
	// that says nothing any more.
	turn      int
	item      readinessdomain.Host
	ready     bool
	running   bool
	checkedAt time.Time
}

var credentialStoreReadinessCache credentialStoreReadinessCacheState

type credentialDiagnosisCacheState struct {
	sync.Mutex
	root      string
	output    []byte
	err       error
	ready     bool
	running   bool
	checkedAt time.Time
}

var credentialDiagnosisCache credentialDiagnosisCacheState

var StatusCommand = func(ctx context.Context, logicalID, field string) ([]byte, error) {
	return statusJSON(ctx, logicalID, field)
}

// StoreAnswers asks the key store that this computer uses, whichever kind it is:
// that of the desktop, or Vrooli's own locked file on a computer without one.
var StoreAnswers = func() error {
	authority, err := Authority()
	if err != nil {
		return err
	}
	return authority.Availability()
}

// ForgetStoreCheck drops what the key store said last, so that the next caller
// gets what is so now.
func ForgetStoreCheck() {
	credentialStoreReadinessCache.Lock()
	credentialStoreReadinessCache.turn++
	credentialStoreReadinessCache.item = readinessdomain.Host{}
	credentialStoreReadinessCache.ready = false
	credentialStoreReadinessCache.running = false
	credentialStoreReadinessCache.checkedAt = time.Time{}
	credentialStoreReadinessCache.Unlock()
}

func forgetDiagnosis() {
	credentialDiagnosisCache.Lock()
	credentialDiagnosisCache.root = ""
	credentialDiagnosisCache.output = nil
	credentialDiagnosisCache.err = nil
	credentialDiagnosisCache.ready = false
	credentialDiagnosisCache.running = false
	credentialDiagnosisCache.checkedAt = time.Time{}
	credentialDiagnosisCache.Unlock()
}

// Diagnosis keeps the recovery doctor off the critical
// path after a short grace period. The doctor may inspect a large inventory or
// a locked native store; readiness can show an explicit pending blocker while
// the bounded result is cached for the next request.
func Diagnosis(ctx context.Context, root string) ([]byte, bool, error) {
	now := time.Now()
	credentialDiagnosisCache.Lock()
	if credentialDiagnosisCache.root == root && credentialDiagnosisCache.ready && now.Sub(credentialDiagnosisCache.checkedAt) < credentialDiagnosisCacheTTL {
		output := append([]byte(nil), credentialDiagnosisCache.output...)
		err := credentialDiagnosisCache.err
		credentialDiagnosisCache.Unlock()
		return output, false, err
	}
	if credentialDiagnosisCache.root == root && credentialDiagnosisCache.running {
		credentialDiagnosisCache.Unlock()
		return nil, true, nil
	}
	credentialDiagnosisCache.root = root
	credentialDiagnosisCache.output = nil
	credentialDiagnosisCache.err = nil
	credentialDiagnosisCache.ready = false
	credentialDiagnosisCache.running = true
	credentialDiagnosisCache.Unlock()
	doctorCommand := DoctorCommand

	resultCh := make(chan struct {
		output []byte
		err    error
	}, 1)
	go func(parent context.Context) {
		doctorCtx, cancel := context.WithTimeout(context.WithoutCancel(parent), DoctorBudget)
		defer cancel()
		output, err := doctorCommand(doctorCtx)
		credentialDiagnosisCache.Lock()
		if credentialDiagnosisCache.root == root {
			credentialDiagnosisCache.output = append([]byte(nil), output...)
			credentialDiagnosisCache.err = err
			credentialDiagnosisCache.ready = true
			credentialDiagnosisCache.running = false
			credentialDiagnosisCache.checkedAt = time.Now()
		}
		credentialDiagnosisCache.Unlock()
		resultCh <- struct {
			output []byte
			err    error
		}{output: output, err: err}
	}(ctx)

	timer := time.NewTimer(readinessDoctorInitialGrace)
	defer timer.Stop()
	select {
	case result := <-resultCh:
		return result.output, false, result.err
	case <-timer.C:
		return nil, true, nil
	}
}

// CheckStore is deliberately asynchronous. A native Secret
// Service or Keychain can stall while waiting on a desktop session, and that
// probe is only one input to readiness. Returning an explicit pending fact
// keeps the page responsive while preserving the completion blocker until the
// cached probe has a terminal result.
func CheckStore(ctx context.Context) readinessdomain.Host {
	now := time.Now()
	credentialStoreReadinessCache.Lock()
	if credentialStoreReadinessCache.ready && now.Sub(credentialStoreReadinessCache.checkedAt) < credentialStoreReadinessCacheTTL {
		item := credentialStoreReadinessCache.item
		credentialStoreReadinessCache.Unlock()
		return item
	}
	if credentialStoreReadinessCache.running {
		credentialStoreReadinessCache.Unlock()
		return pendingCredentialStoreReadiness()
	}
	credentialStoreReadinessCache.running = true
	turn := credentialStoreReadinessCache.turn
	credentialStoreReadinessCache.Unlock()
	answers := StoreAnswers

	go func(parent context.Context) {
		probeCtx, cancel := context.WithTimeout(context.WithoutCancel(parent), 2*time.Second)
		defer cancel()
		item := storeRow(probeCtx, answers)
		credentialStoreReadinessCache.Lock()
		defer credentialStoreReadinessCache.Unlock()
		if credentialStoreReadinessCache.turn != turn {
			return
		}
		credentialStoreReadinessCache.item = item
		credentialStoreReadinessCache.ready = true
		credentialStoreReadinessCache.running = false
		credentialStoreReadinessCache.checkedAt = time.Now()
	}(ctx)
	return pendingCredentialStoreReadiness()
}

func pendingCredentialStoreReadiness() readinessdomain.Host {
	return readinessdomain.Host{Item: readinessdomain.Item{
		Name: "credential_store", Category: "system", Status: "pending",
		Detail:      "credential store status is being checked",
		Remediation: "Retry readiness in a moment to refresh the credential store status.",
	}, Kind: "credential_store", Required: true}
}

// storeRow waits for the store as long as ctx lasts. One that says nothing by then
// is not known to be broken.
func storeRow(ctx context.Context, answers func() error) readinessdomain.Host {
	row := readinessdomain.Host{Item: readinessdomain.Item{Name: "credential_store", Category: "system", Status: "ready"}, Kind: "credential_store", Required: true}
	said := make(chan error, 1)
	go func() { said <- answers() }()
	var err error
	select {
	case err = <-said:
	case <-ctx.Done():
		row.Status, row.Detail = "unresponsive", "The key store of this computer does not answer."
		row.Remediation = "Look again in a moment. If it stays like this, sign in to this computer again."
		return row
	}
	switch {
	case err == nil:
	case errors.Is(err, credentialauthority.ErrProviderAbsent):
		row.Status, row.Detail = "missing", "This computer has no key store yet."
		row.Remediation = "Run `vrooli setup` on this computer. It makes one."
	default:
		slog.WarnContext(ctx, "the key store cannot be opened", "error", err)
		row.Status, row.Detail = "locked", "The key store of this computer is locked."
		row.Remediation = "Run `vrooli setup` on this computer. It opens the store, or asks what it needs for that."
	}
	return row
}

// CheckAll reads optional keys too: a key that was just
// given must be seen as given, also when nothing needs it.
func CheckAll(ctx context.Context, closure installation.Closure) ([]readinessdomain.Credential, error) {
	root, err := installation.Catalog()
	if err != nil {
		return nil, err
	}
	refs, err := references(root, closure)
	if err != nil {
		return nil, err
	}
	credentials := checkWith(ctx, refs, true)
	Sort(credentials)
	return credentials, nil
}

// The credential client treats nil as every manifest. Keep empty selections
// explicit. A missing required manifest stays a named readiness blocker but
// has no key declarations and must not hide the other rows.
func credentialScope(closure installation.Closure) credentialclient.Scope {
	scope := credentialclient.Scope{
		IncludeProject: installation.IsRepository(),
		Scenarios:      make([]string, 0, len(closure.Scenarios)),
		Resources:      make([]string, 0, len(closure.Resources)),
	}
	for _, member := range closure.Scenarios {
		scope.Scenarios = append(scope.Scenarios, member.Name)
	}
	for _, member := range closure.Resources {
		if !member.MissingManifest {
			scope.Resources = append(scope.Resources, member.Name)
		}
	}
	return scope
}

func references(root string, closure installation.Closure) ([]credentialclient.CredentialRef, error) {
	// This is the contextual onboarding projection. Managed identities such as
	// the release-authority key remain visible through the global doctor and
	// recovery projection, but must not become setup tasks merely because they
	// exist on the host. Only selected scenarios/resources and project-owned
	// declarations belong in this closure-scoped list.
	return credentialclient.DescriptorsForScope(root, credentialScope(closure))
}

func Addresses(credentials []readinessdomain.Credential) map[string]struct{} {
	addresses := make(map[string]struct{}, len(credentials))
	for _, credential := range credentials {
		address := strings.TrimSpace(credential.LogicalID) + ":" + strings.TrimSpace(credential.Field)
		if strings.Trim(address, ":") == "" {
			continue
		}
		addresses[address] = struct{}{}
	}
	return addresses
}

func HasAny(credentials []readinessdomain.Credential, addresses []string) bool {
	contextual := Addresses(credentials)
	for _, address := range addresses {
		if _, ok := contextual[strings.TrimSpace(address)]; ok {
			return true
		}
	}
	return false
}

func check(ctx context.Context, refs []credentialclient.CredentialRef) []readinessdomain.Credential {
	return checkWith(ctx, refs, false)
}

func checkWith(ctx context.Context, refs []credentialclient.CredentialRef, probeOptional bool) []readinessdomain.Credential {
	items := make([]readinessdomain.Credential, len(refs))
	if len(refs) == 0 {
		return items
	}
	for index := range refs {
		items[index] = credentialReadinessItem(refs[index])
	}
	for index, ref := range refs {
		if ref.Required || probeOptional {
			continue
		}
		items[index].Status = deferred
		items[index].Detail = "Optional credential status is checked when a selected capability requires it."
		items[index].EvidenceStatus = deferred
		items[index].EvidenceDetail = "This optional input is visible for later setup but does not block the current readiness check."
		items[index].EvidenceNextAction = "optional-credential"
	}
	shouldProbe := false
	for _, ref := range refs {
		if ref.Required || probeOptional {
			shouldProbe = true
			break
		}
	}
	if !shouldProbe {
		return items
	}
	statusContext := ctx
	clientContext, cancelClient := context.WithTimeout(ctx, statusBudget)
	client, clientErr := clientWithin(clientContext)
	clientWaitEnded := clientContext.Err() != nil
	cancelClient()
	if clientWaitEnded {
		if ctx.Err() == nil {
			for index, ref := range refs {
				if ref.Required || probeOptional {
					markCredentialStatusPending(&items[index])
				}
			}
		}
		return items
	}
	statusContext = context.WithValue(ctx, credentialClientContextKey{}, credentialClientInitResult{client: client, err: clientErr})
	workers := 32
	if len(refs) < workers {
		workers = len(refs)
	}
	indices := make(chan int)
	var group sync.WaitGroup
	group.Add(workers)
	for worker := 0; worker < workers; worker++ {
		go func() {
			defer group.Done()
			for index := range indices {
				ref := refs[index]
				if !ref.Required && !probeOptional {
					continue
				}
				field := fieldOr(ref.Field)
				item := items[index]
				// Status is a metadata-only probe. A slow provider must not hold
				// the whole credentials page open; the card can show the resulting
				// unsupported/deferred state and the operator can retry.
				probeContext, cancel := context.WithTimeout(statusContext, statusBudget)
				type statusResult struct {
					output []byte
					err    error
				}
				resultCh := make(chan statusResult, 1)
				go func() {
					output, statusErr := StatusCommand(probeContext, ref.LogicalID, field)
					resultCh <- statusResult{output: output, err: statusErr}
				}()
				var output []byte
				var statusErr error
				probeTimedOut := false
				select {
				case result := <-resultCh:
					output, statusErr = result.output, result.err
				case <-probeContext.Done():
					probeTimedOut = true
				}
				cancel()
				if probeTimedOut {
					markCredentialStatusPending(&item)
				} else if statusErr != nil {
					item.Status = "unsupported"
					// Keep the authority's own reason. A fixed "native credential
					// authority unavailable" hid why a store could not answer, and
					// the operator was sent to a doctor run that reported a
					// different, healthy-looking condition.
					item.Detail = "the credential authority could not answer: " + strings.TrimSpace(statusErr.Error())
					item.EvidenceDetail = "The credential provider could not answer this check; readiness remains unknown."
					item.EvidenceNextAction = "retry-credential-verification"
				} else {
					var status struct {
						Configured     bool   `json:"configured"`
						Version        string `json:"version,omitempty"`
						ProviderState  string `json:"provider_state,omitempty"`
						ProviderDetail string `json:"provider_detail,omitempty"`
					}
					if err := json.Unmarshal(output, &status); err != nil {
						item.Status = "unsupported"
						item.Detail = "credential authority returned an invalid status response"
						item.EvidenceDetail = "The credential provider returned an invalid readiness response; retry the check."
						item.EvidenceNextAction = "retry-credential-verification"
					} else if providerState := strings.TrimSpace(status.ProviderState); providerState != "" && providerState != "available" {
						item.ProviderState = providerState
						item.ProviderDetail = strings.TrimSpace(status.ProviderDetail)
						item.Status = "unsupported"
						item.Detail = credentialProviderReadinessDetail(providerState, item.ProviderDetail)
						item.EvidenceDetail = "The credential address cannot be evaluated until its provider is available; readiness remains unknown."
						item.EvidenceNextAction = "retry-credential-verification"
					} else if status.Configured {
						item.ProviderState = strings.TrimSpace(status.ProviderState)
						item.ProviderDetail = strings.TrimSpace(status.ProviderDetail)
						item.Status = "configured"
						item.EvidenceCredentialVersion = status.Version
						item.EvidenceStatus = Unverified
						if NeedsUse(item) {
							item.EvidenceDetail = "The value is stored, but its owning provider has not supplied the evidence required for readiness."
							item.EvidenceNextAction = "verify-credential"
						} else {
							item.EvidenceDetail = "The value is stored, but its owning provider has not supplied verification evidence."
						}
					} else if FromPerson(item) {
						item.ProviderState = strings.TrimSpace(status.ProviderState)
						item.ProviderDetail = strings.TrimSpace(status.ProviderDetail)
						item.EvidenceNextAction = "provision-credential"
					} else {
						item.ProviderState = strings.TrimSpace(status.ProviderState)
						item.ProviderDetail = strings.TrimSpace(status.ProviderDetail)
						item.EvidenceNextAction = "retry-credential-verification"
					}
				}
				items[index] = item
			}
		}()
	}
	for index := range refs {
		indices <- index
	}
	close(indices)
	group.Wait()
	return items
}

func markCredentialStatusPending(item *readinessdomain.Credential) {
	item.Status = Pending
	item.Detail = "credential authority is still checking this address"
	item.EvidenceDetail = "The provider did not answer within the readiness budget; retry to refresh this status."
	item.EvidenceNextAction = "retry-credential-verification"
}

func credentialProviderReadinessDetail(providerState, providerDetail string) string {
	if providerDetail != "" {
		return providerDetail
	}
	switch providerState {
	case "absent":
		return "the credential provider is not available on this host"
	case "unavailable":
		return "the credential provider is temporarily unavailable"
	default:
		return "the credential provider returned an unsupported state"
	}
}

func credentialReadinessItem(ref credentialclient.CredentialRef) readinessdomain.Credential {
	item := readinessdomain.Credential{
		Version: ref.Version, Resource: ref.Resource, LogicalID: ref.LogicalID, Field: fieldOr(ref.Field),
		Owner: ref.Owner, SourceRef: ref.SourceRef, Kind: ref.Kind, ConsumerRefs: append([]string(nil), ref.ConsumerRefs...),
		Provider: ref.Provider, AppliesWhen: ref.AppliesWhen, Tiers: append([]string(nil), ref.Tiers...), RequirementGroup: ref.RequirementGroup,
		CompanionSettings: append([]string(nil), ref.CompanionSettings...), CompanionCredentials: append([]string(nil), ref.CompanionCredentials...), AcquisitionRef: ref.AcquisitionRef,
		VerificationRef: ref.VerificationRef, RecoveryRef: ref.RecoveryRef, HelpRef: ref.HelpRef, EvidencePolicy: ref.EvidencePolicy, ProviderVersion: ref.ProviderVersion,
		MigrationDiagnostics: append([]credentialspec.MigrationDiagnostic(nil), ref.MigrationDiagnostics...),
		Provenance:           readinessCredentialProvenance(ref.Provenance), Label: ref.Label, Description: ref.Description, Placeholder: ref.Placeholder,
		ObtainURL: ref.ObtainURL, Required: ref.Required, Provisioning: ref.Provisioning, DerivedFrom: ref.DerivedFrom,
		Status: "unconfigured", EvidenceStatus: evidenceUnavailable, EvidenceDetail: "No stored value is available to verify.",
	}
	if FromPerson(item) {
		item.EvidenceNextAction = "provision-credential"
	} else {
		item.EvidenceNextAction = "retry-credential-verification"
	}
	return item
}

func readinessCredentialProvenance(values []credentialclient.CredentialProvenance) []readinessdomain.CredentialProvenance {
	result := make([]readinessdomain.CredentialProvenance, 0, len(values))
	for _, value := range values {
		consumers := make([]readinessdomain.CredentialConsumerProvenance, 0, len(value.Consumers))
		for _, consumer := range value.Consumers {
			consumers = append(consumers, readinessdomain.CredentialConsumerProvenance{
				LogicalID: consumer.LogicalID, AddressPattern: consumer.AddressPattern, Field: consumer.Field, Kind: consumer.Kind,
				Consumer: consumer.Consumer, SourceRef: consumer.SourceRef, Required: consumer.Required, Reason: consumer.Reason,
				Tiers: append([]string(nil), consumer.Tiers...),
			})
		}
		result = append(result, readinessdomain.CredentialProvenance{
			Version: value.Version, Owner: value.Owner, SourceRef: value.SourceRef, Kind: value.Kind, Provider: value.Provider, AppliesWhen: value.AppliesWhen, Tiers: append([]string(nil), value.Tiers...), RequirementGroup: value.RequirementGroup, ConsumerRefs: append([]string(nil), value.ConsumerRefs...),
			CompanionSettings: append([]string(nil), value.CompanionSettings...), CompanionCredentials: append([]string(nil), value.CompanionCredentials...), AcquisitionRef: value.AcquisitionRef, VerificationRef: value.VerificationRef, RecoveryRef: value.RecoveryRef, HelpRef: value.HelpRef, EvidencePolicy: value.EvidencePolicy, ProviderVersion: value.ProviderVersion,
			Env: value.Env, Label: value.Label,
			Description: value.Description, Placeholder: value.Placeholder, ObtainURL: value.ObtainURL, Provisioning: value.Provisioning,
			DerivedFrom: value.DerivedFrom, Required: value.Required, Consumers: consumers,
		})
	}
	return result
}

// Sort keeps one ordering for every credential surface, so
// the project scope lands in the same place on the API, the UI, and the CLI.
// The address is part of the key because owner and field alone are not unique.
func Sort(items []readinessdomain.Credential) {
	sort.Slice(items, func(i, j int) bool {
		left := items[i].Resource + "\x00" + items[i].LogicalID + "\x00" + items[i].Field
		right := items[j].Resource + "\x00" + items[j].LogicalID + "\x00" + items[j].Field
		return left < right
	})
}

// NeedsUse interprets the small, provider-neutral
// policy vocabulary. A descriptor may still expose unverified storage state
// for advisory policies, but release-required policies cannot satisfy
// onboarding completion from storage presence alone.
func NeedsUse(credential readinessdomain.Credential) bool {
	switch strings.ToLower(strings.TrimSpace(credential.EvidencePolicy)) {
	case "required", "verify-required", "operation-required", "release-required", "always":
		return true
	default:
		return false
	}
}

// FromPerson reports whether a person has to provide this
// value. It mirrors credentialspec.Descriptor.OperatorSupplied for the
// readiness projection, which carries the provisioning kind as a plain string.
func FromPerson(credential readinessdomain.Credential) bool {
	switch strings.TrimSpace(credential.Provisioning) {
	case "derived", "generated":
		return false
	default:
		return true
	}
}
