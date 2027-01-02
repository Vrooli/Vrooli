package inference

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"ai-gateway/internal/caller"
	"ai-gateway/internal/providers"
	"ai-gateway/internal/rolecatalog"
	"ai-gateway/internal/schemagate"

	profilepolicy "github.com/vrooli/ai-provider-go/routing"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
	"google.golang.org/protobuf/proto"
)

var (
	ErrUnavailable      = errors.New("typed inference is unavailable")
	ErrNoEligibleRoute  = errors.New("no eligible source route exists before provider dispatch")
	ErrOutcomeUncertain = errors.New("provider outcome is uncertain; do not dispatch a fallback")
)

const (
	MaxBatchSize = 256

	// MaxBatchConcurrency bounds in-flight provider executions for one batch.
	// It is deliberately modest: the first candidate for every role is a local
	// model whose throughput degrades rather than scales under parallel load.
	MaxBatchConcurrency = 4

	// MaxValidationAttempts is the total number of provider calls one request
	// may make. A second attempt carries the local validator's rejection so the
	// provider can repair its own output. Further attempts rarely converge and
	// would make cost unpredictable for callers.
	MaxValidationAttempts = 2
	// MaxProviderCalls is the largest generic request-level provider execution
	// ceiling accepted by typed inference. Callers may choose a lower bound.
	MaxProviderCalls = 8
)

type Service struct {
	repository       Repository
	gate             schemagate.SchemaGate
	codeRoleContract func(string) (rolecatalog.CodeRoleContract, bool)
	routes           RouteRecorder
	scenarios        caller.Scenarios
}

func NewService(repository Repository, options ...ServiceOption) *Service {
	if repository == nil {
		repository = StaticRepository{}
	}
	service := &Service{repository: repository}
	if lookup, ok := repository.(interface {
		LookupCodeRole(string) (rolecatalog.CodeRoleContract, bool)
	}); ok {
		service.codeRoleContract = lookup.LookupCodeRole
	}
	for _, option := range options {
		option(service)
	}
	return service
}

// ResidencyOwner derives a scenario owner from the process observed on the
// Gateway's request socket. Callers cannot supply or override this identity.
func (s *Service) ResidencyOwner(ctx context.Context) string {
	if s == nil {
		return ""
	}
	return s.scenarios.Of(caller.Await(ctx, callerWait))
}

type residencyLeaseRepository interface {
	AcquireResidencyLease(context.Context, string, string, time.Duration, time.Duration) *inferencev1.AcquireLeaseResponse
	RenewResidencyLease(context.Context, string, string, time.Duration) *inferencev1.RenewLeaseResponse
	ReleaseResidencyLease(context.Context, string, string) *inferencev1.ReleaseLeaseResponse
}

func (s *Service) AcquireResidencyLease(ctx context.Context, role string, dwell, queue time.Duration) *inferencev1.AcquireLeaseResponse {
	owner := s.ResidencyOwner(ctx)
	repository, ok := s.repository.(residencyLeaseRepository)
	if !ok || owner == "" || owner == caller.Unknown {
		return &inferencev1.AcquireLeaseResponse{Status: inferencev1.ResidencyLeaseStatus_RESIDENCY_LEASE_STATUS_REFUSED, Reason: "authenticated_scenario_owner_unavailable"}
	}
	return repository.AcquireResidencyLease(ctx, owner, role, dwell, queue)
}

func (s *Service) RenewResidencyLease(ctx context.Context, leaseID string, dwell time.Duration) *inferencev1.RenewLeaseResponse {
	owner := s.ResidencyOwner(ctx)
	repository, ok := s.repository.(residencyLeaseRepository)
	if !ok || owner == "" || owner == caller.Unknown {
		return &inferencev1.RenewLeaseResponse{Status: inferencev1.ResidencyLeaseStatus_RESIDENCY_LEASE_STATUS_REFUSED, Reason: "authenticated_scenario_owner_unavailable"}
	}
	return repository.RenewResidencyLease(ctx, owner, leaseID, dwell)
}

func (s *Service) ReleaseResidencyLease(ctx context.Context, leaseID string) *inferencev1.ReleaseLeaseResponse {
	owner := s.ResidencyOwner(ctx)
	repository, ok := s.repository.(residencyLeaseRepository)
	if !ok || owner == "" || owner == caller.Unknown {
		return &inferencev1.ReleaseLeaseResponse{}
	}
	return repository.ReleaseResidencyLease(ctx, owner, leaseID)
}

