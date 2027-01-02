package config

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/api-core/storage"
)

// connectorDir is shared by readiness, reads and writes. A marked request
// with no active lease cannot fall back to the operator’s connector.
func (d *Deps) connectorDir(ctx context.Context) (string, error) {
	return d.Roots.PickRequired(ctx, storage.ClassState)
}

// readLocalIngress parses the ingress hostnames/services out of the local
// cloudflared config.yml. A missing file is treated as empty ingress (the
// first sync writes it).
func (s *service) readLocalIngress(ctx context.Context) ([]IngressRule, error) {
	dir, err := s.deps.connectorDir(ctx)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open local config directory: %w", err)
	}
	defer root.Close()
	data, err := root.ReadFile(filepath.Base(s.deps.LocalConfigPath))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read local config: %w", err)
	}
	return parseIngressYAML(data), nil
}

// writeLocalIngress renders the cloudflared config.yml from the desired
// ingress, backing up any existing file first.
func (s *service) writeLocalIngress(ctx context.Context, cfg TunnelConfig, desired []IngressRule) error {
	dir, err := s.deps.connectorDir(ctx)
	if err != nil {
		return err
	}
	if err := storage.EnsureDirectory(dir, 0o700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("open config directory: %w", err)
	}
	defer root.Close()
	name := filepath.Base(s.deps.LocalConfigPath)
	// Never replace a link, or overwrite data if a backup could not be made.
	if info, err := root.Lstat(name); err == nil {
		if !info.Mode().IsRegular() {
			return errors.New("local config must be a regular file")
		}
		existing, err := root.ReadFile(name)
		if err != nil {
			return fmt.Errorf("read config for backup: %w", err)
		}
		backup := fmt.Sprintf("%s.backup.%s", name, s.deps.Clock.Now().UTC().Format("20060102-150405.000000000"))
		if err := storage.WriteFileAtomicInRoot(root, backup, existing, 0o600); err != nil {
			return fmt.Errorf("write backup: %w", err)
		}
		s.deps.Roots.RecordWrite(ctx)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect local config: %w", err)
	}
	if err := storage.WriteFileAtomicInRoot(root, name, renderConfigYAML(cfg, desired), 0o600); err != nil {
		return fmt.Errorf("write local config: %w", err)
	}
	s.deps.Roots.RecordWrite(ctx)
	return nil
}

// catchAll is the trailing ingress rule cloudflared requires.
func catchAll() IngressRule { return IngressRule{Service: "http_status:404"} }

// extractHostname strips the URL scheme and path, returning only the
// hostname. e.g. "https://api.example.invalid/x" → "api.example.invalid".
// Ported from the old adapter/systemd.go so config and tunnel derive
// hostnames identically.
func extractHostname(publicURL string) string {
	host := strings.TrimPrefix(publicURL, "https://")
	host = strings.TrimPrefix(host, "http://")
	if i := strings.IndexByte(host, '/'); i >= 0 {
		host = host[:i]
	}
	return host
}

// renderConfigYAML writes a minimal cloudflared config.yml by hand. We do
// NOT pull in a YAML dependency (dependency changes require SDA, out of
// scope); the shape cloudflared needs is small and stable enough to emit
// directly.
func renderConfigYAML(cfg TunnelConfig, rules []IngressRule) []byte {
	var b bytes.Buffer
	if cfg.TunnelID != "" {
		fmt.Fprintf(&b, "tunnel: %s\n", cfg.TunnelID)
	}
	if cfg.CredRef != "" {
		fmt.Fprintf(&b, "credentials-file: %s\n", cfg.CredRef)
	}
	b.WriteString("ingress:\n")
	for _, r := range rules {
		if r.Hostname != "" {
			fmt.Fprintf(&b, "  - hostname: %s\n    service: %s\n", r.Hostname, r.Service)
		} else {
			fmt.Fprintf(&b, "  - service: %s\n", r.Service)
		}
	}
	return b.Bytes()
}

// parseIngressYAML extracts ingress hostname/service pairs from a minimal
// cloudflared config.yml. It only understands the shape renderConfigYAML
// emits (and the equivalent the operator writes) — enough to diff against
// the manifest. Lines are matched on the `hostname:`/`service:` keys.
func parseIngressYAML(data []byte) []IngressRule {
	var (
		rules   []IngressRule
		inItem  bool
		current IngressRule
	)
	flush := func() {
		if inItem {
			rules = append(rules, current)
		}
		current = IngressRule{}
		inItem = false
	}
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		switch {
		case strings.HasPrefix(line, "- hostname:"):
			flush()
			inItem = true
			current.Hostname = strings.TrimSpace(strings.TrimPrefix(line, "- hostname:"))
		case strings.HasPrefix(line, "- service:"):
			flush()
			inItem = true
			current.Service = strings.TrimSpace(strings.TrimPrefix(line, "- service:"))
		case strings.HasPrefix(line, "hostname:") && inItem:
			current.Hostname = strings.TrimSpace(strings.TrimPrefix(line, "hostname:"))
		case strings.HasPrefix(line, "service:") && inItem:
			current.Service = strings.TrimSpace(strings.TrimPrefix(line, "service:"))
		}
	}
	flush()
	// Drop any empty placeholder items.
	out := rules[:0]
	for _, r := range rules {
		if r.Hostname == "" && r.Service == "" {
			continue
		}
		out = append(out, r)
	}
	return out
}
