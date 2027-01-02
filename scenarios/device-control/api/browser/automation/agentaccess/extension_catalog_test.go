package agentaccess

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	be "github.com/vrooli/vrooli/packages/browserextension-go"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
)

func TestManagedCatalogInstall(t *testing.T) {
	p := sessionpermission.Profile{ExtensionAccess: true, ExtensionInstall: true, ExtensionPermissions: be.InHouseExtensionPermissions()}
	managed := string(sessionpermission.BackendManaged)
	hasVault := func(backend string) bool {
		for _, item := range availableExtensions(backend, p) {
			if item.ID == be.SecretsManagerExtensionID {
				return true
			}
		}
		return false
	}
	if !hasVault(managed) || hasVault(string(sessionpermission.BackendUserAttached)) {
		t.Fatal("wrong catalog scope")
	}
	p.ExtensionPermissions[be.SecretsManagerExtensionID] = []string{"storage"}
	if hasVault(managed) {
		t.Fatal("offered release to underscoped profile")
	}
	req := installExtensionRequest{Scenario: "secrets-manager"}
	if err := req.resolveRelease(); err != nil || req.ExtensionID != be.SecretsManagerExtensionID || !isSHA256Hex(req.ExpectedDigest) || req.ArtifactRef == "" {
		t.Fatalf("bad release: %+v %v", req, err)
	}
	for _, bad := range []installExtensionRequest{{Scenario: "unknown"}, {Scenario: "secrets-manager", ExpectedDigest: "override"}, {Scenario: "secrets-manager", ExtensionID: "different"}} {
		if bad.resolveRelease() == nil {
			t.Fatal("unexpected release resolution")
		}
	}
}

// Optional contract with the locally running artifact authority. No browser
// identity or user vault is needed to check a release's admission metadata.
func TestPherkadCatalogAgainstArtifactOwner(t *testing.T) {
	base := os.Getenv("PHERKAD_TEST_ARTIFACT_OWNER")
	if base == "" {
		t.Skip("requires scenario-to-extension")
	}
	req := installExtensionRequest{Scenario: "secrets-manager"}
	if err := req.resolveRelease(); err != nil {
		t.Fatal(err)
	}
	verifier, err := NewScenarioToExtensionArtifactVerifier(base, nil)
	if err != nil {
		t.Fatal(err)
	}
	artifact, err := verifier.VerifyBrowserExtensionArtifact(t.Context(), req.ArtifactRef, req.ExpectedDigest)
	if err != nil {
		t.Fatal(err)
	}
	p := sessionpermission.Profile{ExtensionAccess: true, ExtensionInstall: true, ExtensionPermissions: be.InHouseExtensionPermissions()}
	if err := verifyExtensionArtifactProfile(p, artifact, req.ExtensionID, req.ArtifactRef, req.ExpectedDigest); err != nil {
		t.Fatal(err)
	}
	if artifact.PermissionProbe != extensionPermissionProbeChromeGetAllV1 {
		t.Fatal("missing runtime grant evidence")
	}
}

func TestProvisionExtensionsBeforePublication(t *testing.T) {
	req := installExtensionRequest{Scenario: "secrets-manager"}
	if err := req.resolveRelease(); err != nil {
		t.Fatal(err)
	}
	artifact := extensionArtifactFixture()
	artifact.ExtensionID, artifact.ArtifactRef, artifact.Digest = req.ExtensionID, req.ArtifactRef, req.ExpectedDigest
	for _, ext := range be.InHouseExtensions {
		if ext.ID == req.ExtensionID {
			artifact.Version = ext.Version
		}
	}
	h := newExtensionArtifactHarness(t, artifact, nil)
	ctx := withBridgeContextCaller(t.Context(), h.callerID)
	delete(h.broker.entries, h.entry.sessionID)
	h.entry.profile.ExtensionPermissions[req.ExtensionID] = append(be.InHouseExtensionPermissions()[req.ExtensionID], "https://example.test/*")
	h.entry.profile.Approval = sessionpermission.ApprovalSafetyPass
	if result := h.broker.provisionExtensions(ctx, h.entry); len(result) > 0 || h.verifier.Load() != 0 {
		t.Fatal("approval must precede provisioning")
	}
	h.entry.profile.Approval = sessionpermission.ApprovalNone
	result := h.broker.provisionExtensions(ctx, h.entry)
	if result[req.ExtensionID] != "installed" || h.entry.session.FirstPartyExtensions()[req.ExtensionID] != artifact.Version || h.controller.installs != 1 {
		t.Fatalf("missing verified installation: %v", result)
	}
	h.broker.entries[h.entry.sessionID] = h.entry
	if _, err := h.broker.UnloadExtension(ctx, h.entry.sessionID, artifact.ExtensionID); err != nil {
		t.Fatal(err)
	}
	if len(h.entry.session.FirstPartyExtensions()) != 0 {
		t.Fatal("stale extension after unload")
	}
	h.policy.revoke()
	result = h.broker.provisionExtensions(ctx, h.entry)
	if result[req.ExtensionID] != "install_unconfirmed" || h.controller.installs != 1 {
		t.Fatalf("revoked session installed: %v", result)
	}
}

