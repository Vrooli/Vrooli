// Package permissions exposes the Notification Hub permission catalog through
// the CLI: the owner changes the catalog and opens a bounded protection-
// suspension window for testing, while the portfolio steward may only propose
// changes for owner approval. The server (not this CLI) is the authority; each
// command names who it is for and the server refuses the rest.
package permissions

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"notification-hub/cli/domains/conversations"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/permissions"
	connectv1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/permissions/permissionsv1connect"
)

const GroupName = "permissions"

type service struct {
	client connectv1.PermissionPolicyServiceClient
}

// Register wires the permission catalog commands. The portfolio-steward
// commands present an identity through NOTIFICATION_HUB_SEND_AS, exactly like
// the conversations commands a host program already uses.
func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	h, base := cliapp.NewConnectHTTPClient(core)
	s := &service{client: connectv1.NewPermissionPolicyServiceClient(h, base)}
	steward := &service{client: connectv1.NewPermissionPolicyServiceClient(conversations.SenderHTTPClient(core, h, base), base)}
	return cliapp.LoadFromManifest(manifest, GroupName, map[string]func(cliapp.RunContext) error{
		"PermissionPolicyService.GetPolicy":               steward.get,
		"PermissionPolicyService.UpdatePolicy":            s.update,
		"PermissionPolicyService.SetProtectionSuspension": s.suspend,
		"resume":                                s.resume,
		"PermissionPolicyService.RequestChange": steward.propose,
		"PermissionPolicyService.ApplyApprovedChange": steward.apply,
	})
}

func (s *service) get(ctx cliapp.RunContext) error {
	resp, err := s.client.GetPolicy(context.Background(), connect.NewRequest(&v1.GetPolicyRequest{}))
	if err != nil {
		return cliapp.WrapAPIError("read permission policy", err, nil)
	}
	policy := resp.Msg.GetPolicy()
	return cliapp.RenderProtoList(ctx, resp.Msg, cliapp.ListReport{
		Summary:        policySummary(policy),
		ResultsHeading: "Permissions",
		Results:        permissionRows(policy),
		RetrievalHints: []string{
			"notification-hub permissions update --grant <id>=true|false   # owner",
			"notification-hub permissions suspend --seconds 3600 --reason '<why>'   # owner; disable protections for testing",
		},
	})
}

func (s *service) update(ctx cliapp.RunContext) error {
	grants, err := parseGrants(ctx.FlagValues("grant"))
	if err != nil {
		return err
	}
	if len(grants) == 0 {
		return fmt.Errorf("give at least one --grant id=true|false")
	}
	revision, err := s.revision(ctx)
	if err != nil {
		return err
	}
	resp, err := s.client.UpdatePolicy(context.Background(), connect.NewRequest(&v1.UpdatePolicyRequest{ExpectedRevision: revision, Changes: grants}))
	if err != nil {
		return cliapp.WrapAPIError("update permission policy", err, nil)
	}
	return cliapp.RenderProtoMutation(ctx, resp.Msg, cliapp.MutationReport{
		Result:      []string{fmt.Sprintf("Applied %d permission change(s).", len(grants))},
		Changes:     grantLines(grants),
		NextCommand: []string{"notification-hub permissions get"},
	})
}

func (s *service) suspend(ctx cliapp.RunContext) error {
	seconds, err := parseSeconds(ctx.Flag("seconds"))
	if err != nil {
		return err
	}
	return s.setSuspension(ctx, seconds, strings.TrimSpace(ctx.Flag("reason")))
}

func (s *service) resume(ctx cliapp.RunContext) error {
	return s.setSuspension(ctx, 0, "")
}

func (s *service) setSuspension(ctx cliapp.RunContext, seconds uint32, reason string) error {
	revision, err := s.revision(ctx)
	if err != nil {
		return err
	}
	resp, err := s.client.SetProtectionSuspension(context.Background(), connect.NewRequest(&v1.SetProtectionSuspensionRequest{
		ExpectedRevision:    revision,
		SuspendedForSeconds: seconds,
		Reason:              reason,
	}))
	if err != nil {
		return cliapp.WrapAPIError("set protection suspension", err, nil)
	}
	result := "Protections resumed."
	if seconds > 0 {
		result = fmt.Sprintf("Protections suspended for %d seconds; the catalog's actor checks are off and will restore automatically.", seconds)
	}
	return cliapp.RenderProtoMutation(ctx, resp.Msg, cliapp.MutationReport{
		Result:      []string{result},
		Changes:     []string{fmt.Sprintf("Catalog revision is now %d.", resp.Msg.GetPolicy().GetRevision())},
		NextCommand: []string{"notification-hub permissions get"},
	})
}

