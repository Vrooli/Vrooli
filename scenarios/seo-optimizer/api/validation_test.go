package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	repo "github.com/vrooli/repo-contract-go"
	validation "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1/scenariovalidationv1connect"
	"seo-optimizer-api/internal/capture"
	"seo-optimizer-api/internal/release"
)

func TestPublicPagesConnect(t *testing.T) {
	root, err := repo.ResolveRepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	own := repo.ScenarioRoot(tmp, "seo-optimizer")
	if err = os.MkdirAll(filepath.Dir(own), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(repo.ScenarioRoot(root, "seo-optimizer"), own); err != nil {
		t.Fatal(err)
	}
	_, handler, err := pageHandler(tmp, tmp)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	defer server.Close()
	client := rpc.NewScenarioValidationServiceClient(server.Client(), server.URL)
	ctx := context.Background()
	if _, err = client.DescribeProvider(ctx, connect.NewRequest(&validation.DescribeProviderRequest{})); err != nil {
		t.Fatal(err)
	}
	target := repo.ScenarioRoot(tmp, "unfamiliar")
	if err = os.MkdirAll(filepath.Join(target, ".vrooli"), 0700); err != nil {
		t.Fatal(err)
	}
	save := func(path string, v any) {
		t.Helper()
		data, e := json.Marshal(v)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(path, data, 0600); e != nil {
			t.Fatal(e)
		}
	}
	check := func(expect validation.ValidationStatus) {
		t.Helper()
		res, err := client.ValidateScenario(ctx, connect.NewRequest(&validation.ValidateScenarioRequest{Scenario: "unfamiliar", Path: target}))
		if err != nil {
			t.Fatal(err)
		}
		if res.Msg.Status != expect {
			t.Fatalf("got %v, expected %v", res.Msg.Status, expect)
		}
	}
	check(validation.ValidationStatus_VALIDATION_STATUS_NOT_EVALUATED)
	manifest := release.Manifest{Exposure: "api-only", Release: "r1"}
	proof := release.Receipt{Scenario: "unfamiliar", Exposure: "api-only", Release: "r1", ObservedAt: time.Now().UTC()}
	update := func() {
		save(filepath.Join(target, ".vrooli", "seo.json"), manifest)
		save(filepath.Join(tmp, "unfamiliar.json"), proof)
	}
	update()
	check(validation.ValidationStatus_VALIDATION_STATUS_SKIPPED)
	manifest.Exposure = "private"
	manifest.Routes = []release.Route{{URL: "https://example.test/preview"}}
	proof.Exposure = "private"
	proof.Routes = []release.Observation{{Page: capture.Report{URL: "https://example.test/preview", Source: capture.Evidence{HTTPStatus: 200}}}}
	update()
	check(validation.ValidationStatus_VALIDATION_STATUS_FAILED)
	proof.Routes[0].Page.Source.HTTPStatus = 403
	update()
	check(validation.ValidationStatus_VALIDATION_STATUS_PASSED)
}
