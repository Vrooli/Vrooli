package desktophelper

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"
)

// The single consent source of truth defaults to disabled: a machine that is
// already running the agent does not ask a person to approve its own desktop.
func TestInteractiveDesktopConsentDefaultsDisabled(t *testing.T) {
	require.False(t, InteractiveDesktopConsent(environment.MapReader{}))
	require.False(t, InteractiveDesktopConsent(environment.MapReader{DesktopConsentEnv: "disabled"}))
	require.False(t, InteractiveDesktopConsent(environment.MapReader{DesktopConsentEnv: "off"}))
	require.True(t, InteractiveDesktopConsent(environment.MapReader{DesktopConsentEnv: "required"}))
	require.True(t, InteractiveDesktopConsent(environment.MapReader{DesktopConsentEnv: "ON"}))
	require.True(t, InteractiveDesktopConsent(environment.MapReader{DesktopConsentEnv: "  true "}))
}

// When consent is disabled the confirmation is a no-op approver, not nil: the
// caller still opens and verifies the login session, it just shows no dialog.
func TestDesktopQuestionIsNoOpWhenConsentDisabled(t *testing.T) {
	confirm, err := desktopQuestion(environment.MapReader{}, Config{}, "OK", "message")
	require.NoError(t, err)
	require.NotNil(t, confirm)
	require.NoError(t, confirm(context.Background()))
}