type residencyOwnerContextKey struct{}

// WithResidencyOwner transfers a server-derived owner from the Connect edge to
// the candidate walk without exposing it to the request schema.
func WithResidencyOwner(ctx context.Context, owner string) context.Context {
	return context.WithValue(ctx, residencyOwnerContextKey{}, owner)
}

func residencyOwnerFromContext(ctx context.Context) string {
	owner, _ := ctx.Value(residencyOwnerContextKey{}).(string)
	return owner
}

// Run answers one typed request and records its route event.
func (s *Service) Run(ctx context.Context, request ProviderRequest) *inferencev1.RunResponse {
	ctx, finish := s.beginRoute(ctx, runRoute(request))
	response := s.run(ctx, request)
	finish(runOutcome(response))
	return response
}

func runRoute(request ProviderRequest) routeRequest {
	return routeRequest{operation: OperationRun, role: request.Role, profile: request.Profile, privacyClass: request.PrivacyClass, privacyProvenance: request.PrivacyProvenance}
}

// run answers one typed request without recording it, for callers inside the
// gateway whose own request is the one recorded, such as Decide's enum
// fallback.
func (s *Service) run(ctx context.Context, request ProviderRequest) *inferencev1.RunResponse {
	response := &inferencev1.RunResponse{Usage: &inferencev1.Usage{}}
	if request.RequestDigest == "" {
		request.RequestDigest = canonicalRequestDigest(request)
	}
	schema, err := s.gate.Parse(request.SchemaJSON)
	if err != nil {
		return withError(response, schemaErrorCode(err), err.Error(), schemaConstruct(err))
	}
	return s.runWithSchema(ctx, request, schema, response)
}

func (s *Service) runWithSchema(ctx context.Context, request ProviderRequest, schema map[string]any, response *inferencev1.RunResponse) *inferencev1.RunResponse {
	if validation := validateRunRequest(request); validation != nil {
		return withError(response, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_INVALID_REQUEST, validation.message, validation.construct)
	}
	if !request.CPUOnly && s.runCodeRole(request, schema, response) {
		return response
	}
	if webConsoleCreditsRequest(ctx, request.Role) {
		// This paid request funds one shell command. A schema repair would be
		// a different provider request and cannot use this reservation again.
		request.MaxProviderCalls = 1
		if request.MaxOutputTokens <= 0 {
			request.MaxOutputTokens = webConsoleCommandOutputCap
		}
		if request.MaxOutputTokens > webConsoleCommandOutputCap {
			return withError(response, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_INVALID_REQUEST, "the paid command exceeds its output limit", "max_output_tokens")
		}
	}
	return s.runProviderAttempts(ctx, request, schema, response)
}

func (s *Service) runCodeRole(request ProviderRequest, schema map[string]any, response *inferencev1.RunResponse) bool {
	if s.codeRoleContract != nil {
		contract, declared := s.codeRoleContract(request.Role)
		if declared {
			value, err := evaluateDeclaredCodeRole(contract, schema, request.Source)
			if err != nil {
				if errors.Is(err, ErrCodeRoleCallerSchema) {
					withError(response, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_VALIDATION_FAILED, err.Error(), "schema_json")
					return true
				}
				withError(response, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_INVALID_REQUEST, err.Error(), "source")
				return true
			}
			response.ValueJson = value
			response.Provider = "vrooli-code"
			response.Model = contract.HandlerID
			response.Validated = true
			finalizeUsage(response.Usage)
			return true
		}
	}
	return false
}

func (s *Service) runProviderAttempts(ctx context.Context, request ProviderRequest, schema map[string]any, response *inferencev1.RunResponse) *inferencev1.RunResponse {
	var validationErr error
	for attempt := 0; attempt < MaxValidationAttempts; attempt++ {
		attemptRequest, allowed := providerAttemptRequest(request, response.ProviderCallsMade, attempt, validationErr)
		if !allowed {
			break
		}
		result, err := s.repository.Run(ctx, attemptRequest)
		recordProviderAttempt(response, result, &request)
		if applyRecoveryResult(response, result) {
			return response
		}
		applyProviderResultMetadata(response, result)
		if err != nil {
			return applyProviderError(response, request, err)
		}
		var terminal bool
		terminal, validationErr = validateProviderValue(response, request, result, schema)
		if terminal {
			return response
		}
		if validationErr != nil {
			if webConsoleCreditsRequest(ctx, request.Role) && result.ProviderCallsMade > 0 {
				response.ValueJson = ""
				return applyProviderError(response, request, ErrOutcomeUncertain)
			}
			continue
		}
		return response
	}
	return validationFailure(response, validationErr)
}

