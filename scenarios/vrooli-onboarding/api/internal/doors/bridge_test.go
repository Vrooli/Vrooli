package doors

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/operatorsession"
)

func TestBridgeClientConfigUsesTheEnrolledLocalOperatorSession(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("VROOLI_OPERATOR_SESSION_DIR", dir)
	private, err := operatorsession.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	store, err := operatorsession.NewFileStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(private, operatorsession.Enrollment{
		OperatorID:       "operator-1",
		IdentityProvider: "scenario-authenticator",
		Mode:             operatorsession.ModePersonal,
		Reference:        "enrollment-1",
		EnrolledAt:       time.Now().UTC(),
		ScopeCeiling:     []string{"vrooli-bridge:read"},
	}); err != nil {
		t.Fatal(err)
	}

	config := Bridge()
	if config.TokenProvider == nil {
		t.Fatal("bridge target discovery must provide the enrolled local operator session")
	}
	token, err := config.TokenProvider(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(token, operatorsession.LocalSessionScheme+" ") {
		t.Fatalf("token scheme = %q, want %q", token, operatorsession.LocalSessionScheme)
	}
}
