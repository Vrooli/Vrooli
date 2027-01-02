package server

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"deployment-manager/deployments"
	"deployment-manager/handlers/builds"
	"deployment-manager/handlers/shops"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
)

// Walk the actual HTTP registrations. A documented route must still be
// callable, and every new method for these resources needs a contract.
func TestDeploymentWorkspaceOpenAPI(t *testing.T) {
	router := mux.NewRouter()
	registerDeploymentRoutes(router, nil, authn.Config{}, builds.NewIsolatedHandler(t.TempDir(), nil), nil)
	(&shops.Handler{}).RegisterRoutes(router)
	(&Server{Router: router, CloudDeploymentsHandler: &deployments.CloudDeploymentsHandler{}}).registerReleaseRoutes()
	raw, err := os.ReadFile("../../docs/api/shops.openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]json.RawMessage
	}
	if err = json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	scope := regexp.MustCompile(`^/api/v1/(website|planner|builds|build-pauses|agent)(/|$)`)
	documented := map[string]bool{}
	for endpoint, ops := range spec.Paths {
		if scope.MatchString(endpoint) {
			for verb := range ops {
				if verb != "parameters" {
					documented[strings.ToUpper(verb)+" "+endpoint] = true
				}
			}
		}
	}
	// A mux path may constrain a variable with a regex containing repetitions.
	constrained := regexp.MustCompile(`\{(\w+):([^{}]|\{[0-9,]+\})+\}`)
	err = router.Walk(func(route *mux.Route, _ *mux.Router, _ []*mux.Route) error {
		path, err := route.GetPathTemplate()
		if err != nil {
			return err
		}
		if !scope.MatchString(path) {
			return nil
		}
		path = constrained.ReplaceAllString(path, "{$1}")
		methods, err := route.GetMethods()
		if err != nil {
			return err
		}
		for _, method := range methods {
			key := method + " " + path
			if !documented[key] {
				t.Errorf("missing from shops.openapi.json: %s", key)
			}
			delete(documented, key)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for key := range documented {
		t.Errorf("no matching registered route for %s", key)
	}
}
