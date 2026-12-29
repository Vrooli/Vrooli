package handlers

import (
	"errors"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/nodereach"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/apierrors"
)

func TestRemoteFailurePreservesPlatformAndContractDistinctions(t *testing.T) {
	unsupported := &nodereach.Error{Kind: nodereach.ErrTransport, Err: errors.New(`scenario proxy returned 502 Bad Gateway: {"code":"unavailable","message":"target scenario \"system-monitor\" could not answer /vrooli.system_monitor.v1.capacity.CapacityService/GetCapacityConsumers: target scenario: scenario API returned HTTP 501"}`)}
	if got := remoteFailure(unsupported); got.Category != apierrors.CategoryUnavailable || !strings.Contains(got.UserMessage, "not supported on the selected machine's platform") {
		t.Fatalf("platform unsupported = %+v", got)
	}
	if got := remoteFailure(connect.NewError(connect.CodeUnimplemented, errors.New("host unit accounting requires Linux cgroup v2"))); !strings.Contains(got.UserMessage, "not supported on the selected machine's platform") {
		t.Fatalf("connect unimplemented = %+v", got)
	}
	if got := remoteFailure(connect.NewError(connect.CodeFailedPrecondition, errors.New("machine access changed; refresh machines"))); got.Category != apierrors.CategoryConflict {
		t.Fatalf("stale binding = %+v", got)
	}
	if got := remoteFailure(connect.NewError(connect.CodePermissionDenied, errors.New("missing scope"))); got.Category != apierrors.CategoryForbidden {
		t.Fatalf("permission denied = %+v", got)
	}
	if got := remoteFailure(&nodereach.Error{Kind: nodereach.ErrMissingScope, Scope: "system-monitor:read"}); got.Category != apierrors.CategoryForbidden {
		t.Fatalf("missing scope = %+v", got)
	}
	if got := remoteFailure(&nodereach.Error{Kind: nodereach.ErrBridgeUnavailable}); got.Category != apierrors.CategoryUnavailable || got.UserMessage != "Vrooli Bridge is not available" {
		t.Fatalf("bridge unavailable = %+v", got)
	}
	if got := remoteFailure(errors.New(`scenario proxy returned HTTP 404 Not Found`)); !strings.Contains(got.UserMessage, "missing this read procedure") {
		t.Fatalf("missing procedure = %+v", got)
	}
	if got := remoteFailure(errors.New("connection refused")); got.Category != apierrors.CategoryUnavailable || got.Recovery != apierrors.RecoveryWait {
		t.Fatalf("transport = %+v", got)
	}
	// Signing in here does not help Bridge, so neither may ask for it.
	for _, unproven := range []error{connect.NewError(connect.CodeUnauthenticated, errors.New("who")), &nodereach.Error{Kind: nodereach.ErrUnauthenticated}} {
		if got := remoteFailure(unproven); got.Category != apierrors.CategoryUnavailable || !strings.Contains(got.UserMessage, "could not authenticate") {
			t.Fatalf("Bridge does not know this app = %+v", got)
		}
	}
	if got := remoteFailure(nil); got.Category != apierrors.CategoryUnavailable {
		t.Fatalf("nil = %+v", got)
	}
}

func TestRemoteFailurePreservesTargetDetailFromBridgeProxy(t *testing.T) {
	body := `{"code":"unimplemented","message":"target scenario \"system-monitor\" does not support API procedure /vrooli.system_monitor.v1.capacity.CapacityService/GetCapacityConsumers on the target's platform: host unit accounting requires Linux cgroup v2"}`
	proxyErr := &nodereach.Error{Kind: nodereach.ErrTransport, Err: errors.New(`scenario proxy returned 502 Bad Gateway: ` + body)}
	got := remoteFailure(proxyErr)
	if got.Category != apierrors.CategoryUnavailable || !strings.Contains(got.UserMessage, "not supported on the selected machine's platform") || !strings.Contains(got.UserMessage, "host unit accounting requires Linux cgroup v2") {
		t.Fatalf("platform detail = %+v", got)
	}
	validation := remoteFailure(&nodereach.Error{Kind: nodereach.ErrTransport, Err: errors.New(`scenario proxy returned 502 Bad Gateway: {"code":"failed_precondition","message":"target scenario \"system-monitor\" rejected API procedure /UpdateSettings because its contract is incompatible; refresh or redeploy the target scenario: retention_days must be positive"}`)})
	if validation.Category != apierrors.CategoryValidation || !strings.Contains(validation.UserMessage, "retention_days must be positive") {
		t.Fatalf("validation detail = %+v", validation)
	}
	connectDetail := remoteFailure(connect.NewError(connect.CodeUnimplemented, errors.New("host unit accounting requires Linux cgroup v2")))
	if !strings.Contains(connectDetail.UserMessage, "host unit accounting requires Linux cgroup v2") {
		t.Fatalf("connect detail = %+v", connectDetail)
	}
	if detail := remoteTargetDetailFromText(`scenario proxy returned 502 Bad Gateway: {"code":"unimplemented","message":"host unit accounting requires Linux cgroup v2"}`); detail != "host unit accounting requires Linux cgroup v2" {
		t.Fatalf("detail extraction = %q", detail)
	}
}

func TestRemoteReadRefusedDoesNotImplyAMissingGrant(t *testing.T) {
	target := connect.NewError(connect.CodePermissionDenied, errors.New("refused"))
	target.Meta().Set("X-Vrooli-Error-Code", "target_unauthorized")
	for _, err := range []error{target, errors.New(`scenario proxy returned 403 Forbidden: {"code":"permission_denied"}`)} {
		got := remoteFailure(err)
		if got.Category != apierrors.CategoryForbidden || !strings.Contains(got.UserMessage, "Bridge agent") || strings.Contains(got.UserMessage, "grant") {
			t.Fatalf("target denial = %+v", got)
		}
	}
	missing := remoteFailure(&nodereach.Error{Kind: nodereach.ErrMissingScope, Scope: "system-monitor:read"})
	if !strings.Contains(missing.UserMessage, "Grant Vega read access") {
		t.Fatalf("missing grant = %+v", missing)
	}
}
