package delivery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	internal "landing-page-business-suite-api/internal/delivery"
)

func TestRequireUpdateAPIKeyRejectsMissingAppKey(t *testing.T) {
	status := 0
	deps := updateTestDependencies(map[string]string{}, func(_ http.ResponseWriter, got int, _, _ string) { status = got })
	RequireUpdateAPIKey(deps, updateAppStub{})(func(http.ResponseWriter, *http.Request) {}).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	if status != http.StatusBadRequest {
		t.Fatalf("status=%d", status)
	}
}

func TestUpdateFileRejectsMissingChannelBeforeLookup(t *testing.T) {
	status := 0
	deps := updateTestDependencies(map[string]string{"app_key": "desktop"}, func(_ http.ResponseWriter, got int, _, _ string) { status = got })
	UpdateFile(deps, updateAssetStub{}, updateArtifactStub{}).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	if status != http.StatusBadRequest {
		t.Fatalf("status=%d", status)
	}
}

func TestUpdateFileRejectsHaltedChannelBeforeAssetLookup(t *testing.T) {
	status := 0
	lookups := 0
	deps := updateTestDependencies(map[string]string{"app_key": "desktop", "channel": "stable", "file": "latest.yml"}, func(_ http.ResponseWriter, got int, _, _ string) { status = got })
	assets := haltedUpdateAssetStub{halted: true, lookup: &lookups}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	UpdateFile(deps, assets, updateArtifactStub{}).ServeHTTP(httptest.NewRecorder(), req)
	if status != http.StatusGone || lookups != 0 {
		t.Fatalf("halted channel status=%d asset_lookups=%d", status, lookups)
	}
}

func TestPutUpdatePolicyRejectsInvalidIntervalBeforeStore(t *testing.T) {
	status, called := 0, false
	deps := updateTestDependencies(map[string]string{"app_key": "desktop"}, func(_ http.ResponseWriter, got int, _, _ string) { status = got })
	apps := updatePolicyStub{get: &internal.App{}, update: func(string, string, internal.UpdatePolicy) error { called = true; return nil }}
	req := httptest.NewRequest(http.MethodPut, "/", bytes.NewBufferString(`{"check_interval_hours":0,"update_mode":"optional"}`))
	PutUpdatePolicy(deps, apps).ServeHTTP(httptest.NewRecorder(), req)
	if status != http.StatusBadRequest || called {
		t.Fatalf("status=%d called=%t", status, called)
	}
}

func TestValidateDownloadRedirectRejectsUnsafeDestinations(t *testing.T) {
	for _, raw := range []string{"", "/relative", "ftp://downloads.example/app.zip", "https://user:pass@downloads.example/app.zip", "https://downloads.example/app.zip#fragment"} {
		if err := validateDownloadRedirect(raw); err == nil {
			t.Errorf("validateDownloadRedirect(%q) accepted unsafe destination", raw)
		}
	}
	if err := validateDownloadRedirect("https://downloads.example/app.zip?signature=short-lived"); err != nil {
		t.Fatalf("valid signed destination rejected: %v", err)
	}
}

func updateTestDependencies(params map[string]string, writeError func(http.ResponseWriter, int, string, string)) UpdateDependencies {
	return UpdateDependencies{
		BundleKey:  func() string { return "bundle" },
		PathParam:  func(_ *http.Request, key string) (string, bool) { value := params[key]; return value, value != "" },
		WriteError: writeError,
		WriteData:  func(http.ResponseWriter, any) {},
		DecodeJSON: func(_ http.ResponseWriter, r *http.Request, target any) bool { return jsonDecode(r, target) },
	}
}

func jsonDecode(r *http.Request, target any) bool {
	if r.Body == nil {
		return false
	}
	return json.NewDecoder(r.Body).Decode(target) == nil
}

type updateAppStub struct {
	app *internal.App
	err error
}

func (s updateAppStub) GetApp(string, string) (*internal.App, error) { return s.app, s.err }

type updateAssetStub struct{}

func (updateAssetStub) GetAssetByVariant(string, string, string, string) (*internal.Asset, error) {
	return nil, errors.New("unexpected lookup")
}

type haltedUpdateAssetStub struct {
	halted bool
	lookup *int
}

func (s haltedUpdateAssetStub) GetAssetByVariant(string, string, string, string) (*internal.Asset, error) {
	*s.lookup = *s.lookup + 1
	return nil, errors.New("asset lookup should not run while channel is halted")
}

func (s haltedUpdateAssetStub) IsChannelHalted(string, string, string) (bool, error) {
	return s.halted, nil
}

type updateArtifactStub struct{}

func (updateArtifactStub) GetArtifact(context.Context, string, int64) (*internal.Artifact, error) {
	return nil, nil
}

func (updateArtifactStub) GetCurrentArtifactByFilename(context.Context, string, string, string, string) (*internal.Artifact, error) {
	return nil, nil
}

func (updateArtifactStub) PresignGetArtifact(context.Context, string, internal.Artifact) (string, error) {
	return "", nil
}

type updatePolicyStub struct {
	get    *internal.App
	update func(string, string, internal.UpdatePolicy) error
}

