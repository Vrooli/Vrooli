package lifecycle

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	apilifecycle "github.com/vrooli/api-core/lifecycle"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

func validateComponentStopStanding(scenario string, prepared, quiesced *commonv1.LifecycleStanding) error {
	if err := validateStatusStanding(scenario, quiesced); err != nil {
		return err
	}
	if !quiesced.GetAdmissionClosed() || !quiesced.GetComponentStopReady() || quiesced.GetProviderInstanceId() != prepared.GetProviderInstanceId() || quiesced.GetOperationId() != prepared.GetOperationId() || quiesced.GetFenceToken() != prepared.GetFenceToken() || quiesced.GetRevision() != prepared.GetRevision() {
		return fmt.Errorf("lifecycle provider %q changed fence or has not quiesced owned work", scenario)
	}
	if quiesced.GetQuiescencePending() || quiesced.GetAdmitting() != 0 {
		return fmt.Errorf("lifecycle provider %q still requires owner quiescence or has admitted work", scenario)
	}
	expected := map[string]string{}
	for _, c := range prepared.GetManagedComponents() {
		if c.GetName() == "" || c.GetGeneration() == "" || expected[c.GetName()] != "" {
			return fmt.Errorf("invalid prepared component inventory")
		}
		expected[c.GetName()] = c.GetGeneration()
	}
	if len(expected) != len(quiesced.GetManagedComponents()) {
		return fmt.Errorf("managed component inventory changed during quiescence")
	}
	for _, c := range quiesced.GetManagedComponents() {
		if expected[c.GetName()] != c.GetGeneration() || c.GetGeneration() == "" {
			return fmt.Errorf("managed component generation changed during quiescence")
		}
		delete(expected, c.GetName())
	}
	return nil
}

func scenarioDeclaresPortEnv(item scenario.Scenario, envVar string) bool {
	for _, port := range item.Manifest.Ports {
		if strings.EqualFold(strings.TrimSpace(port.EnvVar), strings.TrimSpace(envVar)) {
			return true
		}
	}
	return false
}

func validateStatusStanding(scenario string, standing *commonv1.LifecycleStanding) error {
	if standing == nil {
		return fmt.Errorf("lifecycle provider %q returned no standing", scenario)
	}
	if standing.GetAdmitting() < 0 || standing.GetRemaining() < 0 {
		return fmt.Errorf("lifecycle provider %q returned negative admitted or remaining work counts", scenario)
	}
	if strings.TrimSpace(standing.GetProvider()) != scenario || strings.TrimSpace(standing.GetProviderInstanceId()) == "" {
		return fmt.Errorf("lifecycle provider %q returned mismatched or incomplete provider identity", scenario)
	}
	if !standing.GetInventoryComplete() {
		detail := lifecycleInventoryDiagnostic(standing)
		if detail == "" {
			return fmt.Errorf("lifecycle provider %q returned incomplete lifecycle inventory", scenario)
		}
		return fmt.Errorf("lifecycle provider %q returned incomplete lifecycle inventory (%s)", scenario, detail)
	}
	if standing.GetAdmissionClosed() && (strings.TrimSpace(standing.GetOperationId()) == "" || strings.TrimSpace(standing.GetFenceToken()) == "") {
		return fmt.Errorf("lifecycle provider %q reports a closed fence without an operation ID and token", scenario)
	}
	if reportedScenario := strings.TrimSpace(standing.GetScenario()); reportedScenario != "" && reportedScenario != scenario {
		return fmt.Errorf("lifecycle provider %q returned standing for scenario %q", scenario, reportedScenario)
	}
	return nil
}

