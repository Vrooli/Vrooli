package deployments

import (
	"context"
	"encoding/json"
	"github.com/vrooli/api-core/receiptsigning"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/releases"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestWebsiteReleaseSourceRequiresTheSameCleanBundle(t *testing.T) {
	const scenario = "landing-page-business-suite"
	commit := strings.Repeat("c", 40)
	r := CloudDeploymentReceipt{ScenarioID: scenario, BundleSHA256: "archive", ReleaseDigest: "sha256:release"}
	for _, change := range []string{"", "bundle", "release", "scenario", "dirty", "commit", "incomplete"} {
		t.Run(change, func(t *testing.T) {
			rel := &releasesv1.Release{ReleaseDigest: "release", Complete: true, Inputs: &releasesv1.ReleaseInputs{ScenarioId: scenario, Source: &releasesv1.ReleaseSource{Commit: commit}}, Manifest: &releasesv1.ReleaseManifest{BundleSha256: "archive"}}
			switch change {
			case "bundle":
				rel.Manifest.BundleSha256 = "other"
			case "release":
				rel.ReleaseDigest = "other"
			case "scenario":
				rel.Inputs.ScenarioId = "other"
			case "dirty":
				rel.Inputs.Source.Dirty = true
			case "commit":
				rel.Inputs.Source.Commit = ""
			case "incomplete":
				rel.Complete = false
			}
			source, err := releaseSource(r, &releasesv1.GetReleaseResponse{SchemaVersion: "1", Release: rel})
			if change == "dirty" || change == "commit" {
				if err != nil || source.Commit != "" || source.BundleSHA256 != r.BundleSHA256 {
					t.Fatalf("unverified source claimed: %+v error=%v", source, err)
				}
				return
			}
			if (err == nil) != (change == "") || err == nil && source.Commit != commit {
				t.Fatalf("source=%+v error=%v", source, err)
			}
		})
	}
}

func TestWebsiteReleaseRequiresActiveProductionTarget(t *testing.T) {
	d := CloudDeploymentOption{ScenarioID: LPBSScenarioSlug, Environment: "production", DeploymentID: "release", TargetID: "machine", Domain: "app.example"}
	matches := func(row CloudDeploymentOption) bool {
		return matchesWebsiteDeployment(row, "release", "App.Example", "production")
	}
	if !matches(d) {
		t.Fatal("expected the active production server")
	}
	for _, change := range []func(*CloudDeploymentOption){
		func(d *CloudDeploymentOption) { d.ScenarioID = "web-console" },
		func(d *CloudDeploymentOption) { d.Environment = "staging" },
		func(d *CloudDeploymentOption) { d.RetiredByOperationID = "retired" },
		func(d *CloudDeploymentOption) { d.TargetID = "" },
		func(d *CloudDeploymentOption) { d.DeploymentID = "other" },
		func(d *CloudDeploymentOption) { d.Domain = "other.example" },
	} {
		row := d
		change(&row)
		if matches(row) {
			t.Errorf("accepted unrelated deployment %+v", row)
		}
	}
}

type websiteOwner struct {
	cloudDeploymentReaderFake
	reads int
}

func (w *websiteOwner) WebsiteRelease(_ context.Context, d CloudDeploymentOption) (WebsiteRelease, error) {
	w.reads++
	return WebsiteRelease{TargetID: d.TargetID, BundleSHA256: strings.Repeat("b", 64), ObservedAt: time.Now().UTC()}, nil
}

func TestWebsiteHistorySeparatesPreviewAndProduction(t *testing.T) {
	reader := &websiteOwner{}
	reader.items = []CloudDeploymentOption{
		{ScenarioID: LPBSScenarioSlug, DeploymentID: "live", TargetID: "machine:prod", Environment: "production", Domain: "shop.example"},
		{ScenarioID: LPBSScenarioSlug, DeploymentID: "preview", TargetID: "machine:preview", Environment: "staging", Domain: "staging.shop.example"},
	}
	for _, tc := range []struct {
		name, query string
		status      int
		target      string
	}{
		{"production", "domain=Shop.example&deployment=live", 200, "machine:prod"},
		{"staging", "domain=staging.shop.example&deployment=preview&environment=staging", 200, "machine:preview"},
		{"missing environment", "domain=staging.shop.example&deployment=preview", 409, ""},
		{"wrong environment", "domain=shop.example&deployment=live&environment=staging", 409, ""},
		{"wrong domain", "domain=staging.shop.example&deployment=live", 409, ""},
		{"unsupported", "domain=shop.example&deployment=live&environment=testing", 409, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := reader.reads
			w := httptest.NewRecorder()
			h := NewCloudDeploymentsHandler(CloudInventory{Reader: reader}, func(*http.Request) error { return nil })
			h.WebsiteRelease(w, httptest.NewRequest("GET", "/api/v1/website/release?"+tc.query, nil))
			if w.Code != tc.status || (reader.reads == before) != (tc.target == "") || !strings.Contains(w.Body.String(), tc.target) {
				t.Fatalf("read=%d status=%d body=%s", reader.reads-before, w.Code, w.Body.String())
			}
		})
	}
}

func TestWebsiteHistoryRecognizesOnlySignedExactBundleActivations(t *testing.T) {
	owner := receiptsigning.NewDevelopmentSigner()
	d := CloudDeploymentOption{DeploymentID: "dep-gov", TargetID: "machine:test", Domain: "shop.example", ScenarioID: LPBSScenarioSlug, Environment: "production"}
	for _, change := range []string{"", "domain", "machine", "future", "tampered", "bundle", "scenario"} {
		t.Run(change, func(t *testing.T) {
			r := governedCloudReceipt("", d.TargetID)
			r.ScenarioID = d.ScenarioID
			r.DestinationDomain = d.Domain
			r.ObservedAt = time.Now().UTC().Add(-72 * time.Hour)
			switch change {
			case "domain":
				r.DestinationDomain = "other.example"
			case "machine":
				r.TargetKey = "machine:other"
			case "future":
				r.ObservedAt = time.Now().UTC().Add(time.Hour)
			case "bundle":
				r.BundleSHA256 = "bad"
			case "scenario":
				r.ScenarioID = "web-console"
			}
			canonical, err := r.CanonicalJSON()
			if err != nil {
				t.Fatal(err)
			}
			sig, err := owner.Sign(t.Context(), receiptsigning.PurposeCloudEvidenceReceipt, canonical)
			if err != nil {
				t.Fatal(err)
			}
			r.Signature, err = json.Marshal(sig)
			if err != nil {
				t.Fatal(err)
			}
			if change == "tampered" {
				r.BundleSHA256 = strings.Repeat("c", 64)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Method != "GET" || req.URL.Path != "/api/v1/deployments/dep-gov/receipt" || req.URL.RawQuery != "" {
					t.Errorf("unexpected deployment request %s", req.URL)
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"receipt": r})
			}))
			t.Cleanup(server.Close)
			client := NewHTTPCloudHealthClientAt(server.URL, nil)
			client.receiptVerifier = owner
			history, err := client.WebsiteRelease(t.Context(), d)
			if change != "" {
				if err == nil {
					t.Fatalf("accepted %s receipt", change)
				}
				return
			}
			if err != nil || history.BundleSHA256 != r.BundleSHA256 || history.TargetID != d.TargetID || history.Commit != "" || !history.ObservedAt.Equal(r.ObservedAt) {
				t.Fatalf("history=%+v err=%v", history, err)
			}
		})
	}
}