func (s updatePolicyStub) GetApp(string, string) (*internal.App, error) { return s.get, nil }
func (s updatePolicyStub) UpdateAppPolicy(b, a string, p internal.UpdatePolicy) error {
	return s.update(b, a, p)
}

// Emit the actual owner-produced, parsed manifest for the desktop consumer's
// cross-language identity regression. No hand-shaped transport fixture.
func TestElectronManifestDesktopContract(t *testing.T) {
	manifests := map[string]any{}
	for _, architecture := range []string{"amd64", "arm64"} {
		artifact := &internal.Artifact{AppKey: "web-console", Platform: "linux", ReleaseVersion: "0.0.2", OriginalFilename: "Aquila.AppImage", SHA512: "successor", SizeBytes: 123, UpdatedAt: time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC), Metadata: map[string]interface{}{"architecture": architecture}}
		encoded, err := BuildElectronManifest(artifact, "Fixed: uploads", "stable", "web-console")
		if err != nil {
			t.Fatal(err)
		}
		var manifest map[string]interface{}
		if err := yaml.Unmarshal(encoded, &manifest); err != nil {
			t.Fatal(err)
		}
		binding := manifest["vrooli"].(map[string]interface{})
		if binding["architecture"] != architecture {
			t.Fatalf("owner omitted architecture: %s", encoded)
		}
		manifests[architecture] = manifest
	}
	if output := os.Getenv("J10_MANIFEST_FIXTURE_OUT"); output != "" {
		encoded, err := json.MarshalIndent(manifests, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(output, encoded, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

// Exercise the consumer installed with Aquila when running across both owners.
func TestAquilaUpdaterReadsEveryManifest(t *testing.T) {
	dir := "../../../../web-console/platforms/electron"
	if _, err := os.Stat(dir + "/node_modules/electron-updater/out/providers/Provider.js"); os.IsNotExist(err) {
		t.Skip("install Aquila desktop dependencies for the updater contract")
	}
	for _, file := range []string{"latest.yml", "latest-linux.yml", "latest-mac.yml"} {
		t.Run(file, func(t *testing.T) {
			notes := "Aquila: fixes #123\nversion: fake\n---\n🦅"
			artifact := &internal.Artifact{AppKey: "web-console", Platform: ManifestFilenameToPlatform(file), ReleaseVersion: "1.2.3", OriginalFilename: "Aquila: #1", SHA512: "abc==", SizeBytes: 42}
			body, err := BuildElectronManifest(artifact, notes)
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("node", "-e", `
const {parseUpdateInfo}=require("electron-updater/out/providers/Provider")
const [file,notes,platform]=process.argv.slice(1)
const info=parseUpdateInfo(require("fs").readFileSync(0,"utf8"),file,"https://example.invalid/"+file)
if(info.version!=="1.2.3" || info.releaseNotes!==notes || info.vrooli.platform!==platform || info.files[0].url!=="Aquila: #1" || info.files[0].size!==42) throw Error(JSON.stringify(info))
`, file, notes, artifact.Platform)
			cmd.Dir = dir
			cmd.Stdin = bytes.NewReader(body)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
		})
	}
}

type paidUpdate struct{ presigned bool }

func (*paidUpdate) GetAssetByVariant(bundle, app, platform, variant string) (*internal.Asset, error) {
	id := int64(12)
	return &internal.Asset{AppKey: app, Platform: platform, ArtifactID: &id, RequiresEntitlement: true}, nil
}
func (*paidUpdate) GetArtifact(context.Context, string, int64) (*internal.Artifact, error) {
	return nil, errors.New("unexpected lookup")
}
func (*paidUpdate) GetCurrentArtifactByFilename(context.Context, string, string, string, string) (*internal.Artifact, error) {
	return &internal.Artifact{ID: 12, Platform: "linux"}, nil
}
func (p *paidUpdate) PresignGetArtifact(context.Context, string, internal.Artifact) (string, error) {
	p.presigned = true
	return "https://example.invalid/signed", nil
}

type testEntitlements string

func (s testEntitlements) GetEntitlementStatus(context.Context, string) (string, error) {
	return string(s), nil
}
func TestPaidInstallerRequiresBuyerBeforePresign(t *testing.T) {
	for _, tc := range []struct {
		identity, status string
		want             int
	}{{"", "active", 401}, {"user", "expired", 403}, {"user", "active", 302}} {
		auth := internal.NewDownloadAuthorizer(nil, testEntitlements(tc.status), "bundle")
		deps := updateTestDependencies(map[string]string{"app_key": "desktop", "channel": "stable", "file": "desktop.AppImage"}, func(w http.ResponseWriter, status int, _, _ string) { w.WriteHeader(status) })
		deps.AuthorizeUpdate = func(ctx context.Context, a *internal.Asset) error {
			_, err := auth.AuthorizeAsset(ctx, a, a.AppKey, a.Platform, tc.identity)
			return err
		}
		backend := &paidUpdate{}
		w := httptest.NewRecorder()
		UpdateFile(deps, backend, backend)(w, httptest.NewRequest(http.MethodGet, "/", nil))
		if w.Code != tc.want || backend.presigned != (tc.want == 302) {
			t.Fatalf("case %+v returned %d presign=%v", tc, w.Code, backend.presigned)
		}
	}
}