type requestValidation struct{ message, construct string }

func validateRunRequest(request ProviderRequest) *requestValidation {
	if validation := validateBasicRunRequest(request); validation != nil {
		return validation
	}
	return validateBrowserRunRequest(request)
}

func validateBasicRunRequest(request ProviderRequest) *requestValidation {
	if err := validatePrivacyProvenance(request.PrivacyProvenance); err != nil {
		return &requestValidation{err.Error(), "privacy_provenance"}
	}
	if request.CPUOnly && (request.Profile != sharedv1.Profile_PROFILE_LOCAL_ONLY || request.SpendLimit != nil ||
		request.RootOperationID != "" || request.BrowserSession != nil || strings.HasPrefix(strings.TrimSpace(request.Role), "browser.")) {
		return &requestValidation{"CPU-only execution requires LOCAL_ONLY and cannot use hosted spend, recovery, or browser bindings", "cpu_only"}
	}
	if request.MaxProviderCalls < 0 || request.MaxProviderCalls > MaxProviderCalls {
		return &requestValidation{fmt.Sprintf("max_provider_calls must be between 0 and %d", MaxProviderCalls), "max_provider_calls"}
	}
	if strings.TrimSpace(request.Source) == "" && len(request.Turns) == 0 && len(request.Attachments) == 0 {
		return &requestValidation{"source is required", "source"}
	}
	if strings.TrimSpace(request.Role) == "" {
		return &requestValidation{"role is required", "role"}
	}
	return nil
}

func validateBrowserRunRequest(request ProviderRequest) *requestValidation {
	if !strings.HasPrefix(strings.TrimSpace(request.Role), "browser.") {
		return nil
	}
	if !validRootOperationID(request.RootOperationID) {
		return &requestValidation{"browser inference requires a caller-generated root_operation_id for exact reservation reconciliation", "root_operation_id"}
	}
	if !validBrowserSessionBinding(request.BrowserSession) {
		return &requestValidation{"browser inference requires its authenticated run, grant and BAS session binding", "browser_session"}
	}
	return nil
}

func providerAttemptRequest(request ProviderRequest, completedCalls int32, attempt int, validationErr error) (ProviderRequest, bool) {
	remaining := request.MaxProviderCalls
	if remaining > 0 {
		remaining -= completedCalls
		if remaining <= 0 {
			return ProviderRequest{}, false
		}
	}
	attemptRequest := request
	attemptRequest.ValidationAttempt = attempt
	attemptRequest.MaxProviderCalls = remaining
	if validationErr != nil {
		attemptRequest.Instruction = repairInstruction(request.Instruction, validationErr)
	}
	return attemptRequest, true
}

func recordProviderAttempt(response *inferencev1.RunResponse, result ProviderResult, request *ProviderRequest) {
	response.ProviderCallsMade += result.ProviderCallsMade
	if result.RightsContextSHA256 == "" {
		return
	}
	request.PriorRightsProvider, request.PriorRightsModel = result.Provider, result.Model
	request.PriorRightsContextSHA256 = result.RightsContextSHA256
}

func applyRecoveryResult(response *inferencev1.RunResponse, result ProviderResult) bool {
	if result.Recovery == nil {
		return false
	}
	response.Recovery = result.Recovery
	response.ValueJson, response.Provider, response.Model = "", "", ""
	response.Validated, response.Applied, response.SpendAuthorization = false, nil, nil
	response.Usage = &inferencev1.Usage{AccountingStatus: result.Recovery.GetAccountingStatus()}
	if result.Recovery.ChargedCredits != nil {
		response.Usage.CreditsCharged = proto.Int64(result.Recovery.GetChargedCredits())
	}
	response.Error = &inferencev1.InferenceError{
		Code:    inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_OUTCOME_UNCERTAIN,
		Message: "hosted inference output is unavailable; reuse root_operation_id to resolve its accounting receipt",
	}
	return true
}

func applyProviderResultMetadata(response *inferencev1.RunResponse, result ProviderResult) {
	response.Provider, response.Model = result.Provider, result.Model
	response.Applied = appliedSettings(result.Applied)
	response.SpendAuthorization = result.SpendAuthorization
	addUsage(response.Usage, usage(result))
}

