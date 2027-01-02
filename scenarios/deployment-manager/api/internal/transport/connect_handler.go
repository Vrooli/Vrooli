// Package transport provides the temporary typed Connect boundary for domains
// whose business handlers are already correct but whose request models are
// still being moved into domain-specific protos. The transport is generated;
// the adapter only translates the existing handler response at the edge.
package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"

	"deployment-manager/deployments"
	"deployment-manager/releases"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	pipelinev1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/pipeline"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/structpb"
)

type Route struct {
	Path    string
	Handler http.Handler
}

type Handler struct {
	orchestrator                       *deployments.Orchestrator
	migrationReport                    http.HandlerFunc
	migrationStatus                    http.HandlerFunc
	approvals                          *deployments.ApprovalsHandler
	lpbsGet                            http.HandlerFunc
	lpbsSave                           http.HandlerFunc
	releaseList                        http.HandlerFunc
	releaseGet                         http.HandlerFunc
	releaseOperation                   http.HandlerFunc
	releaseOperationIndex              http.HandlerFunc
	releaseOperationResume             http.HandlerFunc
	checkStagingOrder                  http.HandlerFunc
	stagingTargetResolver              stagingTargetResolver
	releaseOperationVerificationResume http.HandlerFunc
	releaseOperationCloseUnapproved    http.HandlerFunc
	releaseOperationTeardown           http.HandlerFunc
	releaseOperationLeaseRenewal       http.HandlerFunc
	releaseOperationRecoveryReconcile  http.HandlerFunc
	releaseDossier                     http.HandlerFunc
	releaseVerify                      http.HandlerFunc
	releaseReconcile                   http.HandlerFunc
	releaseRecover                     http.HandlerFunc
	releaseStart                       http.HandlerFunc
	releaseIdentity                    releases.IdentityRepository
	authorize                          func(context.Context) error
	readAuthorize                      func(context.Context) error
	receiptAuthorize                   func(context.Context) error
	preparationAuthorize               func(context.Context) error
	candidateMaterializer              CandidateArtifactMaterializer
	candidateIntentValidator           func(context.Context, releases.CandidateIntent) error
	candidateIntentAuthorize           func(context.Context) error
	candidatePreparationContext        func(context.Context, string) (releases.CandidatePreparationContext, error)
	cloudInventory                     deployments.CloudDeploymentReader
	candidateQualification             CandidateQualificationClient
}

type CandidateQualificationClient interface {
	CreateEvidenceProduction(context.Context, *connect.Request[validationv1.CreateEvidenceProductionRequest]) (*connect.Response[validationv1.CreateEvidenceProductionResponse], error)
	GetValidation(context.Context, *connect.Request[validationv1.GetValidationRequest]) (*connect.Response[validationv1.GetValidationResponse], error)
	WaitValidation(context.Context, *connect.Request[validationv1.WaitValidationRequest]) (*connect.Response[validationv1.WaitValidationResponse], error)
}

func (h *Handler) WithCandidateQualificationClient(client CandidateQualificationClient) *Handler {
	h.candidateQualification = client
	return h
}

// CandidateArtifactMaterializer is the owner API used after a DM intent is
// durably allocated and before a finalized candidate is registered.
type CandidateArtifactMaterializer interface {
	MaterializeCandidateArtifact(context.Context, *pipelinev1.MaterializeCandidateArtifactRequest) (*pipelinev1.MaterializeCandidateArtifactResponse, error)
}

func (h *Handler) WithCandidateArtifactMaterializer(materializer CandidateArtifactMaterializer) *Handler {
	h.candidateMaterializer = materializer
	return h
}

func (h *Handler) WithCandidateIntentValidator(validate func(context.Context, releases.CandidateIntent) error) *Handler {
	h.candidateIntentValidator = validate
	return h
}

func (h *Handler) WithCandidateIntentAuthorization(authorize func(context.Context) error) *Handler {
	h.candidateIntentAuthorize = authorize
	return h
}

func (h *Handler) WithCandidatePreparationContext(provider func(context.Context, string) (releases.CandidatePreparationContext, error)) *Handler {
	h.candidatePreparationContext = provider
	return h
}

