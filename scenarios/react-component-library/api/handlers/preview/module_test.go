package preview_test

import (
	"context"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"

	previewconnect "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/preview/preview_v1connect"

	componentsH "react-component-library/handlers/components"
	previewH "react-component-library/handlers/preview"
	internalcomponents "react-component-library/internal/components"
	localdb "react-component-library/internal/database"

	db "github.com/vrooli/api-core/databasetest"

	"github.com/vrooli/api-core/schedule"

	componentsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/components/components_v1connect"
)

const buttonTSX = `/**
 * @libraryId react-component-library:Button
 * @version 1.0.0
 */
export const Button = () => <button>click</button>;
`

func setupModule(t *testing.T) (*mux.Router, string) {
	t.Helper()
	d := db.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), d,
		apidb.SchemaProviderFunc(localdb.SystemSchema),
		apidb.SchemaProviderFunc(internalcomponents.Schema),
	))

	root := t.TempDir()
	logger := log.New(io.Discard, "", 0)

	// Components module first — preview depends on its service surface
	// but the test wires its own shared service so both modules read
	// the same on-disk content.
	componentsModule := componentsH.ModuleWithRoot(d, schedule.System(), root, logger)
	svc, _ := componentsH.BuildService(d, schedule.System(), root)
	previewModule := previewH.Module(svc, logger)

	r := mux.NewRouter()
	componentsModule.Mount(r)
	previewModule.Mount(r)
	return r, root
}

func TestModule_Shape(t *testing.T) {
	r, _ := setupModule(t)
	require.NotNil(t, r)
	require.Len(t, previewH.Endpoints, 3, "preview ships asset bundling, composition bundling, and composition rendering")
}

func TestModule_BundleRoundTrip(t *testing.T) {
	r, root := setupModule(t)

	writeButtonManifest(t, root, buttonTSX)

	rw := callConnect(r, componentsconnect.ComponentsServiceIndexComponentsProcedure, `{}`)
	require.Equal(t, http.StatusOK, rw.Code, rw.Body.String())

	rw = callConnect(r, componentsconnect.ComponentsServiceGetComponentByLibraryIdProcedure,
		`{"libraryId":"react-component-library:Button"}`)
	require.Equal(t, http.StatusOK, rw.Code, rw.Body.String())
	id := extractFirstID(t, rw.Body.String())

	rw = callConnect(r, previewconnect.PreviewServiceGetPreviewBundleProcedure, `{"id":"`+id+`"}`)
	require.Equal(t, http.StatusOK, rw.Code, rw.Body.String())
	body := rw.Body.String()
	require.Contains(t, body, `"js":`)
	require.Contains(t, body, `"sha256":`)
	require.Contains(t, body, `"sourcePath":"components/Button/versions/1.0.0/Button.tsx"`)
}

func TestModule_BundleNotFound(t *testing.T) {
	r, _ := setupModule(t)
	rw := callConnect(r, previewconnect.PreviewServiceGetPreviewBundleProcedure, `{"id":"ghost"}`)
	require.Equal(t, http.StatusNotFound, rw.Code, rw.Body.String())
}

