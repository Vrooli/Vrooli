package delivery

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.yaml.in/yaml/v3"
	internal "landing-page-business-suite-api/internal/delivery"
)

type trialFixture struct{ updateArtifactStub }

func (trialFixture) Trial(_ context.Context, _ string, _ internal.TrialRequest, v *internal.TrialVisit) (internal.TrialSummary, *internal.TrialOffer, error) {
	if v.Token != "member" {
		return internal.TrialSummary{}, nil, nil
	}
	return internal.TrialSummary{}, &internal.TrialOffer{ID: 2, Version: "1.2.0", Filename: "Demo.AppImage", SHA512: "trial", Paid: true}, nil
}
func (trialFixture) GetAssetByVariant(string, string, string, string) (*internal.Asset, error) {
	id := int64(1)
	return &internal.Asset{ArtifactID: &id}, nil
}
func (trialFixture) GetArtifact(_ context.Context, _ string, id int64) (*internal.Artifact, error) {
	a := &internal.Artifact{ID: id, AppKey: "demo", Platform: "linux", OriginalFilename: "Demo.AppImage", SHA512: "stable", ReleaseVersion: "1.0.0"}
	if id == 2 {
		a.SHA512 = "trial"
		a.ReleaseVersion = "1.2.0"
	}
	return a, nil
}
func TestTrialManifestAndDownloadGates(t *testing.T) {
	params := map[string]string{"app_key": "demo", "channel": "stable", "file": "latest-linux.yml"}
	deps := updateTestDependencies(params, func(w http.ResponseWriter, status int, _, _ string) { w.WriteHeader(status) })
	fixture := trialFixture{}
	deps.Trials = fixture
	deps.AuthorizeUpdate = func(context.Context, *internal.Asset) error { return internal.ErrIdentityRequired }
	run := func(token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("X-Vrooli-Trial", token)
		w := httptest.NewRecorder()
		UpdateFile(deps, fixture, fixture)(w, r)
		return w
	}
	for token, want := range map[string]string{"member": "trial-2-Demo.AppImage", "": "Demo.AppImage", "other": "Demo.AppImage"} {
		w := run(token)
		var m struct {
			Path   string
			Vrooli map[string]string
		}
		if w.Code != 200 || yaml.Unmarshal(w.Body.Bytes(), &m) != nil || m.Path != want || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatal(token, w.Code, w.Body.String())
		}
		if (m.Vrooli["trialId"] == "2") != (token == "member") {
			t.Fatal(m)
		}
	}
	params["file"] = "trial-2-Demo.AppImage"
	if run("other").Code != 404 || run("member").Code != 401 {
		t.Fatal("trial bypassed membership or entitlement")
	}
}

type trialReader struct{ got *internal.TrialRequest }

func (s trialReader) Trial(_ context.Context, _ string, req internal.TrialRequest, _ *internal.TrialVisit) (internal.TrialSummary, *internal.TrialOffer, error) {
	*s.got = req
	return internal.TrialSummary{}, nil, nil
}

func TestTrialAdminCandidateQuery(t *testing.T) {
	var got internal.TrialRequest
	deps := UpdateDependencies{Trials: trialReader{&got}, BundleKey: func() string { return "demo" }, WriteData: func(http.ResponseWriter, any) {}}
	for _, query := range []string{"", "&candidate_version=", "&candidate_version=1.2.3"} {
		r := httptest.NewRequest("GET", "/?app_key=demo&platform=linux"+query, nil)
		TrialAdmin(deps)(httptest.NewRecorder(), r)
		if got.Action != "" || got.App != "demo" || (got.CandidateVersion != nil) != (query != "") || (got.CandidateVersion != nil && *got.CandidateVersion != r.URL.Query().Get("candidate_version")) {
			t.Fatalf("unexpected request for %q: %+v", query, got)
		}
	}
}
