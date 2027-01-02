package surfaces

import "net/http"

const workspaceLauncherActor = "device-workspace:portal-launcher"

func (s *service) launcherStatus(_ http.ResponseWriter, q request) (any, error) {
	if q.tab != nil || q.browser() || s.guest != nil || q.desktop != nil || q.token != "" {
		return nil, errUnsupported
	}
	if err := empty(q); err != nil {
		return nil, err
	}
	return s.native.PortalLauncherStatus(q.Context(), q.id, workspaceLauncherActor)
}

func (s *service) launcherAction(_ http.ResponseWriter, q request) (any, error) {
	if q.tab != nil || q.browser() || s.guest != nil || q.desktop != nil || q.token != "" {
		return nil, errUnsupported
	}
	var in struct {
		Action string `json:"action"`
	}
	if err := decode(q, &in); err != nil {
		return nil, err
	}
	return s.native.ActOnPortalLauncher(q.Context(), q.id, in.Action, workspaceLauncherActor)
}
