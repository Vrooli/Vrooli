// Package permissions exposes Notification Hub's operator-managed access
// catalog and the portfolio steward's approval-gated proposal flow.
package permissions

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/hubsender"
	"github.com/vrooli/api-core/owneridentity"
	"github.com/vrooli/api-core/principalrole"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/permissions"
	connectv1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/permissions/permissionsv1connect"

	"notification-hub/internal/hub"
	identity "notification-hub/internal/identity"
	"notification-hub/internal/module"
	"notification-hub/internal/permissionpolicy"
)

const (
	stewardSource          = permissionpolicy.StewardActor
	proposalReasonHeader   = "Hub-Permission-Error-Reason"
	permissionChangeFamily = hub.PermissionChangeFamily
)

// askService is the decision boundary seam. Tests can inject a fake Hub ask
// store and exercise proposal and approval behavior without a live database.
type askService interface {
	AskFrom(context.Context, string, hub.AskSpec) (hub.AskRecord, hub.Notification, error)
	GetAskFor(context.Context, string, string, hub.AskAudience) (hub.AskRecord, error)
}

type policyStore interface {
	Load(context.Context) (permissionpolicy.Policy, error)
	IsAllowed(context.Context, string, string, string) (bool, error)
	UpdatePolicy(context.Context, int64, string, []permissionpolicy.PermissionGrant) (permissionpolicy.Policy, error)
	SetProtectionsSuspension(context.Context, int64, string, uint32, string) (permissionpolicy.Policy, error)
	RecordProposal(context.Context, string, int64, string, string, string, string, []permissionpolicy.PermissionGrant, int) error
	ApplyApprovedChange(context.Context, string, string, permissionpolicy.ApprovalEvidence) (permissionpolicy.Policy, error)
}

type handler struct {
	store     policyStore
	owner     identity.Verifier
	senders   authn.TokenVerifier
	asks      askService
	recipient func(context.Context) string
}

// Module mounts an inspectable Connect-RPC permission policy API. Owner
// changes use the authenticated owner path. Portfolio Steward may only submit
// a permission proposal and apply it after an exact owner-approved Hub ask.
func Module(store policyStore, owner identity.Verifier, senders authn.TokenVerifier, asks askService, recipient func(context.Context) string) module.Module {
	h := &handler{store: store, owner: owner, senders: senders, asks: asks, recipient: recipient}
	return module.Module{Name: "permissions", Mount: func(r *mux.Router) {
		path, svc := connectv1.NewPermissionPolicyServiceHandler(h)
		r.PathPrefix(path).Handler(svc)
	}, Endpoints: Endpoints}
}

func (h *handler) GetPolicy(ctx context.Context, req *connect.Request[v1.GetPolicyRequest]) (*connect.Response[v1.GetPolicyResponse], error) {
	subject, ownerErr := identity.ReadSubject(ctx, req.Header(), h.owner)
	if ownerErr != nil || !h.isConfiguredOwner(ctx, subject) {
		if ownerErr == nil {
			ownerErr = owneridentity.ErrUnauthenticated
		}
		source, senderErr := hubsender.VerifiedSource(ctx, h.senders, req.Header())
		if senderErr != nil || source != stewardSource {
			return nil, ownerAuthError(ownerErr)
		}
		allowed, policyErr := h.store.IsAllowed(ctx, stewardSource, "permission_policy", "read")
		if policyErr != nil {
			return nil, policyError(policyErr)
		}
		if !allowed {
			return nil, failedPrecondition("permission_disabled", "portfolio-steward permission policy reads are disabled")
		}
	}
	policy, err := h.store.Load(ctx)
	if err != nil {
		return nil, policyError(err)
	}
	return connect.NewResponse(&v1.GetPolicyResponse{Policy: policyMessage(policy)}), nil
}