// lifecycleInventoryDiagnostic includes bounded aggregate counts in a refusal
// without copying provider-authored strings into control-plane errors or logs.
func lifecycleInventoryDiagnostic(standing *commonv1.LifecycleStanding) string {
	if standing == nil {
		return ""
	}
	var blockers, blocking, overrideable, unknown, unspecified int
	for _, blocker := range standing.GetBlockers() {
		if blocker == nil {
			continue
		}
		blockers++
		switch blocker.GetDisposition() {
		case commonv1.LifecycleBlockerDisposition_LIFECYCLE_BLOCKER_DISPOSITION_BLOCKING:
			blocking++
		case commonv1.LifecycleBlockerDisposition_LIFECYCLE_BLOCKER_DISPOSITION_OVERRIDEABLE:
			overrideable++
		case commonv1.LifecycleBlockerDisposition_LIFECYCLE_BLOCKER_DISPOSITION_UNKNOWN:
			unknown++
		default:
			unspecified++
		}
	}
	var work, components int
	for _, item := range standing.GetWork() {
		if item != nil {
			work++
		}
	}
	for _, component := range standing.GetManagedComponents() {
		if component != nil {
			components++
		}
	}
	return fmt.Sprintf("inventory counts: blockers=%d (blocking=%d, overrideable=%d, unknown=%d, unspecified=%d), work=%d, managed_components=%d", blockers, blocking, overrideable, unknown, unspecified, work, components)
}

func validateDrainedStanding(scenario, operationID string, prepared, drained *commonv1.LifecycleStanding) error {
	if err := validateDrainedOperation(scenario, operationID, drained); err != nil {
		return err
	}
	if drained.GetProvider() != prepared.GetProvider() || drained.GetProviderInstanceId() != prepared.GetProviderInstanceId() {
		return fmt.Errorf("lifecycle provider %q drain changed provider identity", scenario)
	}
	if drained.GetFenceToken() != prepared.GetFenceToken() || drained.GetRevision() != prepared.GetRevision() {
		return fmt.Errorf("lifecycle provider %q drain changed fence identity", scenario)
	}
	if drained.GetInterlock() != prepared.GetInterlock() || drained.GetFencePersistence() != prepared.GetFencePersistence() {
		return fmt.Errorf("lifecycle provider %q drain changed fence persistence contract", scenario)
	}
	return nil
}

func validateDrainedOperation(scenario, operationID string, drained *commonv1.LifecycleStanding) error {
	if err := validateStatusStanding(scenario, drained); err != nil {
		return err
	}
	if drained.GetOperationId() != operationID {
		return fmt.Errorf("lifecycle provider %q drain returned operation %q, want %q", scenario, drained.GetOperationId(), operationID)
	}
	if !drained.GetAdmissionClosed() {
		return fmt.Errorf("lifecycle provider %q reopened admission while draining", scenario)
	}
	if drained.GetQuiescencePending() || drained.GetAdmitting() != 0 || drained.GetRemaining() != 0 || len(drained.GetBlockers()) != 0 {
		return fmt.Errorf("lifecycle provider %q reports drained with pending owner quiescence or work", scenario)
	}
	if !drained.GetDrained() {
		return fmt.Errorf("lifecycle provider %q did not report drained work", scenario)
	}
	return nil
}

// resumeAtReplacement reconnects to the successful replacement, whose allocated API
// port may differ from the predecessor used to prepare the fence. Identity and
// durable-fence checks in resume still govern whether a token may be replayed.
func (f *providerFence) resumeAtReplacement(ctx context.Context, replacement Result) error {
	if f == nil || !f.active {
		return nil
	}
	client, err := replacementProvider(f.scenario, replacement)
	if err != nil {
		return err
	}
	f.client = client
	return f.resume(ctx)
}

func replacementProvider(slug string, replacement Result) (*apilifecycle.Client, error) {
	ports := replacement.AllocatedPorts
	// Fresh starts report manifest port names, while reused registry views
	// report environment names. Resolve both against the API declaration.
	port := ports["API_PORT"]
	for _, declared := range replacement.Scenario.Manifest.SortedPorts() {
		if declared.EnvVar != "API_PORT" {
			continue
		}
		if allocated, ok := ports[declared.Name]; ok {
			if port != 0 && port != allocated {
				return nil, fmt.Errorf("replacement lifecycle provider %q reports conflicting API ports", slug)
			}
			port = allocated
		}
	}
	if port <= 0 || port > 65535 {
		return nil, fmt.Errorf("replacement lifecycle provider %q has no valid API port", slug)
	}
	return apilifecycle.NewClient(&http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, fmt.Sprintf("http://127.0.0.1:%d", port))
}