func (s *service) propose(ctx cliapp.RunContext) error {
	grants, err := parseGrants(ctx.FlagValues("grant"))
	if err != nil {
		return err
	}
	suspendSeconds := uint32(0)
	if raw := strings.TrimSpace(ctx.Flag("suspend-seconds")); raw != "" {
		if suspendSeconds, err = parseSeconds(raw); err != nil {
			return err
		}
	}
	if len(grants) == 0 && suspendSeconds == 0 {
		return fmt.Errorf("give --grant changes or --suspend-seconds")
	}
	if len(grants) > 0 && suspendSeconds > 0 {
		return fmt.Errorf("give --grant changes or --suspend-seconds, not both")
	}
	reason := strings.TrimSpace(ctx.Flag("reason"))
	if reason == "" {
		return fmt.Errorf("--reason is required")
	}
	requestID := strings.TrimSpace(ctx.Flag("request-id"))
	if requestID == "" {
		return fmt.Errorf("--request-id is required (a stable UUID, so a retry is safe)")
	}
	revision, err := s.revision(ctx)
	if err != nil {
		return err
	}
	resp, err := s.client.RequestChange(context.Background(), connect.NewRequest(&v1.RequestPermissionChangeRequest{
		ExpectedRevision:    revision,
		Changes:             grants,
		Reason:              reason,
		RequestId:           requestID,
		SuspendedForSeconds: suspendSeconds,
	}))
	if err != nil {
		return cliapp.WrapAPIError("propose permission change", err, nil)
	}
	return cliapp.RenderProtoMutation(ctx, resp.Msg, cliapp.MutationReport{
		Result:  []string{fmt.Sprintf("Proposed the change; the owner's approval ask is %s.", resp.Msg.GetAskId())},
		Changes: []string{"The Hub applies this change when the owner approves this exact proposal."},
	})
}

func (s *service) apply(ctx cliapp.RunContext) error {
	askID := strings.TrimSpace(ctx.Flag("ask-id"))
	if askID == "" {
		return fmt.Errorf("--ask-id is required")
	}
	resp, err := s.client.ApplyApprovedChange(context.Background(), connect.NewRequest(&v1.ApplyApprovedPermissionChangeRequest{AskId: askID}))
	if err != nil {
		return cliapp.WrapAPIError("apply approved permission change", err, nil)
	}
	return cliapp.RenderProtoMutation(ctx, resp.Msg, cliapp.MutationReport{
		Result:      []string{"The owner-approved permission change has been applied."},
		Changes:     []string{fmt.Sprintf("Catalog revision is now %d.", resp.Msg.GetPolicy().GetRevision())},
		NextCommand: []string{"notification-hub permissions get"},
	})
}

// revision reads --expected-revision, or the catalog's current revision when it
// is omitted, so an interactive change does not require the caller to read the
// catalog first.
func (s *service) revision(ctx cliapp.RunContext) (int64, error) {
	if raw := strings.TrimSpace(ctx.Flag("expected-revision")); raw != "" {
		value, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || value < 1 {
			return 0, fmt.Errorf("--expected-revision must be a whole number of at least 1, got %q", raw)
		}
		return value, nil
	}
	resp, err := s.client.GetPolicy(context.Background(), connect.NewRequest(&v1.GetPolicyRequest{}))
	if err != nil {
		return 0, cliapp.WrapAPIError("read permission policy", err, nil)
	}
	return resp.Msg.GetPolicy().GetRevision(), nil
}

func parseGrants(values []string) ([]*v1.PermissionGrant, error) {
	out := make([]*v1.PermissionGrant, 0, len(values))
	for _, raw := range values {
		id, value, ok := strings.Cut(strings.TrimSpace(raw), "=")
		id = strings.TrimSpace(id)
		if !ok || id == "" {
			return nil, fmt.Errorf("--grant must be id=true or id=false, got %q", raw)
		}
		enabled, err := strconv.ParseBool(strings.TrimSpace(value))
		if err != nil {
			return nil, fmt.Errorf("--grant %q needs true or false", raw)
		}
		out = append(out, &v1.PermissionGrant{PermissionId: id, Enabled: enabled})
	}
	return out, nil
}

func parseSeconds(raw string) (uint32, error) {
	value, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 32)
	if err != nil {
		return 0, fmt.Errorf("seconds must be a whole number, got %q", raw)
	}
	return uint32(value), nil
}

func policySummary(policy *v1.PermissionPolicy) []string {
	lines := []string{
		fmt.Sprintf("Revision %d, last changed by %s.", policy.GetRevision(), orNone(policy.GetUpdatedBy())),
	}
	if until := policy.GetProtectionsSuspendedUntil(); until != "" {
		lines = append(lines, fmt.Sprintf("Protections suspended until %s by %s: %s", until, orNone(policy.GetProtectionsSuspendedBy()), orNone(policy.GetProtectionsSuspendedReason())))
	} else {
		lines = append(lines, "Protections are active (no suspension window).")
	}
	if max := policy.GetMaxSuspensionSeconds(); max > 0 {
		lines = append(lines, fmt.Sprintf("A suspension window may last at most %s.", time.Duration(max)*time.Second))
	}
	return lines
}

func permissionRows(policy *v1.PermissionPolicy) []string {
	rows := make([]string, 0, len(policy.GetPermissions()))
	for _, permission := range policy.GetPermissions() {
		state := "disabled"
		if permission.GetEffectiveEnabled() {
			state = "enabled"
		}
		row := fmt.Sprintf("%s — %s (%s %s %s, level %s)", permission.GetId(), state, permission.GetActor(), permission.GetResource(), permission.GetAction(), permission.GetLevel())
		if permission.GetOperatorApprovalRequired() {
			row += " [owner approval required]"
		}
		rows = append(rows, row)
	}
	return rows
}

func grantLines(grants []*v1.PermissionGrant) []string {
	lines := make([]string, 0, len(grants))
	for _, grant := range grants {
		verb := "disabled"
		if grant.GetEnabled() {
			verb = "enabled"
		}
		lines = append(lines, verb+" "+grant.GetPermissionId())
	}
	return lines
}

func orNone(value string) string {
	if strings.TrimSpace(value) == "" {
		return "(unknown)"
	}
	return value
}
