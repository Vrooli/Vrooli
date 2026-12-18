package mcpcatalog

import (
	"reflect"
	"slices"
	"sync"
)

var accountBuiltins = sync.OnceValues(func() (Catalog, error) { return Load("") })

func (s Server) accountBridge() bool {
	return s.Transport == "stdio" && s.Command == "integration-hub" && s.Auth.ManagedBy == "mcp-remote"
}

// ReviewedAccount requires an unchanged, enabled builtin with an explicit allowlist.
func (s Server) ReviewedAccount() bool {
	if !s.Enabled || !s.accountBridge() || len(s.AgentTools) == 0 {
		return false
	}
	c, err := accountBuiltins()
	if err != nil {
		return false
	}
	trusted, ok := c.Lookup(s.ID)
	return ok && reflect.DeepEqual(s, trusted)
}

// AllowsAccountTool checks the definition and exact tool name before use.
func (s Server) AllowsAccountTool(name string) bool {
	return slices.Contains(s.AgentTools, name) && s.ReviewedAccount()
}