// WithAuthorization applies the mutation boundary to the legacy adapter
// while its domain handlers migrate to typed services. Read operations remain
// available to the appropriate authenticated readers; every routed write must
// carry a verified operator identity.
func (h *Handler) WithAuthorization(authorize func(context.Context) error) *Handler {
	h.authorize = authorize
	return h
}

// WithReadAuthorization applies the authenticated reviewer boundary to all
// generated read operations served by this compatibility adapter.
func (h *Handler) WithReadAuthorization(authorize func(context.Context) error) *Handler {
	h.readAuthorize = authorize
	return h
}

// WithClientUpdateReceiptAuthorization sets the service-to-service boundary
// for owner-produced update receipts. It is separate from WithAuthorization,
// which is intentionally restricted to human operator mutations.
func (h *Handler) WithClientUpdateReceiptAuthorization(authorize func(context.Context) error) *Handler {
	h.receiptAuthorize = authorize
	return h
}

// WithReleasePreparationAuthorization sets the service-to-service boundary
// for immutable candidate and destination registration.
func (h *Handler) WithReleasePreparationAuthorization(authorize func(context.Context) error) *Handler {
	h.preparationAuthorize = authorize
	return h
}

// WithReleaseIdentityRepository lets the typed release adapter include the
// canonical objects behind release IDs. Historical rows without an identity
// remain readable; current rows fail closed if their durable identity cannot
// be retrieved.
func (h *Handler) WithReleaseIdentityRepository(repository releases.IdentityRepository) *Handler {
	h.releaseIdentity = repository
	return h
}

// WithReleaseDossierHandler supplies the read-only reviewer dossier to the
// generated release service without widening the legacy constructor.
func (h *Handler) WithReleaseDossierHandler(handler http.HandlerFunc) *Handler {
	h.releaseDossier = handler
	return h
}

// WithReleaseOperationHandler supplies the durable operation standing to the
// typed release service. It is separate from release lookup so the operation
// contract cannot depend on release ID naming conventions.
func (h *Handler) WithReleaseOperationHandler(handler http.HandlerFunc) *Handler {
	h.releaseOperation = handler
	return h
}

// WithReleaseOperationIndexHandler supplies the read-only, profile-filtered
// operation identity index to the generated release service.
func (h *Handler) WithReleaseOperationIndexHandler(handler http.HandlerFunc) *Handler {
	h.releaseOperationIndex = handler
	return h
}

// WithReleaseOperationResumeHandler supplies the fenced cloud-step reattach
// action to the typed release service.
func (h *Handler) WithReleaseOperationResumeHandler(handler http.HandlerFunc) *Handler {
	h.releaseOperationResume = handler
	return h
}

func (h *Handler) WithCheckStagingOrderHandler(handler http.HandlerFunc) *Handler {
	h.checkStagingOrder = handler
	return h
}

func (h *Handler) WithReleaseOperationClosureHandler(handler http.HandlerFunc) *Handler {
	h.releaseOperationCloseUnapproved = handler
	return h
}

func (h *Handler) WithReleaseOperationVerificationResumeHandler(handler http.HandlerFunc) *Handler {
	h.releaseOperationVerificationResume = handler
	return h
}

func (h *Handler) WithReleaseOperationTeardownHandler(handler http.HandlerFunc) *Handler {
	h.releaseOperationTeardown = handler
	return h
}

func (h *Handler) WithReleaseOperationLeaseRenewalHandler(handler http.HandlerFunc) *Handler {
	h.releaseOperationLeaseRenewal = handler
	return h
}

// WithReleaseOperationRecoveryReconcileHandler supplies the read-only S2C
// owner reattachment and durable DM settlement action to the typed service.
func (h *Handler) WithReleaseOperationRecoveryReconcileHandler(handler http.HandlerFunc) *Handler {
	h.releaseOperationRecoveryReconcile = handler
	return h
}

