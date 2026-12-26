package desktophelper

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/testutil"
)

// Only the private ops/desktop-companion/check-gnome --setup launcher
// provides this display, account, filesystem and user bus. The synthetic
// desktop-session command stands in for logind inside the namespace.
func TestPrivateGNOMEEnrollment(t *testing.T) {
	if os.Getenv("DEVICE_CONTROL_NESTED_GNOME") != "setup" {
		t.Skip("requires the isolated GNOME setup launcher")
	}

	testutil.IsolatedGNOMELogin(t)
	env := environment.OSReader{}
	ctx, cancel := context.WithTimeout(t.Context(), 26*time.Second)
	defer cancel()
	dir := RuntimeOwnerDirectory(env)
	require.NotEmpty(t, dir)
	var activated bool
	e := NewLocalEnrollment(env, "fixture-host", func(path string) error {
		require.Equal(t, filepath.Join(dir, "owner.json"), path)
		activated = true
		return nil
	})
	require.Equal(t, EnrollmentStatus{State: "eligible", Desktop: "gnome"}, e.Setup(ctx, false))
	require.NoDirExists(t, dir)
	t.Log("Active GNOME compositor and portal verified")
	require.NoError(t, os.WriteFile("/tmp/phase-decline", []byte("1"), 0600))
	require.Equal(t, unavailable("declined"), e.Setup(ctx, true))
	require.False(t, activated)
	require.NoDirExists(t, dir)
	t.Log("Declined on nested GNOME")
	require.NoError(t, os.WriteFile("/tmp/phase-connect", []byte("1"), 0600))
	require.Equal(t, EnrollmentStatus{State: "starting", Desktop: "gnome"}, e.Setup(ctx, true))
	require.True(t, activated)
	files, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, files, 1)
	require.Equal(t, "owner.json", files[0].Name())
	t.Log("Approved on nested GNOME. Only Studio owner created.")
}
