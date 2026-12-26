package bundleruntime

import (
	"encoding/json"

	"github.com/vrooli/api-core/workspaceipc/desktop"
	"github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
)

// Only the named API processes receive credentials for their side of a link.
// A renderer, plugin, or peer from another installation cannot join by name.
func (s *Supervisor) prepareWorkspaceLinks() {
	s.workspaceLinks = make(map[string]string)
	apis := make(map[string]string)
	for _, svc := range s.opts.Manifest.Services {
		if svc.Type != "api-binary" || svc.ComponentSlice != "" {
			continue
		}
		owner, err := s.serviceOwnerScenario(svc.ID)
		if err != nil || (svc.ID != "api" && svc.ID != owner+"--api") {
			continue
		}
		if svc.ID == "api" || s.opts.Manifest.EmbeddedOnly(owner) {
			apis[owner] = svc.ID
		}
	}
	records := make(map[string]map[string]string)
	for _, edge := range manifest.WorkspaceLinks() {
		a, b := apis[edge.Provider], apis[edge.Caller]
		if a == "" || b == "" {
			continue
		}
		server, client, err := edge.Pair()
		if err != nil {
			continue
		} // The optional channel fails closed; the app can still launch.
		if records[a] == nil {
			records[a] = map[string]string{}
		}
		if records[b] == nil {
			records[b] = map[string]string{}
		}
		records[a][edge.Key()] = server
		records[b][edge.Key()] = client
	}
	for id, links := range records {
		data, err := json.Marshal(links)
		if err == nil {
			s.workspaceLinks[id] = string(data)
		}
	}
}

func (s *Supervisor) bindWorkspaceLinks(svc manifest.Service, env map[string]string) {
	delete(env, desktop.LaunchEnv)
	profile := s.activeDesktopProfile()
	if profile == nil {
		return
	}
	env["VROOLI_AUTH_MODE"] = profile.Mode
	if profile.Mode != "personal_local" || svc.Type != "api-binary" {
		return
	}
	s.workspaceLinksOnce.Do(s.prepareWorkspaceLinks)
	if links := s.workspaceLinks[svc.ID]; links != "" {
		env[desktop.LaunchEnv] = links
	}
}

func (s *Supervisor) activeDesktopProfile() *manifest.AuthenticationProfile {
	if s.authModes == nil {
		return s.opts.Manifest.Authentication
	}
	s.authModes.mu.RLock()
	defer s.authModes.mu.RUnlock()
	return s.authModes.currentProfile()
}