func (h *handler) UpdatePolicy(ctx context.Context, req *connect.Request[v1.UpdatePolicyRequest]) (*connect.Response[v1.UpdatePolicyResponse], error) {
	owner, err := identity.Owner(ctx, req.Header(), h.owner)
	if err != nil || !h.isConfiguredOwner(ctx, owner.Subject) {
		if err == nil {
			err = owneridentity.ErrUnauthenticated
		}
		return nil, ownerAuthError(err)
	}
	actor := identity.AnsweredBy(ctx)
	if actor == "" {
		actor = owner.Subject
	}
	policy, err := h.store.UpdatePolicy(ctx, req.Msg.GetExpectedRevision(), actor, grantsFromProto(req.Msg.GetChanges()))
	if err != nil {
		return nil, policyError(err)
	}
	return connect.NewResponse(&v1.UpdatePolicyResponse{Policy: policyMessage(policy)}), nil
}

// SetProtectionSuspension opens or clears one bounded testing window. It is the
// owner's direct path; the steward proposes the same effect and awaits approval.
func (h *handler) SetProtectionSuspension(ctx context.Context, req *connect.Request[v1.SetProtectionSuspensionRequest]) (*connect.Response[v1.SetProtectionSuspensionResponse], error) {
	owner, err := identity.Owner(ctx, req.Header(), h.owner)
	if err != nil || !h.isConfiguredOwner(ctx, owner.Subject) {
		if err == nil {
			err = owneridentity.ErrUnauthenticated
		}
		return nil, ownerAuthError(err)
	}
	actor := identity.AnsweredBy(ctx)
	if actor == "" {
		actor = owner.Subject
	}
	policy, err := h.store.SetProtectionsSuspension(ctx, req.Msg.GetExpectedRevision(), actor, req.Msg.GetSuspendedForSeconds(), req.Msg.GetReason())
	if err != nil {
		return nil, policyError(err)
	}
	return connect.NewResponse(&v1.SetProtectionSuspensionResponse{Policy: policyMessage(policy)}), nil
}

// isConfiguredOwner binds the settings boundary to the identity that receives
// this Hub's notifications. A successfully verified identity alone is not
// sufficient authority to inspect or change the owner-wide permission catalog.
func (h *handler) isConfiguredOwner(ctx context.Context, subject string) bool {
	subject = strings.TrimSpace(subject)
	configured := h.configuredRecipient(ctx)
	return subject != "" && configured != "" && subject == configured
}

func (h *handler) RequestChange(ctx context.Context, req *connect.Request[v1.RequestPermissionChangeRequest]) (*connect.Response[v1.RequestPermissionChangeResponse], error) {
	source, err := hubsender.VerifiedSource(ctx, h.senders, req.Header())
	if err != nil {
		return nil, stewardAuthError(err)
	}
	if source != stewardSource {
		return nil, serviceDenied("portfolio_steward_only")
	}
	policy, err := h.store.Load(ctx)
	if err != nil {
		return nil, policyError(err)
	}
	allowed, err := h.store.IsAllowed(ctx, permissionpolicy.StewardActor, "permission_policy", "propose")
	if err != nil {
		return nil, policyError(err)
	}
	if !allowed {
		return nil, failedPrecondition("permission_disabled", "portfolio-steward permission proposals are disabled")
	}
	changes := grantsFromProto(req.Msg.GetChanges())
	suspendedForSeconds := int(req.Msg.GetSuspendedForSeconds())
	reason := strings.TrimSpace(req.Msg.GetReason())
	if reason == "" || (len(changes) == 0 && suspendedForSeconds == 0) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("a reason and either permission changes or a suspension duration are required"))
	}
	if len(changes) > 0 && suspendedForSeconds > 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("propose permission changes or a protection suspension, not both"))
	}
	if req.Msg.GetExpectedRevision() != policy.Revision {
		return nil, failedPrecondition("revision_conflict", "permission policy changed; reload the catalog before proposing an update")
	}
	recipient := h.configuredRecipient(ctx)
	if recipient == "" {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("notification hub owner recipient is not configured"))
	}
	requestKey := strings.TrimSpace(req.Msg.GetRequestId())
	if _, err := uuid.Parse(requestKey); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("request_id must be a UUID and remain stable across retries"))
	}
	if err := permissionpolicy.ValidateProposal(policy, changes, suspendedForSeconds, time.Now().UTC()); err != nil {
		return nil, policyError(err)
	}
	return h.createProposal(ctx, policy, recipient, requestKey, reason, changes, suspendedForSeconds)
}