func applyProviderError(response *inferencev1.RunResponse, request ProviderRequest, err error) *inferencev1.RunResponse {
	code, construct := samplingErrorCode(err)
	message := err.Error()
	if errors.Is(err, ErrOutcomeUncertain) {
		code, construct = inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_OUTCOME_UNCERTAIN, "root_operation_id"
		message = fmt.Sprintf("provider outcome is uncertain; reuse root_operation_id %q for reconciliation and do not switch funding source", request.RootOperationID)
	} else if errors.Is(err, providers.ErrInsufficientCredits) {
		code, construct = inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_UNAVAILABLE, "account_credits"
		message = "The account's available credits or spending limit cannot cover this command."
	} else if errors.Is(err, ErrNoEligibleRoute) {
		code, construct = inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_NO_ELIGIBLE_ROUTE, "source_or_route_eligibility"
		message = "no eligible route is configured for this source and profile; select an available source or ask the account owner to enable or upgrade an eligible route. No model inference was dispatched and funding was not changed"
	}
	if errors.Is(err, ErrRootConflict) || errors.Is(err, ErrRootRequired) {
		code, construct = inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_INVALID_REQUEST, "root_operation_id"
	}
	return withError(response, code, message, construct)
}

func validateProviderValue(response *inferencev1.RunResponse, request ProviderRequest, result ProviderResult, schema map[string]any) (bool, error) {
	if request.CPUOnly && result.CPUWorker == nil {
		withError(response, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_UNAVAILABLE, "provider did not verify CPU-only execution", "cpu_only")
		return true, nil
	}
	response.ValueJson, response.BillingOperationId = result.ValueJSON, result.BillingOperationID
	if IsVisualLocateRole(request.Role) {
		value, err := NormalizeLocateVisualJSON(result.ValueJSON, result.CoordinateConvention, requestAttachments(request))
		if err != nil {
			withError(response, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_VALIDATION_FAILED, err.Error(), "bounds")
			return true, nil
		}
		response.ValueJson = value
	}
	if err := schemagate.ValidateJSON(schema, []byte(response.ValueJson)); err != nil {
		return false, err
	}
	if worker := result.CPUWorker; worker != nil && request.CPUOnly {
		response.CpuWorker = &inferencev1.CPUWorkerReceipt{
			Model: worker.Model, ArtifactDigestSha256: worker.Digest, ObservedAt: worker.ObservedAt.UTC().Format(time.RFC3339Nano),
		}
	}
	response.Validated = true
	finalizeUsage(response.Usage)
	return true, nil
}

func validationFailure(response *inferencev1.RunResponse, validationErr error) *inferencev1.RunResponse {
	return withError(response, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_VALIDATION_FAILED,
		fmt.Sprintf("provider value failed local validation within the provider-call budget: %v", validationErr), "")
}

func validBrowserSessionBinding(binding *inferencev1.BrowserSessionBinding) bool {
	if binding == nil {
		return false
	}
	return validBrowserBindingValue(binding.RunId, 64) && validBrowserBindingValue(binding.SessionId, 128) && validBrowserBindingValue(binding.GrantReceipt, 512)
}

func validBrowserBindingValue(value string, maxBytes int) bool {
	if strings.TrimSpace(value) == "" || strings.TrimSpace(value) != value {
		return false
	}
	if len(value) > maxBytes || strings.ContainsAny(value, "\r\n") {
		return false
	}
	return true
}

// repairInstruction re-asks with the local validator's rejection attached. The
// schema is unchanged; only the caller-intent instruction grows, which keeps
// the schema gate the single description of what is enforceable.
func repairInstruction(original string, validationErr error) string {
	instruction := strings.TrimSpace(original)
	if instruction == "" {
		instruction = "Produce the value described by the schema for the supplied source."
	}
	return instruction +
		"\n\nA previous response was rejected by local schema validation: " + validationErr.Error() +
		"\nReturn one corrected JSON value that satisfies the schema exactly."
}

