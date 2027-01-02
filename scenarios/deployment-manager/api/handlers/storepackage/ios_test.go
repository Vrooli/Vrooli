package storepackage

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"deployment-manager/internal/authz"
	"deployment-manager/internal/office"
	"deployment-manager/internal/storepackage"
	"deployment-manager/internal/testutil"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

const appleReview = `{"action":"review","identity":{"team_id":"TEAM000001","bundle_id":"org.test.clock","app_name":"Clock","version_name":"1.2.3","version_code":"7"}}`

type appleFixture struct {
	t            *testing.T
	router       *mux.Router
	actor        identity.Principal
	dist         string
	receipt      ramp.Artifact
	approved     atomic.Bool
	builds       atomic.Int32
	badSignature bool
}

func makeIPA(t *testing.T, dest, dist string) ramp.Artifact {
	t.Helper()
	path := filepath.Join(dest, "1234567890abcdef", "ios", "archive-123", "export", "App.ipa")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	var data bytes.Buffer
	z := zip.NewWriter(&data)
	icon, err := os.ReadFile(filepath.Join(dist, "mobile-icon.png"))
	require.NoError(t, err)
	for entry, body := range map[string][]byte{"App": []byte("app"), "Info.plist": []byte("metadata"), "_CodeSignature/CodeResources": []byte("signature"), "public/index.html": []byte("apple-store"), "public/mobile-icon.png": icon} {
		w, err := z.Create("Payload/App.app/" + entry)
		require.NoError(t, err)
		_, err = w.Write(body)
		require.NoError(t, err)
	}
	require.NoError(t, z.Close())
	require.NoError(t, os.WriteFile(path, data.Bytes(), 0600))
	digest := fmt.Sprintf("%x", sha256.Sum256(data.Bytes()))
	return ramp.Artifact{Kind: "ipa", LocalPath: path, ImmutableRef: "ios-build:sha256:" + digest, Metadata: map[string]string{"bundle_id": "org.test.clock", "app_name": "Clock", "version_name": "1.2.3", "version_code": "7", "sha256": digest}}
}

func (f *appleFixture) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" && r.URL.Path == "/api/v1/ios/readiness" {
		state := "unavailable"
		if f.approved.Load() {
			state = "ready"
		}
		fmt.Fprintf(w, `{"rungs":[{"id":"signing-reference","state":"%s"},{"id":"developer-program","state":"ready"},{"id":"verified-identity","state":"ready"},{"id":"macos-build-host","state":"ready"}]}`, state)
		return
	}
	if r.Method != "POST" || r.URL.Path != "/api/v1/ios/build" {
		f.t.Errorf("unexpected route %s", r.URL.Path)
		w.WriteHeader(404)
		return
	}
	f.builds.Add(1)
	f.checkRequest(r)
	response := f.receipt
	response.CreatedAt = time.Now().UTC()
	json.NewEncoder(w).Encode(response)
}

func (f *appleFixture) checkRequest(r *http.Request) {
	var req ramp.BuildRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		f.t.Error(err)
	}
	if req.SourceRef == f.dist || req.Parameters["distribution"] != "apple-store" || req.Parameters["team_id"] != "TEAM000001" || req.Parameters["store_prep"] != "true" {
		f.t.Errorf("unexpected owner payload %+v", req)
	}
	if _, err := ramp.MobileIdentity(req, "bundle_id"); err != nil {
		f.t.Error(err)
	}

}

func newAppleFixture(t *testing.T) *appleFixture {
	db := testutil.OpenSQLite(t)
	_, err := db.Exec(`CREATE TABLE profiles(id TEXT PRIMARY KEY,scenario TEXT); INSERT INTO profiles VALUES('p','clock');` + storepackage.Schema() + office.Schema())
	require.NoError(t, err)
	catalog, err := ramp.Shops()
	require.NoError(t, err)
	h := New(db).WithOffice(office.New(db, catalog))
	ctx := t.Context()
	require.NoError(t, h.office.Save(ctx, "operator", office.Edit{Kind: "seller", Seller: office.Seller{Kind: "me", Name: "Clock"}}))
	require.NoError(t, h.office.Save(ctx, "operator", office.Edit{Kind: "paper", Revision: 1, ID: "Apple Developer Program", Record: office.Record{Status: "ok"}}))
	_, err = h.store.SetSigner(ctx, storepackage.Target{App: "clock", Profile: "p", Shop: "ios"}, "operator", 0, strings.Repeat("a", 64))
	require.NoError(t, err)
	f := &appleFixture{t: t, router: mux.NewRouter(), dist: t.TempDir(), actor: identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "owner", Scopes: []string{authz.ReadCapability, authz.WriteCapability}}}
	require.NoError(t, os.WriteFile(filepath.Join(f.dist, "index.html"), []byte("vrooli-packaging-channel"), 0600))
	var pngData bytes.Buffer
	require.NoError(t, png.Encode(&pngData, image.NewGray(image.Rect(0, 0, 1024, 1024))))
	require.NoError(t, os.WriteFile(filepath.Join(f.dist, "mobile-icon.png"), pngData.Bytes(), 0600))
	output := t.TempDir()
	f.receipt = makeIPA(t, output, f.dist)
	server := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(server.Close)
	h.apple = appleHost{base: server.URL + "/api/v1/ios/", output: output, source: func(string) (string, error) { return f.dist, nil }, verify: func(_ context.Context, _ string, p storepackage.IOSPlan) error {
		if f.badSignature || p.Signer != strings.Repeat("a", 64) {
			return errors.New("signature mismatch")
		}
		return nil
	}}
	h.RegisterRoutes(f.router)
	f.approved.Store(true)
	return f
}