func (h *handler) createProposal(ctx context.Context, policy permissionpolicy.Policy, recipient, requestKey, reason string, changes []permissionpolicy.PermissionGrant, suspendedForSeconds int) (*connect.Response[v1.RequestPermissionChangeResponse], error) {
	askSpec := hub.AskSpec{
		DecisionFamily:   permissionChangeFamily,
		DecisionKind:     "approve",
		DecisionCause:    "Portfolio Steward requests a change to the Notification Hub permission catalog.",
		CreatedBy:        "service:" + stewardSource,
		Deadline:         time.Now().UTC().Add(hub.DefaultAskDeadline),
		AnswerWindow:     hub.AnswerWindowDeadline,
		Kind:             "decision",
		Recipient:        recipient,
		Title:            "Portfolio Steward proposes a permission change",
		Body:             formatProposal(policy, changes, reason, suspendedForSeconds),
		TechnicalDetails: formatProposal(policy, changes, reason, suspendedForSeconds),
		Question:         "Approve this Notification Hub permission change?",
		Options:          []hub.AskOption{{Key: "approve", Label: "Approve change"}, {Key: "deny", Label: "Do not approve"}},
		Urgency:          "normal",
		SensitivityLabel: "private",
		IdempotencyKey:   "permission-proposal-" + requestKey,
		Source:           stewardSource,
		Correlation: map[string]string{
			"permission_policy_revision":    fmt.Sprint(policy.Revision),
			"permission_policy_request_key": requestKey,
		},
	}
	ask, _, err := h.asks.AskFrom(ctx, "service:"+stewardSource, askSpec)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("create owner approval ask: %w", err))
	}
	if err := h.store.RecordProposal(ctx, ask.ID, policy.Revision, stewardSource, stewardSource, recipient, reason, changes, suspendedForSeconds); err != nil {
		return nil, policyError(err)
	}
	return connect.NewResponse(&v1.RequestPermissionChangeResponse{AskId: ask.ID, PolicyRevision: policy.Revision}), nil
}

func (h *handler) ApplyApprovedChange(ctx context.Context, req *connect.Request[v1.ApplyApprovedPermissionChangeRequest]) (*connect.Response[v1.ApplyApprovedPermissionChangeResponse], error) {
	source, err := hubsender.VerifiedSource(ctx, h.senders, req.Header())
	if err != nil {
		return nil, stewardAuthError(err)
	}
	if source != stewardSource {
		return nil, serviceDenied("portfolio_steward_only")
	}
	askID := strings.TrimSpace(req.Msg.GetAskId())
	if askID == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("approval ask id is required"))
	}
	recipient := h.configuredRecipient(ctx)
	if recipient == "" {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("notification hub owner recipient is not configured"))
	}
	ask, err := h.asks.GetAskFor(ctx, askID, recipient, hub.AskAudience{CreatedBy: "service:" + stewardSource})
	if err != nil {
		return nil, failedPrecondition("approval_ask_unavailable", "the owner approval ask is missing or not available to Portfolio Steward")
	}
	policy, err := applyAnswer(ctx, h.store, ask)
	if err != nil {
		return nil, policyError(err)
	}
	return connect.NewResponse(&v1.ApplyApprovedPermissionChangeResponse{Policy: policyMessage(policy)}), nil
}

// ResolveApproved consumes only durable Hub records, never caller-supplied
// event payloads. Owner approval and a successful write are distinct facts.
func ResolveApproved(store *permissionpolicy.Store) func(context.Context, hub.AskRecord) (string, error) {
	return func(ctx context.Context, ask hub.AskRecord) (string, error) {
		_, err := applyAnswer(ctx, store, ask)
		if err == nil {
			return "applied", nil
		}
		// Publish permanent refusals so the steward can correct a stale
		// proposal. A storage outage must leave the outbox retryable.
		var failure *permissionpolicy.PolicyError
		if errors.As(err, &failure) {
			switch failure.Kind {
			case permissionpolicy.ErrorRevisionConflict, permissionpolicy.ErrorApprovalRequired, permissionpolicy.ErrorProposalConflict, permissionpolicy.ErrorInvalidRequest, permissionpolicy.ErrorForbidden, permissionpolicy.ErrorCooldownActive, permissionpolicy.ErrorPermissionDisabled:
				return string(failure.Kind), nil
			}
		}
		return "", err
	}
}