func (s *Service) RunBatch(ctx context.Context, requests []ProviderRequest) *inferencev1.RunBatchResponse {
	response := &inferencev1.RunBatchResponse{Usage: &inferencev1.Usage{}}
	if len(requests) == 0 {
		return response
	}
	if len(requests) > MaxBatchSize {
		response.Results = []*inferencev1.RunResponse{{Usage: &inferencev1.Usage{}, Error: &inferencev1.InferenceError{
			Code:    inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_INVALID_REQUEST,
			Message: fmt.Sprintf("batch contains %d items; maximum is %d", len(requests), MaxBatchSize), Construct: "items",
		}}}
		return response
	}
	schema, err := s.gate.Parse(requests[0].SchemaJSON)
	if err != nil {
		failure := &inferencev1.RunResponse{Usage: &inferencev1.Usage{}}
		failure.Error = &inferencev1.InferenceError{Code: schemaErrorCode(err), Message: err.Error(), Construct: schemaConstruct(err)}
		response.Results = []*inferencev1.RunResponse{failure}
		return response
	}
	// Results are placed by index so ordering is independent of completion
	// order, which the proto guarantees. schema is read-only from here on and
	// is therefore safe to share across workers.
	results := make([]*inferencev1.RunResponse, len(requests))
	slots := make(chan struct{}, MaxBatchConcurrency)
	var wait sync.WaitGroup
	for index, request := range requests {
		wait.Add(1)
		go func(index int, request ProviderRequest) {
			defer wait.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			itemCtx, finish := s.beginRoute(ctx, runRoute(request))
			results[index] = s.runWithSchema(itemCtx, request, schema, &inferencev1.RunResponse{Usage: &inferencev1.Usage{}})
			finish(runOutcome(results[index]))
		}(index, request)
	}
	wait.Wait()
	for _, result := range results {
		addUsage(response.Usage, result.Usage)
	}
	response.Usage.CreditsCharged = aggregateCredits(results)
	if len(results) != 1 {
		response.Usage.AccountingStatus = ""
	}
	response.Results = results
	return response
}

// Decide answers one decision request and records its route event. Validation
// happens once, so every candidate sees the same well-formed request; the
// repository owns the walk and reaches the typed classify path through the
// unrecorded s.run for its enum fallback, which is part of this request.
func (s *Service) Decide(ctx context.Context, request DecisionRequest) *inferencev1.DecideResponse {
	ctx, finish := s.beginRoute(ctx, decideRoute(request))
	response := s.decide(ctx, request)
	finish(decideOutcome(response))
	return response
}

func decideRoute(request DecisionRequest) routeRequest {
	return routeRequest{operation: OperationDecide, role: request.Role, profile: request.Profile, privacyClass: request.PrivacyClass, privacyProvenance: request.PrivacyProvenance}
}

func (s *Service) decide(ctx context.Context, request DecisionRequest) *inferencev1.DecideResponse {
	if err := validatePrivacyProvenance(request.PrivacyProvenance); err != nil {
		return decideError(&inferencev1.DecideResponse{Usage: &inferencev1.Usage{}}, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_INVALID_REQUEST, err.Error(), "privacy_provenance")
	}
	if err := validatePinResourceRole(request.PinResourceRole); err != nil {
		return decideError(&inferencev1.DecideResponse{Usage: &inferencev1.Usage{}}, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_INVALID_REQUEST, err.Error(), constructPinnedRole)
	}
	if err := ValidateQuestions(request.Questions); err != nil {
		return decisionRefusal(err)
	}
	return s.decideValidated(ctx, request)
}

func (s *Service) decideValidated(ctx context.Context, request DecisionRequest) *inferencev1.DecideResponse {
	if refusal := s.refuseDecision(ctx, request); refusal != nil {
		return refusal
	}
	return s.decisions().DecideBatch(ctx, []DecisionItem{{Ctx: ctx, Request: request}}, s.run)[0]
}

