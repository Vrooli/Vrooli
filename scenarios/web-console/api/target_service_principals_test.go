package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/principalrole"
	"github.com/vrooli/api-core/serviceprincipal"
)

func TestDeclaresTargetHandoffServicePrincipals(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", filepath.FromSlash(serviceprincipal.DeclarationFile)))
	require.NoError(t, err)
	declared, err := serviceprincipal.ParseDeclarations(raw)
	require.NoError(t, err)

	for _, role := range []principalrole.Role{webConsoleBrowserPaneRole} {
		want := serviceprincipal.Declaration{
			Name:     role.Principal("web-console"),
			Resource: role.Resource,
			Audience: role.Audience,
			Scopes:   []string{role.Scope},
		}
		require.Contains(t, declared, want)
	}
}
