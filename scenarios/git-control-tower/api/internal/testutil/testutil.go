// Package testutil contains shared test infrastructure for the
// git-control-tower API: canonical fakes (mocks/), domain fixtures
// (fixtures/), HTTP/client harnesses (httpx/), and test database helpers (db/).
// String assertions use the canonical api-core/apihttptest owner directly.
//
// No production code may import internal/testutil/...; that contract is
// enforced by no_prod_import_test.go. Keeping this package test-only lets
// helpers depend on testing.T, httptest, and deterministic fake state without
// leaking those choices into runtime code.
package testutil

import (
	"os"
	"strings"
)

// FixtureGitEnv prevents inherited repository, index, hook and config settings
// from redirecting a fixture command outside its temporary repository.
func FixtureGitEnv() []string {
	var env []string
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(entry), "GIT_") {
			env = append(env, entry)
		}
	}
	return append(env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_TEMPLATE_DIR=", "GIT_ALLOW_PROTOCOL=")
}