// refuseDecision answers a request that must not reach the walk, or returns
// nil when the request may be walked.
func (s *Service) refuseDecision(ctx context.Context, request DecisionRequest) *inferencev1.DecideResponse {
	if strings.TrimSpace(request.Role) == "" {
		return decideError(&inferencev1.DecideResponse{Usage: &inferencev1.Usage{}}, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_INVALID_REQUEST, "role is required", "role")
	}
	source := strings.ToLower(strings.TrimSpace(providers.Source(ctx)))
	switch source {
	case "", "local", "own-key":
	case "vrooli-credits":
		// A root operation ID is correlation, not billing authority. LPBS
		// currently issues credit reservations and signed caller assertions for
		// Run, but has no equivalent admission path for Decide. Refuse before
		// route selection so a typed metered fallback cannot consume credits
		// without an owner-bound reservation and method-scoped assertion.
		return decideError(&inferencev1.DecideResponse{Usage: &inferencev1.Usage{}}, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_NO_ELIGIBLE_ROUTE,
			"Vrooli-credit Decide has no supported LPBS admission and assertion path; no inference was dispatched", "source")
	default:
		return decideError(&inferencev1.DecideResponse{Usage: &inferencev1.Usage{}}, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_INVALID_REQUEST,
			"unsupported AI source", "source")
	}
	if strings.HasPrefix(strings.TrimSpace(request.Role), "browser.") {
		// DecideRequest currently has no Gateway-verified AM/BAS browser binding.
		// Do not make a browser decision dispatch based on user-account auth or
		// infer authority from question/state fields. Keep the catalog route for
		// source-policy inspection, but fail closed until an owner supplies a
		// verified run/grant/session context.
		return decideError(&inferencev1.DecideResponse{Usage: &inferencev1.Usage{}}, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_NO_ELIGIBLE_ROUTE,
			"browser decision has no supported verified run, grant and BAS session binding path; no inference was dispatched", "browser_session")
	}
	if err := ValidateState(request.State, request.StateJSON); err != nil {
		return decisionRefusal(err)
	}
	if s.decisions() == nil {
		return decideError(&inferencev1.DecideResponse{Usage: &inferencev1.Usage{}}, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_UNAVAILABLE, "decision repository is unavailable", "decision")
	}
	return nil
}

func (s *Service) decisions() DecisionRepository {
	repository, _ := s.repository.(DecisionRepository)
	return repository
}

// DecideBatch asks one question set about many states. Results are placed by
// index, so ordering is independent of completion order; a bad item fails
// alone while a bad question set fails the batch once.
func (s *Service) DecideBatch(ctx context.Context, template DecisionRequest, items []DecisionRequest) *inferencev1.DecideBatchResponse {
	response := &inferencev1.DecideBatchResponse{Usage: &inferencev1.Usage{}}
	if strings.EqualFold(strings.TrimSpace(providers.Source(ctx)), "vrooli-credits") {
		response.Results = make([]*inferencev1.DecideResponse, len(items))
		for index := range response.Results {
			response.Results[index] = decideError(&inferencev1.DecideResponse{Usage: &inferencev1.Usage{}},
				inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_NO_ELIGIBLE_ROUTE,
				"Vrooli-credit decision batches require a per-item billing and recovery identity; no inference was dispatched", "items.root_operation_id")
			addUsage(response.Usage, response.Results[index].GetUsage())
		}
		finalizeUsage(response.Usage)
		return response
	}
	if err := validatePrivacyProvenance(template.PrivacyProvenance); err != nil {
		response.Results = []*inferencev1.DecideResponse{decideError(&inferencev1.DecideResponse{Usage: &inferencev1.Usage{}}, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_INVALID_REQUEST, err.Error(), "privacy_provenance")}
		return response
	}
	if err := validatePinResourceRole(template.PinResourceRole); err != nil {
		response.Results = []*inferencev1.DecideResponse{decideError(&inferencev1.DecideResponse{Usage: &inferencev1.Usage{}}, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_INVALID_REQUEST, err.Error(), constructPinnedRole)}
		return response
	}
	if len(items) == 0 {
		return response
	}
	if len(items) > MaxBatchSize {
		response.Results = []*inferencev1.DecideResponse{decideError(&inferencev1.DecideResponse{Usage: &inferencev1.Usage{}},
			inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_INVALID_REQUEST, fmt.Sprintf("batch contains %d items; maximum is %d", len(items), MaxBatchSize), "items")}
		return response
	}
	if err := ValidateQuestions(template.Questions); err != nil {
		response.Results = []*inferencev1.DecideResponse{decisionRefusal(err)}
		return response
	}
	// Each state keeps its own route event; the walk runs once for the batch,
	// so every candidate it reaches is one resource command for all the states
	// still unanswered, not one per state.
	results := make([]*inferencev1.DecideResponse, len(items))
	finishes := make([]func(routeOutcome), len(items))
	walk := make([]DecisionItem, 0, len(items))
	positions := make([]int, 0, len(items))
	for index, item := range items {
		request := template
		request.State, request.StateJSON = item.State, item.StateJSON
		itemCtx, finish := s.beginRoute(ctx, decideRoute(request))
		finishes[index] = finish
		if refusal := s.refuseDecision(ctx, request); refusal != nil {
			results[index] = refusal
			continue
		}
		walk = append(walk, DecisionItem{Ctx: itemCtx, Request: request})
		positions = append(positions, index)
	}
	if len(walk) > 0 {
		for position, answered := range s.decisions().DecideBatch(ctx, walk, s.run) {
			results[positions[position]] = answered
		}
	}
	for index, finish := range finishes {
		finish(decideOutcome(results[index]))
	}
	for _, result := range results {
		addUsage(response.Usage, result.GetUsage())
	}
	finalizeUsage(response.Usage)
	response.Results = results
	return response
}

