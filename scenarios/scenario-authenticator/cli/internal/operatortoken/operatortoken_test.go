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

func TestTheLocalOwnerExchangeIsRefusedInsideAnAgentRun(t *testing.T) {
	t.Setenv(EnvAgentIdentity, "run-token")
	if !InAgentRun() {
		t.Fatal("an identity token means an agent run")
	}
	if _, err := Resolve(context.Background(), ""); err == nil || !strings.Contains(err.Error(), "identified agent run") {
		t.Fatalf("err = %v", err)
	}
}