// WithReleaseReconcileHandler supplies the owner-observation compatibility
// adapter to the typed release service.
func (h *Handler) WithReleaseReconcileHandler(handler http.HandlerFunc) *Handler {
	h.releaseReconcile = handler
	return h
}

// WithReleaseRecoverHandler supplies the exact owner-recovery adapter to the
// typed release service. The domain handler remains responsible for its
// stronger destructive authorization and receipt checks.
func (h *Handler) WithReleaseRecoverHandler(handler http.HandlerFunc) *Handler {
	h.releaseRecover = handler
	return h
}

// NewHandler keeps the existing domain handlers as the source of business
// behavior while making their client boundary generated Connect-RPC.
func NewHandler(orchestrator *deployments.Orchestrator, migrationReport http.HandlerFunc, migrationStatus http.HandlerFunc, approvalsHandler *deployments.ApprovalsHandler, lpbsGet http.HandlerFunc, lpbsSave http.HandlerFunc, releaseList http.HandlerFunc, releaseGet http.HandlerFunc, releaseVerify http.HandlerFunc, releaseStart http.HandlerFunc) *Handler {
	return &Handler{orchestrator: orchestrator, migrationReport: migrationReport, migrationStatus: migrationStatus, approvals: approvalsHandler, lpbsGet: lpbsGet, lpbsSave: lpbsSave, releaseList: releaseList, releaseGet: releaseGet, releaseVerify: releaseVerify, releaseStart: releaseStart}
}

func (h *Handler) DeployDesktop(ctx context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	return h.invoke(ctx, http.MethodPost, "/api/v1/deploy-desktop", req.Msg, h.orchestrator.DeployDesktop, nil, nil)
}

func (h *Handler) ReportMigration(ctx context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	return h.invoke(ctx, http.MethodPost, "/api/v1/migration-tasks", req.Msg, h.migrationReport, nil, nil)
}

func (h *Handler) StatusMigration(ctx context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	query := url.Values{"name": {stringField(req.Msg, "name")}, "kind": {stringFieldDefault(req.Msg, "kind", "fix")}}
	return h.invoke(ctx, http.MethodGet, "/api/v1/migration-tasks/status?"+query.Encode(), nil, h.migrationStatus, nil, query)
}

func (h *Handler) ListApprovals(ctx context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	id := stringField(req.Msg, "profile_id")
	query := url.Values{"commit": {stringField(req.Msg, "git_commit_hash")}}
	return h.invoke(ctx, http.MethodGet, "/api/v1/profiles/"+url.PathEscape(id)+"/approvals", nil, h.approvals.ListByProfile, map[string]string{"id": id}, query)
}

func (h *Handler) GetApproval(ctx context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	id := stringField(req.Msg, "id")
	return h.invoke(ctx, http.MethodGet, "/api/v1/approvals/"+url.PathEscape(id), nil, h.approvals.Get, map[string]string{"id": id}, nil)
}

func (h *Handler) CreateApproval(ctx context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	id := stringField(req.Msg, "profile_id")
	return h.invoke(ctx, http.MethodPost, "/api/v1/profiles/"+url.PathEscape(id)+"/approvals", req.Msg, h.approvals.Create, map[string]string{"id": id}, nil)
}

func (h *Handler) DecideApproval(ctx context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	id := stringField(req.Msg, "id")
	return h.invoke(ctx, http.MethodPost, "/api/v1/approvals/"+url.PathEscape(id)+"/decide", req.Msg, h.approvals.Decide, map[string]string{"id": id}, nil)
}

func (h *Handler) CheckReleaseGate(ctx context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	id := stringField(req.Msg, "profile_id")
	query := url.Values{"commit": {stringField(req.Msg, "git_commit_hash")}}
	return h.invoke(ctx, http.MethodGet, "/api/v1/profiles/"+url.PathEscape(id)+"/release-gate", nil, h.approvals.CheckReleaseGate, map[string]string{"id": id}, query)
}