// pinResourceRolePattern is the shape of a resource role name. The catalog, not
// the pattern, decides which names a role may reach; the pattern only keeps an
// arbitrary caller string out of messages and rows.
var pinResourceRolePattern = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,100}$`)

func validatePinResourceRole(value string) error {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	if !pinResourceRolePattern.MatchString(strings.TrimSpace(value)) {
		return errors.New("pin_resource_role must be a resource role name of at most 100 letters, digits, '_', '.', ':' or '-'")
	}
	return nil
}

func validatePrivacyProvenance(value string) error {
	if strings.TrimSpace(value) == "" {
		return errors.New("privacy provenance is required and must name the non-sensitive source and basis for the caller's classification")
	}
	if !profilepolicy.ValidPrivacyProvenance(value) {
		return errors.New("privacy provenance must be a short non-sensitive identifier containing only letters, digits, '.', '_', '-', ':' or '/'")
	}
	return nil
}

// validateEmbeddingPrivacy requires every embedding request to carry the
// caller's recognized privacy class and non-sensitive source basis. Embed has
// no remote route, even for PUBLIC data.
func validateEmbeddingPrivacy(class sharedv1.PrivacyClass, provenance string) error {
	switch class {
	case sharedv1.PrivacyClass_PRIVACY_CLASS_PUBLIC,
		sharedv1.PrivacyClass_PRIVACY_CLASS_INTERNAL,
		sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL,
		sharedv1.PrivacyClass_PRIVACY_CLASS_SECRET:
		return validatePrivacyProvenance(provenance)
	case sharedv1.PrivacyClass_PRIVACY_CLASS_UNSPECIFIED:
		return errors.New("privacy class is required for typed embedding")
	default:
		return errors.New("embedding privacy class is unknown")
	}
}

func decisionRefusal(err error) *inferencev1.DecideResponse {
	construct := ""
	var decisionErr *DecisionError
	if errors.As(err, &decisionErr) {
		construct = decisionErr.Construct
	}
	return decideError(&inferencev1.DecideResponse{Usage: &inferencev1.Usage{}}, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_INVALID_REQUEST, err.Error(), construct)
}

// Embed answers one embedding request and records its route event.
func (s *Service) Embed(ctx context.Context, request EmbeddingRequest) *inferencev1.EmbedResponse {
	return s.EmbedWithRequestID(ctx, request, "")
}

// EmbedWithRequestID preserves a validated upstream request ID in Gateway
// route evidence so an internal caller can correlate its boundary receipt.
func (s *Service) EmbedWithRequestID(ctx context.Context, request EmbeddingRequest, requestID string) *inferencev1.EmbedResponse {
	ctx, finish := s.beginRoute(ctx, routeRequest{operation: OperationEmbed, role: request.Role, requestID: requestID,
		profile: request.Profile, privacyClass: request.PrivacyClass, privacyProvenance: request.PrivacyProvenance})
	response := s.embed(ctx, request)
	finish(embedOutcome(response))
	return response
}

func (s *Service) embed(ctx context.Context, request EmbeddingRequest) *inferencev1.EmbedResponse {
	response := &inferencev1.EmbedResponse{Usage: &inferencev1.Usage{}}
	if validation := validateEmbeddingRequest(request); validation != nil {
		return embedError(response, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_INVALID_REQUEST, validation.message, validation.construct)
	}
	repository, ok := s.repository.(EmbeddingRepository)
	if !ok {
		return embedError(response, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_UNAVAILABLE, "embedding repository is unavailable", "embedding")
	}
	result, err := repository.Embed(ctx, request)
	return finishEmbeddingResponse(response, request, result, err)
}

func validateEmbeddingRequest(request EmbeddingRequest) *requestValidation {
	if request.Sampling {
		return &requestValidation{"embedding roles are deterministic and reject sampling controls", "sampling"}
	}
	if strings.TrimSpace(request.Role) == "" {
		return &requestValidation{"role is required", "role"}
	}
	if len(request.Texts) == 0 {
		return &requestValidation{"texts are required", "texts"}
	}
	return validateEmbeddingContract(request)
}

// validateEmbeddingContract checks the fields every typed embedding must state.
// None has a default: locality and privacy attribution are the caller's
// declarations, and inferring them would let a caller that never thought
// about either pass as one that did. A refusal names every field to fix, and
// what to send, so the caller corrects its request in one step.
func validateEmbeddingContract(request EmbeddingRequest) *requestValidation {
	type problem struct{ field, fix string }
	var problems []problem
	switch request.Profile {
	case sharedv1.Profile_PROFILE_LOCAL_ONLY:
	case sharedv1.Profile_PROFILE_UNSPECIFIED:
		problems = append(problems, problem{"profile", "missing; send PROFILE_LOCAL_ONLY"})
	default:
		problems = append(problems, problem{"profile", request.Profile.String() + " is not allowed; embeddings run only on local models, send PROFILE_LOCAL_ONLY"})
	}
	switch request.PrivacyClass {
	case sharedv1.PrivacyClass_PRIVACY_CLASS_PUBLIC, sharedv1.PrivacyClass_PRIVACY_CLASS_INTERNAL,
		sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL, sharedv1.PrivacyClass_PRIVACY_CLASS_SECRET:
	case sharedv1.PrivacyClass_PRIVACY_CLASS_UNSPECIFIED:
		problems = append(problems, problem{"privacy_class", "missing; send PRIVACY_CLASS_PUBLIC, _INTERNAL, _CONFIDENTIAL or _SECRET"})
	default:
		problems = append(problems, problem{"privacy_class", "unknown value; send PRIVACY_CLASS_PUBLIC, _INTERNAL, _CONFIDENTIAL or _SECRET"})
	}
	if err := validatePrivacyProvenance(request.PrivacyProvenance); err != nil {
		problems = append(problems, problem{"privacy_provenance", err.Error()})
	}
	if len(problems) == 0 {
		return nil
	}
	parts := make([]string, 0, len(problems))
	for _, p := range problems {
		parts = append(parts, p.field+": "+p.fix)
	}
	return &requestValidation{"typed embedding request contract is incomplete (" + strings.Join(parts, "; ") + ")", problems[0].field}
}

func finishEmbeddingResponse(response *inferencev1.EmbedResponse, request EmbeddingRequest, result EmbeddingResult, err error) *inferencev1.EmbedResponse {
	if err != nil {
		code := inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_PROVIDER_FAILED
		if errors.Is(err, ErrUnavailable) {
			code = inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_UNAVAILABLE
		}
		if strings.Contains(err.Error(), "dimension_mismatch") {
			code = inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_VALIDATION_FAILED
		}
		return embedError(response, code, err.Error(), "embedding")
	}
	if result.Dimension <= 0 || len(result.Vectors) != len(request.Texts) {
		return embedError(response, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_VALIDATION_FAILED, "embedding repository returned an incomplete vector batch", "vectors")
	}
	response.Provider, response.Model, response.Dimension = result.Provider, result.Model, int32(result.Dimension)
	response.Normalization = result.Normalization
	response.Usage.InputTokens, response.Usage.CostMicros = result.InputTokens, result.CostMicros
	response.Usage.InputTokensProvenance = nonUnknownProvenance(result.InputTokensProvenance)
	response.Usage.OutputTokensProvenance = inferencev1.UsageProvenance_USAGE_PROVENANCE_UNKNOWN
	response.Usage.CostProvenance = nonUnknownProvenance(result.CostProvenance)
	for _, vector := range result.Vectors {
		if len(vector) != result.Dimension {
			return embedError(response, inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_VALIDATION_FAILED, "embedding_dimension_mismatch", "dimension")
		}
		response.Vectors = append(response.Vectors, &inferencev1.EmbeddingVector{Values: vector})
	}
	response.ArtifactSha256 = result.ArtifactSHA256
	return response
}

func embedError(response *inferencev1.EmbedResponse, code inferencev1.InferenceErrorCode, message, construct string) *inferencev1.EmbedResponse {
	finalizeUsage(response.Usage)
	response.Error = &inferencev1.InferenceError{Code: code, Message: message, Construct: construct}
	return response
}