func TestModule_HarnessHTML(t *testing.T) {
	r, root := setupModule(t)
	writeButtonManifest(t, root, buttonTSX)
	rw := callConnect(r, componentsconnect.ComponentsServiceIndexComponentsProcedure, `{}`)
	require.Equal(t, http.StatusOK, rw.Code, rw.Body.String())
	rw = callConnect(r, componentsconnect.ComponentsServiceGetComponentByLibraryIdProcedure,
		`{"libraryId":"react-component-library:Button"}`)
	id := extractFirstID(t, rw.Body.String())

	req, _ := http.NewRequest(http.MethodGet, "/preview/"+id+"/harness.html", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	body := rec.Body.String()
	require.Contains(t, body, `<!doctype html>`)
	require.Contains(t, body, `importmap`)
	require.Contains(t, body, `/preview/runtime/react-dom@18.3.1/client.js`)
	require.NotContains(t, body, `https://esm.sh/react`)
	require.Contains(t, body, `--color-primary`)
	require.Contains(t, body, `data:text/javascript;base64,`)
	require.Contains(t, body, `preview-ready`)
	require.Contains(t, body, `id="root"`)
	// Cache-busting works because the inlined sha is unique per save.
	require.Contains(t, body, `name="bundle-sha256"`)
	// req TH-003: harness installs a theme-apply listener that sets
	// each token as a CSS custom property on :root.
	require.Contains(t, body, `rcl-theme-apply`)
	require.Contains(t, body, `installThemeBridge(window,`)
	require.Contains(t, body, `root.style.setProperty(key, tokens[key])`)
	require.Contains(t, body, `rcl-theme-applied`)
	// Every story measures its fixture checks with the one embedded rule owner
	// and reports them on both the result and the re-measure messages.
	require.Contains(t, body, `rcl-fixture-checks/v2`)
	require.Contains(t, body, `buildFixtureChecks(facts, previewStory, readEnvironment(document), "natural")`)
	require.Equal(t, 2, strings.Count(body, "\n    fixtureChecks,\n    pageChecks,"), "result and measure messages both carry fixtureChecks")
	// The workbench changes dir, motion and text size in place; BAS keeps URL params.
	require.Contains(t, body, `rcl-preview-environment`)
	require.Contains(t, body, `rcl-preview-environment-applied`)
	require.Contains(t, body, `installEnvironmentBridge(window,`)
	require.Contains(t, body, `captureParams.get("textScale")`)
}

func TestModule_HarnessStoryUsesResolvedLatestVersion(t *testing.T) {
	r, root := setupModule(t)
	writeButtonManifest(t, root, buttonTSX)
	versionDir := filepath.Join(root, "components", "Button", "versions", "1.0.0")
	require.NoError(t, os.WriteFile(filepath.Join(versionDir, "story.tsx"), []byte(`export function Default() { return <div>story-marker</div>; }
`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(versionDir, "story.json"), []byte(`{
  "schemaVersion": 5,
  "kind": "component",
  "args": {"fields": []},
  "environment": {"fixtures": []},
  "stories": [{"id": "default", "name": "Default", "mode": "live", "args": {},
    "composition": {"specimen": {"module": "./story.tsx", "export": "Default"}}}]
}`), 0o600))
	rw := callConnect(r, componentsconnect.ComponentsServiceIndexComponentsProcedure, `{}`)
	require.Equal(t, http.StatusOK, rw.Code, rw.Body.String())
	rw = callConnect(r, componentsconnect.ComponentsServiceGetComponentByLibraryIdProcedure,
		`{"libraryId":"react-component-library:Button"}`)
	id := extractFirstID(t, rw.Body.String())

	req := httptest.NewRequest(http.MethodGet, "/preview/"+id+"/harness.html?story=default", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotContains(t, rec.Body.String(), `__STORY_HARNESS_MODULE_URL__`)
	require.NotContains(t, rec.Body.String(), `data:text/javascript;base64,Cg==`, "latest story must be bundled with its resolved version")

	// A later draft projection can remain after publication removes its files.
	// Default navigation must still use the manifest's published latest pointer.
	draftDir := filepath.Join(root, "components", "Button", "versions", "1.1.0-draft.1")
	require.NoError(t, os.MkdirAll(draftDir, 0o700))
	for _, name := range []string{"Button.tsx", "story.tsx", "story.json"} {
		body, err := os.ReadFile(filepath.Join(versionDir, name))
		require.NoError(t, err)
		body = []byte(strings.ReplaceAll(string(body), "@version 1.0.0", "@version 1.1.0-draft.1"))
		require.NoError(t, os.WriteFile(filepath.Join(draftDir, name), body, 0o600))
	}
	manifestPath := filepath.Join(root, "components", "Button", "component.json")
	manifest, err := os.ReadFile(manifestPath)
	require.NoError(t, err)
	manifest = []byte(strings.Replace(string(manifest), `"latest": "1.0.0",`, `"latest": "1.0.0", "draft": "1.1.0-draft.1",`, 1))
	require.NoError(t, os.WriteFile(manifestPath, manifest, 0o600))
	rw = callConnect(r, componentsconnect.ComponentsServiceIndexComponentsProcedure, `{}`)
	require.Equal(t, http.StatusOK, rw.Code, rw.Body.String())

	draftRequest := httptest.NewRequest(http.MethodGet, "/preview/"+id+"/harness.html?story=default&version=1.1.0-draft.1", nil)
	draftResponse := httptest.NewRecorder()
	r.ServeHTTP(draftResponse, draftRequest)
	require.Equal(t, http.StatusOK, draftResponse.Code, draftResponse.Body.String())
	require.NoError(t, os.Remove(filepath.Join(draftDir, "story.json")))

	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, "removed draft must not shadow the published story: %s", rec.Body.String())
	draftResponse = httptest.NewRecorder()
	r.ServeHTTP(draftResponse, draftRequest)
	require.Equal(t, http.StatusNotFound, draftResponse.Code, "explicit missing draft must not fall back to another version")
}

func TestModule_HarnessUsesSelectedKitAndRejectsMissingCompiledUtilities(t *testing.T) {
	r, root := setupModule(t)
	writeButtonManifest(t, root, buttonTSX)
	rw := callConnect(r, componentsconnect.ComponentsServiceIndexComponentsProcedure, `{}`)
	require.Equal(t, http.StatusOK, rw.Code, rw.Body.String())
	rw = callConnect(r, componentsconnect.ComponentsServiceGetComponentByLibraryIdProcedure,
		`{"libraryId":"react-component-library:Button"}`)
	id := extractFirstID(t, rw.Body.String())

	cases := []struct {
		kit     string
		radius  string
		profile string
	}{
		{kit: "vrooli-default", radius: "--radius-control: 0.375rem", profile: "operational"},
		{kit: "vrooli-command-display", radius: "--radius-control: 10px", profile: "operational"},
		{kit: "vrooli-conversion-landing", radius: "--radius-control: 9999px", profile: "marketing"},
	}
	for _, tc := range cases {
		req := httptest.NewRequest(http.MethodGet, "/preview/"+id+"/harness.html?kit="+tc.kit, nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code, tc.kit)
		require.Contains(t, rec.Body.String(), tc.radius, tc.kit)
		require.Contains(t, rec.Body.String(), `data-rcl-kit="`+tc.kit+`"`, tc.kit)
		require.Contains(t, rec.Body.String(), `DESIGN_KIT_SURFACE_PROFILES`, tc.kit)
		require.Contains(t, rec.Body.String(), `"`+tc.kit+`": "`+tc.profile+`"`, tc.kit)
	}

	req := httptest.NewRequest(http.MethodGet, "/preview/"+id+"/harness.html?kit=system", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, "legacy system kit should resolve to the default kit")
	require.Contains(t, rec.Body.String(), "--radius-control: 0.375rem")

	req = httptest.NewRequest(http.MethodGet, "/preview/"+id+"/harness.html?kit=missing-kit", nil)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	require.Equal(t, http.StatusInternalServerError, rec.Code)
}

func TestModule_HarnessAcceptsLibraryID(t *testing.T) {
	r, root := setupModule(t)
	writeButtonManifest(t, root, buttonTSX)
	rw := callConnect(r, componentsconnect.ComponentsServiceIndexComponentsProcedure, `{}`)
	require.Equal(t, http.StatusOK, rw.Code, rw.Body.String())

	req, _ := http.NewRequest(http.MethodGet, "/preview/react-component-library:Button/harness.html", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `components/Button/versions/1.0.0/Button.tsx`)
	require.Contains(t, rec.Body.String(), `name="component-id" content="react-component-library:Button"`)
}

func TestModule_HarnessUnknownStoryNamesDeclaredIDs(t *testing.T) {
	r, root := setupModule(t)
	writeButtonManifest(t, root, buttonTSX)
	storyPath := filepath.Join(root, "components", "Button", "versions", "1.0.0", "story.json")
	require.NoError(t, os.WriteFile(storyPath, []byte(`{
  "schemaVersion": 5,
  "kind": "component",
  "args": {"fields": []},
  "environment": {"fixtures": []},
  "stories": [{"id": "default", "name": "Default", "args": {}}]
}`), 0o600))
	rw := callConnect(r, componentsconnect.ComponentsServiceIndexComponentsProcedure, `{}`)
	require.Equal(t, http.StatusOK, rw.Code, rw.Body.String())

	req := httptest.NewRequest(http.MethodGet, "/preview/react-component-library:Button/harness.html?story=missing", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `declared ids: default`)
}

func TestModule_RuntimeReactServesVendoredESM(t *testing.T) {
	r, _ := setupModule(t)
	req, _ := http.NewRequest(http.MethodGet, "/preview/runtime/react@18.3.1/index.js", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Header().Get("Content-Type"), "application/javascript")
	require.Contains(t, rec.Body.String(), "export")
	require.Contains(t, rec.Body.String(), "createElement")
	require.NotContains(t, rec.Body.String(), "https://esm.sh")
}

func TestModule_RuntimeReactJSXRuntimeServesNamedExports(t *testing.T) {
	r, _ := setupModule(t)
	req, _ := http.NewRequest(http.MethodGet, "/preview/runtime/react@18.3.1/jsx-runtime.js", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	body := rec.Body.String()
	require.Contains(t, body, "export {")
	require.Contains(t, body, "  jsx,")
	require.Contains(t, body, "  jsxs")
	require.Contains(t, body, "  Fragment,")
	require.NotContains(t, body, "https://esm.sh")
}

func TestModule_RuntimeReactDOMClientServesNamedExports(t *testing.T) {
	r, _ := setupModule(t)
	req, _ := http.NewRequest(http.MethodGet, "/preview/runtime/react-dom@18.3.1/client.js", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	body := rec.Body.String()
	require.Contains(t, body, "export {")
	require.Contains(t, body, "  createRoot,")
	require.Contains(t, body, "  hydrateRoot")
	require.Contains(t, body, `if (name === "react")`)
	require.NotContains(t, body, "https://esm.sh")
}

func TestModule_HarnessNotFound(t *testing.T) {
	r, _ := setupModule(t)
	req, _ := http.NewRequest(http.MethodGet, "/preview/ghost/harness.html", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
}

func TestModule_HarnessBundleError(t *testing.T) {
	r, root := setupModule(t)

	// Component file passes the header gate but is syntactically broken,
	// so the indexer succeeds and esbuild later rejects it.
	writeComponentManifest(t, root, "Broken", "react-component-library:Broken", `/**
 * @libraryId react-component-library:Broken
 * @version 1.0.0
 */
export const Broken = () => <div
`)
	rw := callConnect(r, componentsconnect.ComponentsServiceIndexComponentsProcedure, `{}`)
	require.Equal(t, http.StatusOK, rw.Code, rw.Body.String())
	rw = callConnect(r, componentsconnect.ComponentsServiceGetComponentByLibraryIdProcedure,
		`{"libraryId":"react-component-library:Broken"}`)
	require.Equal(t, http.StatusOK, rw.Code, rw.Body.String())
	id := extractFirstID(t, rw.Body.String())

	req, _ := http.NewRequest(http.MethodGet, "/preview/"+id+"/harness.html", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code, "bundler errors must not report preview readiness")
	require.Contains(t, rec.Body.String(), "bundle failed")
}

// Proto/Connect parity for the preview domain is now enforced globally
// by TestProtoConnectParity in api/internal/modules/registry_test.go.

func extractFirstID(t *testing.T, body string) string {
	t.Helper()
	idStart := strings.Index(body, `"id":"`)
	require.NotEqual(t, -1, idStart, "no id in body %q", body)
	idStart += len(`"id":"`)
	idEnd := strings.Index(body[idStart:], `"`)
	require.NotEqual(t, -1, idEnd)
	return body[idStart : idStart+idEnd]
}

func writeButtonManifest(t *testing.T, root, source string) {
	t.Helper()
	writeComponentManifest(t, root, "Button", "react-component-library:Button", source)
}

func writeComponentManifest(t *testing.T, root, slug, libraryID, source string) {
	t.Helper()
	dir := filepath.Join(root, "components", slug)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "versions", "1.0.0"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "component.json"), []byte(`{
  "libraryId": "`+libraryID+`",
  "displayName": "`+slug+`",
  "description": "",
  "tags": [],
  "latest": "1.0.0",
  "deprecatedVersions": []
}`), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "versions", "1.0.0", slug+".tsx"), []byte(source), 0o600))
}

func callConnect(r *mux.Router, path, body string) *httptest.ResponseRecorder {
	req, _ := http.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rw := httptest.NewRecorder()
	r.ServeHTTP(rw, req)
	return rw
}

func TestModule_CompositionRejectsUnpinnedTemplate(t *testing.T) {
	r, _ := setupModule(t)
	response := callConnect(r, previewconnect.PreviewServiceGetCompositionBundleProcedure, `{"revision":"test-revision","template":{"catalogId":"templates.collection-page","version":"latest","export":"CollectionPage"}}`)
	require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), "exact version")
}
