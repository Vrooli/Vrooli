package edge

import (
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"

	"scenario-to-cloud/domain"
)

// Proxy layout shared with `vrooli cloud-target edge route apply`. The main
// Caddyfile is host-owned; this owner writes only its snippet.
const (
	CaddyMainConfigPath = "/etc/caddy/Caddyfile"
	CaddyConfDir        = "/etc/caddy/conf.d"
	CaddyImportLine     = "import conf.d/*.caddy"
	snippetPrefix       = "vrooli-"
	snippetSuffix       = ".caddy"
)

// SnippetPath is the per-deployment snippet on the target.
func SnippetPath(deploymentID string) string {
	return path.Join(CaddyConfDir, snippetPrefix+deploymentID+snippetSuffix)
}

// RenderSnippet renders the site blocks for the spec's routes and nothing
// else: no global options, no imports. The ACME directory and the DNS-01
// provider are site-level tls options so the snippet never needs the global
// block, and the provider token is referenced through an environment
// placeholder the credential authority populates on the target; no secret
// is ever rendered.
func RenderSnippet(spec domain.EdgeSpec) string { return RenderSnippetForOperation(spec, "") }

// RenderSnippetForOperation emits the fixed target identity route only when
// the typed plan carries an activated release identity.
func RenderSnippetForOperation(spec domain.EdgeSpec, operationID string) string {
	routes := append([]domain.EdgeRoute(nil), spec.Routes...)
	sort.Slice(routes, func(i, j int) bool {
		if routes[i].Host != routes[j].Host {
			return routes[i].Host < routes[j].Host
		}
		return routes[i].PathPrefix < routes[j].PathPrefix
	})
	var b strings.Builder
	fmt.Fprintf(&b, "# vrooli deployment %s (edge spec %s); managed by scenario-to-cloud, do not edit\n", spec.DeploymentID, spec.Digest)
	for i := 0; i < len(routes); {
		host := routes[i].Host
		j := i
		for j < len(routes) && routes[j].Host == host {
			j++
		}
		fmt.Fprintf(&b, "%s {\n", host)
		if strings.TrimSpace(spec.ACMEEmail) != "" {
			fmt.Fprintf(&b, "  tls %s {\n", strings.TrimSpace(spec.ACMEEmail))
		} else {
			b.WriteString("  tls {\n")
		}
		fmt.Fprintf(&b, "    ca %s\n", ACMECA(spec.ACMEEnvironment))
		if spec.DNSProvider != nil && spec.DNSProvider.Provider != "" && spec.DNSProvider.EnvVar != "" {
			fmt.Fprintf(&b, "    dns %s {env.%s}\n", spec.DNSProvider.Provider, spec.DNSProvider.EnvVar)
		}
		b.WriteString("  }\n")
		if spec.PublicRelease != nil && strings.EqualFold(host, strings.TrimSpace(spec.Domain)) {
			body, _ := json.Marshal(map[string]string{"deployment_id": spec.DeploymentID, "release_digest": spec.PublicRelease.ReleaseDigest, "bundle_sha256": spec.PublicRelease.BundleSHA256, "operation_id": operationID})
			b.WriteString("  handle /.well-known/vrooli/release {\n")
			b.WriteString("    header Cache-Control \"no-store, no-cache, must-revalidate, max-age=0\"\n")
			fmt.Fprintf(&b, "    respond %s 200\n", strconv.Quote(string(body)))
			b.WriteString("  }\n")
		}
		for k := i; k < j; k++ {
			route := routes[k]
			if strings.TrimSpace(route.PathPrefix) != "" {
				fmt.Fprintf(&b, "  handle %s* {\n", strings.TrimRight(route.PathPrefix, "/"))
				fmt.Fprintf(&b, "    reverse_proxy 127.0.0.1:%d\n", route.UpstreamPort)
				b.WriteString("  }\n")
			} else {
				fmt.Fprintf(&b, "  reverse_proxy 127.0.0.1:%d\n", route.UpstreamPort)
			}
		}
		b.WriteString("}\n")
		i = j
	}
	redirectHosts := append([]string(nil), spec.RedirectHosts...)
	sort.Strings(redirectHosts)
	for _, host := range redirectHosts {
		host = strings.TrimSpace(host)
		if host == "" {
			continue
		}
		fmt.Fprintf(&b, "%s {\n", host)
		if strings.TrimSpace(spec.ACMEEmail) != "" {
			fmt.Fprintf(&b, "  tls %s {\n", strings.TrimSpace(spec.ACMEEmail))
		} else {
			b.WriteString("  tls {\n")
		}
		fmt.Fprintf(&b, "    ca %s\n", ACMECA(spec.ACMEEnvironment))
		if spec.DNSProvider != nil && spec.DNSProvider.Provider != "" && spec.DNSProvider.EnvVar != "" {
			fmt.Fprintf(&b, "    dns %s {env.%s}\n", spec.DNSProvider.Provider, spec.DNSProvider.EnvVar)
		}
		b.WriteString("  }\n")
		fmt.Fprintf(&b, "  redir https://%s{uri} permanent\n", strings.TrimSpace(spec.Domain))
		b.WriteString("}\n")
	}
	return b.String()
}

// TargetSpec is the wire shape `vrooli cloud-target edge route apply`
// consumes (internal/cloudtarget.EdgeRouteSpec). It carries the rendered
// snippet so the target owner can verify scope without a second renderer.
type TargetSpec struct {
	SchemaVersion      int                           `json:"schema_version"`
	DeploymentID       string                        `json:"deployment_id"`
	Domain             string                        `json:"domain"`
	Routes             []domain.EdgeRoute            `json:"routes"`
	RedirectHosts      []string                      `json:"redirect_hosts,omitempty"`
	Snippet            string                        `json:"snippet"`
	ACMEEnvironment    string                        `json:"acme_environment"`
	PublicRelease      *domain.PublicReleaseIdentity `json:"public_release,omitempty"`
	ReleaseOperationID string                        `json:"release_operation_id,omitempty"`
}

// TargetSpecJSON renders the target verb input for a spec.
func TargetSpecJSON(spec domain.EdgeSpec, operationID ...string) ([]byte, error) {
	op := ""
	if len(operationID) > 0 {
		op = operationID[0]
	}
	return json.Marshal(TargetSpec{SchemaVersion: 1, DeploymentID: spec.DeploymentID, Domain: spec.Domain, Routes: spec.Routes, RedirectHosts: spec.RedirectHosts, Snippet: RenderSnippetForOperation(spec, op), ACMEEnvironment: spec.ACMEEnvironment, PublicRelease: spec.PublicRelease, ReleaseOperationID: op})
}

// RouteHosts lists the public hosts in sorted order.
func RouteHosts(spec domain.EdgeSpec) []string {
	hosts := make([]string, 0, len(spec.Routes))
	for _, route := range spec.Routes {
		hosts = append(hosts, route.Host)
	}
	sort.Strings(hosts)
	return hosts
}