func (h *Handler) SetRequiredPlatforms(ctx context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	id := stringField(req.Msg, "profile_id")
	fields := req.Msg.GetStructValue().GetFields()
	if _, ok := fields["targets"]; ok {
		if len(fields) != 2 || strings.TrimSpace(id) == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("send profile_id and targets without a legacy platform list"))
		}
		return h.invoke(ctx, http.MethodPut, "/api/v1/profiles/"+url.PathEscape(id)+"/required-targets", req.Msg, h.approvals.SetRequiredTargets, map[string]string{"id": id}, nil)
	}
	if fields["platforms"].GetListValue() == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("provide platforms or an exact target set"))
	}
	return h.invoke(ctx, http.MethodPut, "/api/v1/profiles/"+url.PathEscape(id)+"/required-platforms", req.Msg, h.approvals.SetRequiredPlatforms, map[string]string{"id": id}, nil)
}

func (h *Handler) GetRequiredPlatforms(ctx context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	id := stringField(req.Msg, "profile_id")
	if req.Msg.GetStructValue().GetFields()["include_targets"].GetBoolValue() {
		if strings.TrimSpace(id) == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("profile_id is required for exact targets"))
		}
		return h.invoke(ctx, http.MethodGet, "/api/v1/profiles/"+url.PathEscape(id)+"/required-targets", nil, h.approvals.GetRequiredTargets, map[string]string{"id": id}, nil)
	}
	return h.invoke(ctx, http.MethodGet, "/api/v1/profiles/"+url.PathEscape(id)+"/required-platforms", nil, h.approvals.GetRequiredPlatforms, map[string]string{"id": id}, nil)
}

func (h *Handler) GetLPBSConfig(ctx context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	id := stringField(req.Msg, "profile_id")
	return h.invoke(ctx, http.MethodGet, "/api/v1/profiles/"+url.PathEscape(id)+"/lpbs-config", nil, h.lpbsGet, map[string]string{"id": id}, nil)
}

func (h *Handler) SaveLPBSConfig(ctx context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	id := stringField(req.Msg, "profile_id")
	return h.invoke(ctx, http.MethodPut, "/api/v1/profiles/"+url.PathEscape(id)+"/lpbs-config", req.Msg, h.lpbsSave, map[string]string{"id": id}, nil)
}

func (h *Handler) ListReleases(ctx context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	id := stringField(req.Msg, "profile_id")
	query := url.Values{"limit": {stringFieldDefault(req.Msg, "limit", "10")}}
	return h.invoke(ctx, http.MethodGet, "/api/v1/profiles/"+url.PathEscape(id)+"/releases", nil, h.releaseList, map[string]string{"id": id}, query)
}

func (h *Handler) GetRelease(ctx context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	id := stringField(req.Msg, "release_id")
	return h.invoke(ctx, http.MethodGet, "/api/v1/releases/"+url.PathEscape(id), nil, h.releaseGet, map[string]string{"release_id": id}, nil)
}

func (h *Handler) GetReleaseDossier(ctx context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	id := stringField(req.Msg, "release_id")
	return h.invoke(ctx, http.MethodGet, "/api/v1/releases/"+url.PathEscape(id)+"/dossier", nil, h.releaseDossier, map[string]string{"release_id": id}, nil)
}

func (h *Handler) ReverifyRelease(ctx context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	id := stringField(req.Msg, "release_id")
	query := url.Values{"deep": {strconv.FormatBool(boolField(req.Msg, "deep", false))}}
	return h.invoke(ctx, http.MethodPost, "/api/v1/releases/"+url.PathEscape(id)+"/verify", req.Msg, h.releaseVerify, map[string]string{"release_id": id}, query)
}

func (h *Handler) ReconcileRelease(ctx context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	id := stringField(req.Msg, "release_id")
	query := url.Values{"deep": {strconv.FormatBool(boolField(req.Msg, "deep", false))}}
	return h.invoke(ctx, http.MethodPost, "/api/v1/releases/"+url.PathEscape(id)+"/reconcile", req.Msg, h.releaseReconcile, map[string]string{"release_id": id}, query)
}

func (h *Handler) StartRelease(ctx context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	id := stringField(req.Msg, "profile_id")
	return h.invoke(ctx, http.MethodPost, "/api/v1/profiles/"+url.PathEscape(id)+"/releases/start", req.Msg, h.releaseStart, map[string]string{"id": id}, nil)
}

