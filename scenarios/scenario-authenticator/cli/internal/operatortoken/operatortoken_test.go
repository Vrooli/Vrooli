package operatortoken

import (
	"context"
	"strings"
	"testing"
)

func TestAnExplicitAdministratorTokenIsUsedAsGivenEvenInAnAgentRun(t *testing.T) {
	t.Setenv(EnvAgentIdentity, "run-token")
	got, err := Resolve(context.Background(), "  admin-token ")
	if err != nil || got != "admin-token" {
		t.Fatalf("Resolve = %q, %v", got, err)
	}
}

func TestDelegatedAdministrationIsOnUnlessTurnedOff(t *testing.T) {
	t.Setenv(AgentAdminEnv, "")
	if !AgentAdminAllowed() {
		t.Fatal("delegated administration should be on by default")
	}
	for _, value := range []string{"1", "true", "yes", "declared", "nonsense"} {
		t.Setenv(AgentAdminEnv, value)
		if !AgentAdminAllowed() {
			t.Fatalf("%q should keep delegated administration on", value)
		}
	}
	for _, value := range []string{"0", "false", "FALSE", "No", " off "} {
		t.Setenv(AgentAdminEnv, value)
		if AgentAdminAllowed() {
			t.Fatalf("%q should turn delegated administration off", value)
		}
	}
}

func TestTheLocalOwnerExchangeIsRefusedOnlyWhenDelegationIsOff(t *testing.T) {
	t.Setenv(EnvAgentIdentity, "run-token")
	if !InAgentRun() {
		t.Fatal("an identity token means an agent run")
	}
	// With delegation on (the default), the agent-run refusal does not fire; the
	// exchange itself is what may fail, which is not the identity gate.
	t.Setenv(AgentAdminEnv, "")
	if _, err := Resolve(context.Background(), ""); err != nil && strings.Contains(err.Error(), "identified agent run") {
		t.Fatalf("delegation on must not raise the identity gate: %v", err)
	}
	// With delegation off, the gate refuses in plain words that name the switch.
	t.Setenv(AgentAdminEnv, "0")
	_, err := Resolve(context.Background(), "")
	if err == nil || !strings.Contains(err.Error(), AgentAdminEnv) {
		t.Fatalf("delegation off must refuse and name the policy switch: %v", err)
	}
}
