package manifest

// EmbeddedOnly identifies providers bound to this installation. Discovery
// cannot replace one half of an app-private relationship with a registry peer.
func (m *Manifest) EmbeddedOnly(owner string) bool {
	if m == nil {
		return false
	}
	for _, p := range m.Peers {
		if p.Scenario == owner {
			return p.BundlePolicy == "embed"
		}
	}
	return false
}

type WorkspaceLink struct{ Provider, Caller string }

// WorkspaceLinks is the trusted API topology. Bundle metadata can select
// providers but cannot grant a new caller access to a private listener.
func WorkspaceLinks() []WorkspaceLink {
	return []WorkspaceLink{{"agent-manager", "web-console"}, {"browser-automation-studio", "agent-manager"}}
}

func (m *Manifest) PrivateProvider(owner string) bool {
	if m == nil || m.Authentication == nil || m.Authentication.Mode != "personal_local" || !m.EmbeddedOnly(owner) {
		return false
	}
	for _, link := range WorkspaceLinks() {
		if link.Provider == owner && (link.Caller == m.App.Scenario || m.EmbeddedOnly(link.Caller)) {
			return true
		}
	}
	return false
}