func (f *appleFixture) call(body string, status int) string {
	f.t.Helper()
	method := "POST"
	if body == "" {
		method = "GET"
	}
	req := httptest.NewRequest(method, "/api/v1/shops/ios/export?app=clock&profile=p", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	f.router.ServeHTTP(w, req.WithContext(identity.WithPrincipal(req.Context(), f.actor)))
	require.Equal(f.t, status, w.Code, w.Body.String())
	return w.Body.String()
}

func (f *appleFixture) approve() string {
	f.t.Helper()
	var result struct {
		ID string `json:"review_id"`
	}
	require.NoError(f.t, json.Unmarshal([]byte(f.call(appleReview, 200)), &result))
	require.NotEmpty(f.t, result.ID)
	return fmt.Sprintf(`{"action":"export","review_id":"%s","confirm_signing":true}`, result.ID)
}

func TestIOSExportRequiresSameHumanAndCurrentReadiness(t *testing.T) {
	f := newAppleFixture(t)
	body := f.approve()
	require.Zero(t, f.builds.Load())
	f.actor.Kind = identity.ActorAgent
	f.call(body, 403)
	f.actor.Kind = identity.ActorHuman
	f.actor.Subject = "different"
	f.call(body, 409)
	f.actor.Subject = "owner"
	f.call(strings.Replace(body, "true", "false", 1), 400)
	f.approved.Store(false)
	f.call(body, 409)
	require.Contains(t, f.call("", 200), "Provision an App Store signing identity.")
	require.Zero(t, f.builds.Load())
	f.approved.Store(true)
	require.Contains(t, f.call(body, 200), f.receipt.Metadata["sha256"])
	require.Contains(t, f.call("", 200), `"state":"verified"`)
	f.call(body, 409)
	require.Equal(t, int32(1), f.builds.Load())
}

func TestIOSReviewRejectsInvalidIdentityAndChangedSource(t *testing.T) {
	f := newAppleFixture(t)
	for from, to := range map[string]string{"TEAM000001": "team", "org.test.clock": "com.vrooli.generated.app", "1.2.3": "1.2.3-beta", "7": "0", "Clock": "$(NAME)"} {
		f.call(strings.Replace(appleReview, from, to, 1), 400)
	}
	body := f.approve()
	require.NoError(t, os.WriteFile(filepath.Join(f.dist, "index.html"), []byte("other"), 0600))
	f.call(body, 409)
	require.NoError(t, os.Remove(filepath.Join(f.dist, "mobile-icon.png")))
	require.Contains(t, f.call(appleReview, 400), "mobile-icon.png")
	require.Zero(t, f.builds.Load())
}

func TestIOSUnknownWhenSignaturePathOrContentDisagrees(t *testing.T) {
	f := newAppleFixture(t)
	f.badSignature = true
	f.call(f.approve(), 503)
	f.badSignature = false
	require.NoError(t, os.WriteFile(f.receipt.LocalPath, []byte("different"), 0600))
	f.call(f.approve(), 503)
	f.receipt.LocalPath = "/etc/invalid"
	f.call(f.approve(), 503)
	require.Contains(t, f.call("", 200), `"state":"unknown"`)
	require.NotContains(t, f.call("", 200), "receipt")
}

func TestAppleBundleIdentityRequiresExactMetadata(t *testing.T) {
	plan := storepackage.IOSPlan{IOSIdentity: storepackage.IOSIdentity{Bundle: "org.example.demo", Version: "1.2.3", Code: "3", Name: "Demo"}}
	info := map[string]any{"CFBundleIdentifier": plan.Bundle, "CFBundleShortVersionString": plan.Version, "CFBundleVersion": plan.Code, "CFBundleDisplayName": plan.Name}
	if err := checkAppleIdentity(info, plan); err != nil {
		t.Fatal(err)
	}
	for key, value := range info {
		info[key] = "other"
		if checkAppleIdentity(info, plan) == nil {
			t.Errorf("accepted altered %s", key)
		}
		info[key] = value
	}
	info["CFBundleVersion"] = float64(3)
	if checkAppleIdentity(info, plan) == nil {
		t.Error("accepted invalid build number type")
	}
}