// A failed launch may leave no listening predecessor to prepare on the next
// start. The durable owner can still be closed while its health probe passes.
// Recover only a terminal, registry-linked attempt for this exact instance.
// Status and Resume form a compare-and-swap. Never infer permission from the
// presence of a maintenance token or loopback listener alone.
func recoverColdAdmission(ctx context.Context, replacement Result, prior *scenarioruntime.StartOperation, link func(string) error) error {
	if prior == nil || replacement.AlreadyRunning || prior.FenceOperationID == "" ||
		(prior.Operation != lifecycleOperationRestart && prior.Operation != lifecycleOperationStart) ||
		(prior.Status != scenarioruntime.StartOperationStatusFailed && prior.Status != scenarioruntime.StartOperationStatusAbandoned) {
		return nil
	}
	item := replacement.Scenario
	key := scenarioruntime.InstanceKey{Scenario: item.Slug, Variant: item.Variant}.Normalize()
	if prior.Scenario != key.Scenario || prior.Variant != key.Variant || isExecutionOwner(item.Slug) || !scenarioDeclaresPortEnv(item, "API_PORT") {
		return nil
	}
	client, err := replacementProvider(item.Slug, replacement)
	if err != nil {
		return err
	}
	status, err := client.Status(ctx, &commonv1.LifecycleStatusRequest{})
	if err != nil {
		return fmt.Errorf("read replacement maintenance status: %w", err)
	}
	standing := status.GetStanding()
	if err := validateStatusStanding(item.Slug, standing); err != nil {
		return err
	}
	if !standing.GetAdmissionClosed() {
		return nil
	}
	if standing.GetFencePersistence() != commonv1.LifecycleFencePersistence_LIFECYCLE_FENCE_PERSISTENCE_OPERATION_DURABLE ||
		standing.GetInterlock() == "" || standing.GetRevision() < 1 {
		return fmt.Errorf("replacement provider %q lacks a durable maintenance identity", item.Slug)
	}
	if err := validateDrainedOperation(item.Slug, prior.FenceOperationID, standing); err != nil {
		return err
	}
	if err := link(prior.FenceOperationID); err != nil {
		return err
	}
	response, err := client.Resume(ctx, &commonv1.LifecycleResumeRequest{
		OperationId: prior.FenceOperationID, FenceToken: standing.GetFenceToken(), Revision: standing.GetRevision(),
	})
	if err != nil {
		return fmt.Errorf("resume inherited maintenance operation: %w", err)
	}
	opened := response.GetStanding()
	if err := validateStatusStanding(item.Slug, opened); err != nil {
		return err
	}
	if opened.GetProviderInstanceId() != standing.GetProviderInstanceId() || opened.GetAdmissionClosed() {
		return fmt.Errorf("replacement provider %q did not reopen admission", item.Slug)
	}
	return nil
}

