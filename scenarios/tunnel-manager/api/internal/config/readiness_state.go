package config

import (
	"context"
	"path/filepath"
)

func (s *service) readiness(ctx context.Context, cfg TunnelConfig) (ConfigReadiness, error) {
	status, err := s.credentialStatus(ctx)
	if err != nil {
		return ConfigReadiness{}, err
	}
	missing := status.MissingFields
	remoteAvailable := status.Ready
	if len(missing) == 0 && !status.Ready && !cfConfigComplete(s.deps.CF) {
		missing = append([]string(nil), cloudflareCredentialFields...)
		status.MissingFields = append([]string(nil), missing...)
		status.Ready = false
	}
	if s.deps.CredentialStore == nil && len(missing) == 0 && cfConfigComplete(s.deps.CF) {
		remoteAvailable = true
		status.Ready = true
	}
	if s.deps.CredentialStore == nil && s.deps.Ingress != nil {
		remoteAvailable = true
		status.Ready = true
	}
	// Report the effective mode so the UI badge/copy match what drift actually
	// reconciles against: complete credentials ⇒ remote, even when the persisted
	// mode is still the local default.
	desiredMode := s.effectiveMode(ctx, cfg)
	syncReady := desiredMode == ModeLocal || remoteAvailable
	dir, err := s.deps.connectorDir(ctx)
	if err != nil {
		return ConfigReadiness{}, err
	}
	return ConfigReadiness{
		DesiredMode:      desiredMode,
		RemoteAvailable:  remoteAvailable,
		MissingFields:    append([]string(nil), missing...),
		CredentialSource: credentialStatusSource(status),
		CredentialRef:    status.Ref,
		CredentialStatus: status,
		LocalConfigPath:  filepath.Join(dir, filepath.Base(s.deps.LocalConfigPath)),
		SyncReady:        syncReady,
		ModeReason:       readinessReason(desiredMode, remoteAvailable),
	}, nil
}

func (s *service) credentialStatus(ctx context.Context) (CredentialStatus, error) {
	if s.deps.CredentialStore != nil {
		return s.deps.CredentialStore.Status(ctx)
	}
	status := s.deps.CredentialStatus
	if hasCredentialStatus(status) {
		if len(status.Fields) == 0 {
			status.Ready = len(status.MissingFields) == 0
		}
		return status, nil
	}
	return statusFromCFConfig(s.deps.CF), nil
}

func hasCredentialStatus(status CredentialStatus) bool {
	return len(status.Fields) > 0 || len(status.MissingFields) > 0 || status.Source != "" || status.Ref != "" || status.Ready
}

func cfConfigComplete(cfg CFConfig) bool {
	return cfg.APIToken != "" && cfg.AccountID != "" && cfg.TunnelID != ""
}

func defaultedMode(mode Mode) Mode {
	if mode == ModeUnspecified {
		return DefaultMode
	}
	return mode
}

func credentialStatusSource(status CredentialStatus) string {
	if status.Source == "" {
		return credentialSourceMissing
	}
	return status.Source
}

func readinessReason(mode Mode, remoteAvailable bool) string {
	if mode != ModeRemote {
		return "Local mode is ready; sync writes the cloudflared config file and restarts cloudflared."
	}
	if remoteAvailable {
		return "Remote mode is ready; Cloudflare API credentials are present."
	}
	return "Remote mode is unavailable until CLOUDFLARE_ACCOUNT_ID, CLOUDFLARE_TUNNEL_ID, and CLOUDFLARE_API_TOKEN are configured."
}

func statusFromCFConfig(cfg CFConfig) CredentialStatus {
	fields := []CredentialFieldStatus{
		{Name: cloudflareAccountIDField, Present: cfg.AccountID != ""},
		{Name: cloudflareTunnelIDField, Present: cfg.TunnelID != ""},
		{Name: cloudflareAPITokenField, Present: cfg.APIToken != "", Ref: cfg.TokenRef},
	}
	for i := range fields {
		if fields[i].Present {
			fields[i].Source = cfg.Source
			fields[i].Writable = false
		} else {
			fields[i].Source = credentialSourceMissing
			fields[i].Writable = true
		}
	}
	status := buildCredentialStatus(fields)
	if cfg.Source != "" && cfg.Source != "none" {
		status.Source = cfg.Source
	}
	if cfg.TokenRef != "" {
		status.Ref = cfg.TokenRef
	}
	if len(cfg.Missing) > 0 {
		status.MissingFields = append([]string(nil), cfg.Missing...)
		status.Ready = false
	}
	return status
}
