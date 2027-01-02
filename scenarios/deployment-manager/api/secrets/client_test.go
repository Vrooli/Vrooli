package secrets

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gorilla/mux"
)

func TestDeploymentPlanIncludesMigratedStrategies(t *testing.T) {
	router := mux.NewRouter()
	router.HandleFunc("/api/v1/deployment/secrets/{scenario}", ServePlan)
	count := 0
	for _, tier := range []string{"tier-1-local", "tier-2-desktop", "tier-4-saas"} {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/deployment/secrets/deployment-manager?tier="+tier+"&resources=postgres,vault,edge-dns&include_optional=true", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		var plan manifest
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &plan) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		for _, e := range plan.Secrets {
			if e.HandlingStrategy != "unspecified" {
				count++
			}
			if e.SecretKey == "POSTGRES_PASSWORD" && tier == "tier-4-saas" && (e.LogicalID != "vrooli/postgres" || e.Field != "password" || e.HandlingStrategy != "generate" || e.GeneratorTemplate["length"] != float64(25)) {
				t.Fatalf("password metadata %+v", e)
			}
		}
	}
	if count != 12 {
		t.Fatalf("migrated %d strategies", count)
	}
}

func TestScenarioPlanAndResourceIdentity(t *testing.T) {
	root := t.TempDir()
	write := func(path, data string) {
		p := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("scenarios/demo/.vrooli/service.json", `{"dependencies":{"resources":{"postgres":{}}},"credentials":{"descriptors":[{"logical_id":"vrooli/demo","env":"KEY"}]}}`)
	write("resources/postgres/resource.json", `{"credentials":{"descriptors":[{"logical_id":"vrooli/postgres","field":"password","env":"KEY"}]}}`)
	write("resources/postgres/deployment-secrets.json", `[{"secret_key":"KEY","required":true,"handling_strategy":"prompt"}]`)
	write("scenarios/demo/.vrooli/deployment-secrets.json", `[{"secret_key":"OPTIONAL","handling_strategy":"strip"}]`)
	m, err := buildPlan(context.Background(), root, "demo", "", nil, false)
	if err != nil || len(m.Secrets) != 1 || len(m.BundleSecrets) != 1 || m.BundleSecrets[0].LogicalID != "vrooli/postgres" || m.BundleSecrets[0].Field != "password" {
		t.Fatal(m, err)
	}
	m, err = buildPlan(context.Background(), root, "demo", "", nil, true)
	if err != nil || len(m.Secrets) != 2 || len(m.BundleSecrets) != 1 {
		t.Fatal(m, err)
	}
	if _, err = buildPlan(context.Background(), root, "demo", "", []string{"../bad"}, true); err == nil {
		t.Fatal("accepted invalid resource")
	}
}