func applyAnswer(ctx context.Context, store policyStore, ask hub.AskRecord) (permissionpolicy.Policy, error) {
	deadline, dErr := time.Parse(time.RFC3339Nano, ask.Deadline)
	at, aErr := time.Parse(time.RFC3339Nano, ask.AnsweredAt)
	if ask.DecisionFamily != permissionChangeFamily || ask.DecisionKind != "approve" || ask.CreatedBy != "service:"+stewardSource ||
		ask.Source != stewardSource || ask.State != hub.AskAnswered || ask.Answer != permissionpolicy.ExpectedApprovalAnswer ||
		ask.AnsweredByIdentityKind != hub.AnswerIdentityKindHuman || ask.AnsweredBy == "" || ask.AnsweredBy == hub.DefaultAnsweredBy ||
		ask.RevisionCount != 0 || ask.Late || dErr != nil || aErr != nil || !at.Before(deadline) {
		return permissionpolicy.Policy{}, &permissionpolicy.PolicyError{Kind: permissionpolicy.ErrorApprovalRequired, Reason: "a verified human must approve the exact steward proposal before expiry"}
	}
	evidence := permissionpolicy.ApprovalEvidence{AskID: ask.ID, Recipient: ask.Recipient, RequesterSource: stewardSource, Status: ask.State, Answer: ask.Answer, ApprovedBy: ask.AnsweredBy, ApprovedAt: ask.AnsweredAt}
	return store.ApplyApprovedChange(ctx, ask.ID, ask.AnsweredBy, evidence)
}

func (h *handler) configuredRecipient(ctx context.Context) string {
	if h.recipient == nil {
		return ""
	}
	return strings.TrimSpace(h.recipient(ctx))
}

func grantsFromProto(in []*v1.PermissionGrant) []permissionpolicy.PermissionGrant {
	out := make([]permissionpolicy.PermissionGrant, 0, len(in))
	for _, grant := range in {
		if grant != nil {
			out = append(out, permissionpolicy.PermissionGrant{PermissionID: grant.GetPermissionId(), Enabled: grant.GetEnabled()})
		}
	}
	return out
}

func policyMessage(in permissionpolicy.Policy) *v1.PermissionPolicy {
	now := time.Now().UTC()
	policy := &v1.PermissionPolicy{
		Revision: in.Revision, UpdatedAt: in.UpdatedAt, UpdatedBy: in.UpdatedBy,
		ProtectionsSuspendedUntil:  in.ProtectionsSuspendedUntil,
		ProtectionsSuspendedBy:     in.ProtectionsSuspendedBy,
		ProtectionsSuspendedReason: in.ProtectionsSuspendedReason,
		MaxSuspensionSeconds:       permissionpolicy.MaxSuspensionSeconds(),
		CatalogDigest:              in.CatalogDigest, Status: in.Status, Diagnostic: in.Diagnostic,
	}
	for _, permission := range in.Permissions {
		permission.EffectiveEnabled = in.Allows(permission.Actor, permission.Resource, permission.Action, now)
		policy.Permissions = append(policy.Permissions, &v1.Permission{
			Id: permission.ID, Title: permission.Title, Description: permission.Description,
			Actor: permission.Actor, Resource: permission.Resource, Action: permission.Action, Level: permission.Level,
			Enabled: permission.Enabled, EffectiveEnabled: permission.EffectiveEnabled, OperatorApprovalRequired: permission.OperatorApprovalRequired,
			DisabledUntil: permission.DisabledUntil, Rationale: permission.Rationale,
		})
	}
	for _, entry := range in.History {
		policy.History = append(policy.History, &v1.PermissionChange{
			Revision: entry.Revision, ChangedAt: entry.ChangedAt, ChangedBy: entry.ChangedBy,
			ApprovalAskId: entry.ApprovalAskID, Summary: entry.Summary,
		})
	}
	return policy
}