func (h *Handler) invoke(ctx context.Context, method, path string, payload *structpb.Value, fn http.HandlerFunc, vars map[string]string, query url.Values) (*connect.Response[structpb.Value], error) {
	var body []byte
	if payload != nil {
		var err error
		body, err = protojson.Marshal(payload)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
	}
	return h.invokeJSON(ctx, method, path, body, fn, vars, query)
}

func (h *Handler) invokeJSON(ctx context.Context, method, path string, body []byte, fn http.HandlerFunc, vars map[string]string, query url.Values) (*connect.Response[structpb.Value], error) {
	if fn == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, fmt.Errorf("operation %s is not configured", path))
	}

	if err := h.authorizeMethod(ctx, method); err != nil {
		return nil, err
	}
	requestPath := path
	if query != nil && !strings.Contains(path, "?") {
		requestPath += "?" + query.Encode()
	}
	req := httptest.NewRequestWithContext(ctx, method, requestPath, bytes.NewReader(body))
	if vars != nil {
		req = mux.SetURLVars(req, vars)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	response := httptest.NewRecorder()
	fn(response, req)

	return decodeResponse(path, response)
}

func (h *Handler) authorizeMethod(ctx context.Context, method string) error {
	authorize, operation, required := h.authorize, "mutation", "verified deployment operator identity required"
	if method == http.MethodGet || method == http.MethodHead {
		authorize, operation, required = h.readAuthorize, "read", "verified deployment-manager reader identity required"
	}
	if authorize == nil {
		return connect.NewError(connect.CodeUnauthenticated, fmt.Errorf("%s authorization is not configured", operation))
	}
	if err := authorize(ctx); err == nil {
		return nil
	}
	if principal, ok := identity.PrincipalFromContext(ctx); ok && principal.Verified {
		return connect.NewError(connect.CodePermissionDenied, fmt.Errorf("deployment-manager %s capability required", operation))
	}
	return connect.NewError(connect.CodeUnauthenticated, errors.New(required))
}

func decodeResponse(path string, response *httptest.ResponseRecorder) (*connect.Response[structpb.Value], error) {
	if response.Code < http.StatusOK || response.Code >= http.StatusMultipleChoices {
		return nil, connect.NewError(codeForStatus(response.Code), fmt.Errorf("%s: %s", path, strings.TrimSpace(response.Body.String())))
	}
	var raw interface{}
	if err := json.Unmarshal(response.Body.Bytes(), &raw); err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("decode %s response: %w", path, err))
	}
	value, err := structpb.NewValue(raw)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("encode %s response: %w", path, err))
	}
	return connect.NewResponse(value), nil
}

func stringField(value *structpb.Value, key string) string { return stringFieldDefault(value, key, "") }

func stringFieldDefault(value *structpb.Value, key, fallback string) string {
	if value == nil || value.GetStructValue() == nil {
		return fallback
	}
	if field, ok := value.GetStructValue().Fields[key]; ok && field.GetStringValue() != "" {
		return field.GetStringValue()
	}
	return fallback
}

func boolField(value *structpb.Value, key string, fallback bool) bool {
	if value == nil || value.GetStructValue() == nil {
		return fallback
	}
	field, ok := value.GetStructValue().Fields[key]
	if !ok || field == nil {
		return fallback
	}
	return field.GetBoolValue()
}

func codeForStatus(status int) connect.Code {
	switch status {
	case http.StatusBadRequest:
		return connect.CodeInvalidArgument
	case http.StatusNotFound:
		return connect.CodeNotFound
	case http.StatusConflict:
		return connect.CodeAlreadyExists
	case http.StatusPreconditionFailed:
		return connect.CodeFailedPrecondition
	case http.StatusServiceUnavailable:
		return connect.CodeUnavailable
	case http.StatusUnauthorized:
		return connect.CodeUnauthenticated
	case http.StatusForbidden:
		return connect.CodePermissionDenied
	default:
		return connect.CodeInternal
	}
}