func (f *providerFence) resume(ctx context.Context) error {
	if f == nil || !f.active {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	status, err := f.client.Status(ctx, &commonv1.LifecycleStatusRequest{})
	if err != nil {
		return fmt.Errorf("read lifecycle provider generation before resume: %w", err)
	}
	standing := status.GetStanding()
	if err := validateStatusStanding(f.scenario, standing); err != nil {
		return err
	}
	if f.recoveryTokenDigest != "" && !standing.GetAdmissionClosed() && standing.GetProviderInstanceId() == f.providerInstanceID {
		return fmt.Errorf("retained provider %q opened before its recorded fence was resumed", f.scenario)
	}
	if f.recoveryTokenDigest != "" && standing.GetAdmissionClosed() {
		if standing.GetOperationId() != f.operationID || standing.GetRevision() != f.revision || standing.GetInterlock() != f.interlock ||
			standing.GetFenceToken() == "" || fenceTokenDigest(standing.GetFenceToken()) != f.recoveryTokenDigest ||
			!standing.GetDrained() || !standing.GetInventoryComplete() || standing.GetQuiescencePending() || standing.GetAdmitting() != 0 || standing.GetRemaining() != 0 || len(standing.GetBlockers()) != 0 {
			return fmt.Errorf("retained provider %q does not match the drained operation", f.scenario)
		}
		f.token = standing.GetFenceToken()
	}
	if standing.GetProviderInstanceId() != f.providerInstanceID {
		if !standing.GetAdmissionClosed() {
			if f.persistence == commonv1.LifecycleFencePersistence_LIFECYCLE_FENCE_PERSISTENCE_OPERATION_DURABLE {
				return fmt.Errorf("replacement lifecycle provider %q opened without resuming durable fence %q", f.scenario, f.operationID)
			}
			// A process-local provider starts open. Its predecessor's token must
			// never be replayed against the replacement.
			f.active = false
			return nil
		}
		// A durable owner deliberately retains the admission gate across process
		// replacement. Its fresh complete inventory and exact frozen identity
		// must prove the same drained operation. An unspecified predecessor can
		// be upgraded by that explicit durable proof; a known process-local
		// predecessor cannot. None of these safety facts creates authorization.
		if f.recoveryFenceOperationID != "" && f.recoveryFenceOperationID == standing.GetOperationId() &&
			f.recoveryReason != "" && standing.GetFencePersistence() == commonv1.LifecycleFencePersistence_LIFECYCLE_FENCE_PERSISTENCE_OPERATION_DURABLE &&
			standing.GetDrained() && !standing.GetQuiescencePending() && standing.GetAdmitting() == 0 && standing.GetRemaining() == 0 && len(standing.GetBlockers()) == 0 {
			if f.recoveryLog != nil {
				f.recoveryLog(standing.GetOperationId(), standing.GetRevision())
			}
			resumed, err := f.client.Resume(ctx, &commonv1.LifecycleResumeRequest{OperationId: standing.GetOperationId(), FenceToken: standing.GetFenceToken(), Revision: standing.GetRevision()})
			if err != nil {
				return fmt.Errorf("resume retained durable provider fence %q: %w", standing.GetOperationId(), err)
			}
			opened := resumed.GetStanding()
			if err := validateStatusStanding(f.scenario, opened); err != nil {
				return err
			}
			if opened.GetProviderInstanceId() != standing.GetProviderInstanceId() || opened.GetAdmissionClosed() || opened.GetOperationId() != "" {
				return fmt.Errorf("replacement lifecycle provider %q did not confirm durable fence recovery", f.scenario)
			}
			f.active = false
			return nil
		}
		if (f.persistence != commonv1.LifecycleFencePersistence_LIFECYCLE_FENCE_PERSISTENCE_UNSPECIFIED && f.persistence != commonv1.LifecycleFencePersistence_LIFECYCLE_FENCE_PERSISTENCE_OPERATION_DURABLE) ||
			standing.GetFencePersistence() != commonv1.LifecycleFencePersistence_LIFECYCLE_FENCE_PERSISTENCE_OPERATION_DURABLE ||
			f.interlock == "" || standing.GetInterlock() != f.interlock ||
			standing.GetOperationId() != f.operationID || standing.GetFenceToken() != f.token || standing.GetRevision() != f.revision ||
			!standing.GetDrained() || standing.GetQuiescencePending() || standing.GetAdmitting() != 0 || standing.GetRemaining() != 0 || len(standing.GetBlockers()) != 0 {
			return fmt.Errorf("replacement lifecycle provider %q generation %q has no exact drained durable fence proof", standing.GetProvider(), standing.GetProviderInstanceId())
		}
		resumed, err := f.client.Resume(ctx, &commonv1.LifecycleResumeRequest{OperationId: f.operationID, FenceToken: f.token, Revision: f.revision})
		if err != nil {
			return err
		}
		opened := resumed.GetStanding()
		if err := validateStatusStanding(f.scenario, opened); err != nil {
			return err
		}
		if opened.GetProviderInstanceId() != standing.GetProviderInstanceId() || opened.GetAdmissionClosed() {
			return fmt.Errorf("replacement lifecycle provider %q did not confirm reopened admission", f.scenario)
		}
		f.active = false
		return nil
	}
	_, err = f.client.Resume(ctx, &commonv1.LifecycleResumeRequest{OperationId: f.operationID, FenceToken: f.token, Revision: f.revision})
	if err != nil {
		return err
	}
	if f.recoveryTokenDigest != "" {
		status, err := f.client.Status(ctx, &commonv1.LifecycleStatusRequest{})
		if err != nil {
			return err
		}
		opened := status.GetStanding()
		if err := validateStatusStanding(f.scenario, opened); err != nil {
			return err
		}
		if opened.GetProviderInstanceId() != f.providerInstanceID || opened.GetAdmissionClosed() {
			return fmt.Errorf("retained provider %q did not confirm reopened admission", f.scenario)
		}
	}
	f.active = false
	return nil
}