func formatProposal(policy permissionpolicy.Policy, changes []permissionpolicy.PermissionGrant, reason string, suspendedForSeconds int) string {
	var lines []string
	lines = append(lines, "Requested by Portfolio Steward.", "Reason: "+reason, fmt.Sprintf("Expected policy revision: %d", policy.Revision), "")
	if suspendedForSeconds > 0 {
		lines = append(lines, fmt.Sprintf("Requested effect: suspend protections for %s (catalog actor checks off; authentication untouched; expires automatically).", time.Duration(suspendedForSeconds)*time.Second))
		return strings.Join(lines, "\n")
	}
	lines = append(lines, "Requested permission changes:")
	for _, change := range changes {
		name := change.PermissionID
		for _, permission := range policy.Permissions {
			if permission.ID == change.PermissionID {
				name = permission.Title
				break
			}
		}
		value := "disabled"
		if change.Enabled {
			value = "enabled"
		}
		lines = append(lines, "• "+name+": "+value)
	}
	return strings.Join(lines, "\n")
}

func ownerAuthError(cause error) error {
	if !errors.Is(cause, owneridentity.ErrUnauthenticated) {
		return connect.NewError(connect.CodeUnavailable, errors.New("the Notification Hub owner identity could not be verified right now"))
	}
	err := connect.NewError(connect.CodeUnauthenticated, errors.New("a verified Notification Hub owner is required"))
	err.Meta().Set(proposalReasonHeader, "owner_required")
	return err
}

func stewardAuthError(cause error) error {
	code, reason, message := connect.CodeUnauthenticated, "portfolio_steward_sender_required", "a verified Portfolio Steward sender identity is required"
	if errors.Is(cause, principalrole.ErrRefused) {
		code, reason, message = connect.CodePermissionDenied, "portfolio_steward_only", "the verified sender does not have the Portfolio Steward role"
	}
	err := connect.NewError(code, errors.New(message))
	err.Meta().Set(proposalReasonHeader, reason)
	return err
}

func serviceDenied(reason string) error {
	err := connect.NewError(connect.CodePermissionDenied, errors.New("only the verified Portfolio Steward sender may submit or apply permission proposals"))
	err.Meta().Set(proposalReasonHeader, reason)
	return err
}

func failedPrecondition(reason, message string) error {
	err := connect.NewError(connect.CodeFailedPrecondition, errors.New(message))
	err.Meta().Set(proposalReasonHeader, reason)
	return err
}

func policyError(err error) error {
	var classified *permissionpolicy.PolicyError
	if errors.As(err, &classified) {
		reason := string(classified.Kind)
		code := connect.CodeInternal
		message := "permission policy operation failed"
		switch classified.Kind {
		case permissionpolicy.ErrorInvalidCatalog:
			code, message = connect.CodeInternal, "the Notification Hub permission catalog is invalid"
		case permissionpolicy.ErrorInvalidPolicy, permissionpolicy.ErrorInvalidRequest:
			code, message = connect.CodeInvalidArgument, classified.Error()
		case permissionpolicy.ErrorRevisionConflict, permissionpolicy.ErrorPermissionDisabled, permissionpolicy.ErrorCooldownActive, permissionpolicy.ErrorProposalNotFound, permissionpolicy.ErrorApprovalRequired, permissionpolicy.ErrorProposalConflict:
			code, message = connect.CodeFailedPrecondition, classified.Error()
		case permissionpolicy.ErrorForbidden:
			code, message = connect.CodePermissionDenied, classified.Error()
		case permissionpolicy.ErrorPersistence, permissionpolicy.ErrorCorruptState:
			code, message = connect.CodeUnavailable, "permission policy storage is unavailable; no change was applied"
		}
		connectErr := connect.NewError(code, errors.New(message))
		connectErr.Meta().Set(proposalReasonHeader, reason)
		return connectErr
	}
	return connect.NewError(connect.CodeInternal, errors.New("permission policy operation failed"))
}

var _ connectv1.PermissionPolicyServiceHandler = (*handler)(nil)
