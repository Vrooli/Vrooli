package scenarioroot

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func putService(t *testing.T, root, slug, body string) string {
	t.Helper()
	dir := filepath.Join(root, slug, ".vrooli")
	require.NoError(t, os.MkdirAll(dir, 0755))
	path := filepath.Join(dir, "service.json")
	require.NoError(t, os.WriteFile(path, []byte(body), 0600))
	return path
}

func TestConfinedServiceReads(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "scenarios")
	require.NoError(t, os.Mkdir(root, 0755))
	t.Setenv("VROOLI_SCENARIOS_ROOT", root)
	r := New()
	outside := putService(t, base, "outside", `{"ports":{"ui":{"port":21111}}}`)
	require.NoError(t, os.Symlink("../outside", filepath.Join(root, "linked")))
	dir := filepath.Join(root, "app", ".vrooli")
	require.NoError(t, os.MkdirAll(dir, 0755))
	require.NoError(t, os.Symlink(outside, filepath.Join(dir, "service.json")))
	for _, slug := range []string{"", ".", "..", "../outside", "app/../../outside", "app/.vrooli", `..\outside`, filepath.Join(base, "outside"), "linked", "app"} {
		t.Run(slug, func(t *testing.T) {
			_, err := r.Service(slug)
			require.Error(t, err)
			require.False(t, r.IsScenario(t.Context(), slug))
			_, err = r.UIPort(t.Context(), slug)
			require.Error(t, err)
		})
	}
	apps, err := r.Apps(t.Context())
	require.NoError(t, err)
	require.Empty(t, apps)
}

func TestManifestReadinessAndPortContract(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VROOLI_SCENARIOS_ROOT", root)
	r := New()
	_, err := r.Service("missing")
	require.ErrorIs(t, err, os.ErrNotExist)
	for _, body := range []string{`{`, `null`, `{"ports":{"ui":{"port":65536}}}`, `{"ports":{"ui":{"port":-1}}}`, `{"ports":{"ui":{"range":"20000-1"}}}`, `{"ports":{"ui":{"range":"any"}}}`} {
		putService(t, root, "invalid", body)
		_, err := r.Service("invalid")
		require.ErrorIs(t, err, ErrInvalidManifest)
		require.False(t, r.IsScenario(t.Context(), "invalid"))
	}
	putService(t, root, "ranged", `{"ports":{"ui":{"range":"20000-24999"}}}`)
	require.True(t, r.IsScenario(t.Context(), "ranged"))
	_, err = r.UIPort(t.Context(), "ranged")
	require.ErrorContains(t, err, "no fixed UI port")
	putService(t, root, "fixed", `{
 "service":{"displayName":"Notes","category":"tools"},
 "ports":{"ui":{"port":65535}},
 "components":{"ui":{"run":{"readiness":{"type":"http","path":"/ready"}}}},
 "lifecycle":{"health":{"endpoints":{"ui":"/legacy"}}}
 }`)
	svc, err := r.Service("fixed")
	require.NoError(t, err)
	require.Equal(t, "/ready", svc.HealthPath)
	port, err := r.UIPort(t.Context(), "fixed")
	require.NoError(t, err)
	require.Equal(t, 65535, port)
	apps, err := r.Apps(t.Context())
	require.NoError(t, err)
	require.Equal(t, []App{{Scenario: "fixed", Name: "Notes", Category: "tools", LocalPort: 65535}, {Scenario: "ranged", Name: "ranged"}}, apps)
}