// Exercise the private target index through real owner metadata, download,
// archive verification and staging. The driver is a lease-checking fixture.
func TestPherkadPrivateWorkspaceAgainstArtifactOwner(t *testing.T) {
	base := os.Getenv("PHERKAD_TEST_ARTIFACT_OWNER")
	if base == "" {
		t.Skip("requires scenario-to-extension")
	}
	var release installExtensionRequest
	release.Scenario = "secrets-manager"
	if err := release.resolveRelease(); err != nil {
		t.Fatal(err)
	}
	execution := uuid.New()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/session/start":
			var request driver.CreateSessionRequest
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.Options.PermissionProfile != nil || request.Options.WorkspaceExtensions[release.ExtensionID] != release.ExpectedDigest {
				t.Errorf("workspace start missing pinned release or inherited agent profile: %v", err)
			}
			_ = json.NewEncoder(w).Encode(driver.CreateSessionResponse{SessionID: "workspace", ActivePageID: "page", LeaseID: "lease"})
		case "/session/workspace/extensions/install":
			if r.Header.Get(driver.SessionExecutionHeader) != execution.String() || r.Header.Get(driver.SessionLeaseHeader) != "lease" {
				t.Error("wrong owner or lease")
			}
			var req struct {
				Directory string `json:"directory_path"`
				Artifact  struct {
					ID      string `json:"extension_id"`
					Version string `json:"version"`
				} `json:"artifact"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
				return
			}
			if _, err := os.Stat(filepath.Join(req.Directory, "manifest.json")); err != nil {
				t.Error(err)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"session_id": "workspace", "extension": map[string]any{"id": req.Artifact.ID, "version": req.Artifact.Version, "enabled": true, "path": req.Directory}})
		case "/session/workspace/close":
			_, _ = w.Write([]byte(`{"success":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := driver.NewClientWithURL(server.URL, driver.WithoutCircuitBreaker())
	if err != nil {
		t.Fatal(err)
	}
	manager := session.NewManagerWithClient(client)
	controller, err := NewManagedExtensionController(manager, base, WithManagedExtensionStagingRoot(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	target, err := manager.PrivateIndex().Create(t.Context(), session.Spec{ExecutionID: execution, WorkflowID: uuid.New(), Mode: session.ModeHybrid, ReuseMode: "fresh", BrowserBackend: "managed", Labels: map[string]string{"purpose": "managed-browser-target"}, WorkspaceExtensions: controller})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := manager.Get(target.ID()); ok {
		t.Error("private workspace appeared in public index")
	}
	if target.FirstPartyExtensions()[release.ExtensionID] == "" {
		t.Error("no verified first-party receipt")
	}
	if err := target.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(controller.staged) != 0 || len(target.FirstPartyExtensions()) != 0 {
		t.Fatal("workspace retained artifacts after close")
	}
}

// Exercise the same artifact pin, staging directory, private lease and driver
// route used on first open, without relying on an existing Chrome profile.
func TestManagedWorkspaceChromeRelease(t *testing.T) {
	origin, key := os.Getenv("DEVICE_CONTROL_PROTECTED_DRIVER_FIXTURE_URL"), os.Getenv("DEVICE_CONTROL_DRIVER_KEY")
	owner := os.Getenv("PHERKAD_TEST_ARTIFACT_OWNER")
	if origin == "" || owner == "" || key == "" {
		t.Skip("requires authenticated isolated driver fixture and artifact owner")
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.User != nil || u.Path != "" {
		t.Fatal("expected local driver fixture")
	}
	client, err := driver.NewClientWithURL(origin, driver.WithTransportKey(key))
	if err != nil {
		t.Fatal(err)
	}
	manager := session.NewManagerWithClient(client)
	controller, err := NewManagedExtensionController(manager, owner)
	if err != nil {
		t.Fatal(err)
	}
	target, err := manager.PrivateIndex().Create(t.Context(), session.Spec{
		ExecutionID: uuid.New(), WorkflowID: uuid.New(), Mode: session.ModeHybrid,
		ReuseMode: "fresh", BrowserBackend: "managed", Labels: map[string]string{"purpose": "managed-browser-target"},
		WorkspaceExtensions: controller,
	})
	if err != nil {
		t.Fatal(err)
	}
	release := installExtensionRequest{Scenario: "secrets-manager"}
	err = release.resolveRelease()
	if err != nil || target.FirstPartyExtensions()[release.ExtensionID] == "" {
		t.Errorf("Pherkad missing from the fresh browser: %v", err)
	}
	for _, action := range []string{"open_popup", "popup_frame", "popup_close"} {
		result, err := target.WorkspaceExtensionAction(t.Context(), release.ExtensionID, action, nil)
		if err != nil {
			t.Errorf("owner %s: %v", action, err)
			break
		}
		if action == "popup_frame" {
			var frame struct {
				PNG string `json:"image_base64"`
			}
			if json.Unmarshal(result, &frame) != nil || len(frame.PNG) < 100 {
				t.Error("missing popup image")
			}
		}
	}
	if err := target.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(controller.staged) != 0 {
		t.Error("staged extension still present after close")
	}

	// Substitute only the run grant and evidence sink. Open, install and
	// query through the real broker, artifact owner and isolated browser.
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("<title>Session test</title>")) }))
	defer site.Close()
	profile := sessionpermission.Profile{
		ID: "agent-extension", ProfileID: "managed-default", ProfileMode: "fresh", Effect: sessionpermission.EffectAct,
		Approval: sessionpermission.ApprovalNone, View: true, Control: true, URLAllow: []string{site.URL + "/*"},
		ExtensionAccess: true, ExtensionInstall: true, ExtensionLoad: true, ExtensionPermissions: be.InHouseExtensionPermissions(),
	}
	policy, err := sessionpermission.New(profile, nil)
	if err != nil {
		t.Fatal(err)
	}
	broker, err := NewBroker(manager, bridgeProfileResolver{profile: profile, authorizer: policy}, &bridgeOpenRecorder{}, bridgeCaller("caller"), controller)
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := NewScenarioToExtensionArtifactVerifier(owner, nil)
	if err != nil {
		t.Fatal(err)
	}
	broker.SetExtensionArtifactVerifier(verifier)
	broker.SetEvidenceRecorder(identityEvidenceRecorder{})
	broker.SetTrustedOpenContextResolver(fixedOpenContext(TrustedBrowserOpenContext{CallerID: "caller", GrantReceipt: "grant", IdentityToken: "signed-test", PermissionRef: profile.ID}))
	broker.SetCapabilityReporter(staticCapabilityReporter{{Backend: sessionpermission.BackendManaged, Qualified: true, EvidenceID: "test-driver", Capabilities: requiredCapabilities(profile, "managed")}})
	info, err := broker.Open(t.Context(), OpenRequest{Backend: "managed", StartURL: site.URL + "/"})
	if err != nil {
		t.Fatal(err)
	}
	defer broker.Close(t.Context(), info.SessionID)
	if info.ExtensionProvisioning[release.ExtensionID] != "installed" {
		t.Errorf("agent extension result: %v", info.ExtensionProvisioning)
	}
	result, err := broker.ExtensionAction(t.Context(), info.SessionID, release.ExtensionID, "prepare_credential_use", nil)
	var prepared struct {
		Origin string `json:"origin"`
	}
	if err != nil || json.Unmarshal(result, &prepared) != nil || prepared.Origin != site.URL {
		t.Errorf("agent failed to prepare current site: %v", err)
	}
	inventory, err := broker.SelectedTabExtensions(t.Context(), info.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range inventory.Extensions {
		if item.ID == release.ExtensionID && item.Enabled && item.ArtifactVerified && item.ArtifactSHA256 == release.ExpectedDigest && item.PermissionEvidence.Status == sessionpermission.ExtensionPermissionEvidenceEffective {
			return
		}
	}
	t.Fatal("agent inventory lacks an enabled, verified release with effective permission evidence")
}
