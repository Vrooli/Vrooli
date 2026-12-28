package execplan

import (
	"encoding/base64"
	"encoding/json"
	"regexp"
	"strings"

	"scenario-to-cloud/domain"
	"scenario-to-cloud/edge"
)

var releaseDigestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func publicReleaseDigest(in CompileInputs) string {
	for _, candidate := range []string{in.ReleaseArtifacts.ID, in.Observations.ActiveReleaseDigest} {
		candidate = strings.TrimPrefix(strings.TrimSpace(candidate), "sha256:")
		if releaseDigestPattern.MatchString(candidate) {
			return candidate
		}
	}
	// A bare canonical digest is useful in direct owner tests. sha256:<bundle>
	// placeholders are intentionally not exposed as release identity.
	candidate := strings.TrimSpace(in.Release.Digest)
	if releaseDigestPattern.MatchString(candidate) {
		return candidate
	}
	return ""
}

// deriveEdgeRoute resolves the one public route from the closure's declared
// listeners through the edge policy (a scenario's public listener need not be
// named "ui"). A deployment without declared listeners keeps the launch
// contract: the manifest's ui port behind the apex host.
func deriveEdgeRoute(in CompileInputs, uiPort int) (host string, port int, listenerID string) {
	spec := deriveEdgeSpec(in, uiPort)
	if len(spec.Routes) > 0 {
		r := spec.Routes[0]
		return r.Host, r.UpstreamPort, r.ListenerID
	}
	return strings.TrimSpace(in.Manifest.Edge.Domain), uiPort, in.Deployment.ScenarioID + "/ui"
}

func deriveEdgeSpec(in CompileInputs, uiPort int) domain.EdgeSpec {
	releaseDigest := publicReleaseDigest(in)
	domainName := strings.TrimSpace(in.Manifest.Edge.Domain)
	listenerID := in.Deployment.ScenarioID + "/ui"
	if in.Closure != nil && len(in.Closure.Listeners) > 0 && domainName != "" {
		spec, err := edge.Derive(edge.PolicyInputs{
			DeploymentID:    in.Deployment.ID,
			ScenarioID:      in.Deployment.ScenarioID,
			Environment:     in.Deployment.Environment,
			Domain:          domainName,
			Listeners:       in.Closure.Listeners,
			Ports:           in.Manifest.Ports,
			ACMEEmail:       in.Manifest.Edge.Caddy.Email,
			ACMEEnvironment: in.Manifest.Edge.ACMEEnvironment,
		})
		if err == nil {
			if releaseDigest != "" && in.ReleaseArtifacts.BundleSHA256 != "" {
				spec.PublicRelease = &domain.PublicReleaseIdentity{ReleaseDigest: releaseDigest, BundleSHA256: strings.TrimPrefix(in.ReleaseArtifacts.BundleSHA256, "sha256:")}
				spec.Digest, _ = edge.Digest(spec)
			}
			return spec
		}
	}
	spec := domain.EdgeSpec{SchemaVersion: "1", DeploymentID: in.Deployment.ID, ScenarioID: in.Deployment.ScenarioID, Domain: domainName, Routes: []domain.EdgeRoute{{Host: domainName, UpstreamPort: uiPort, ListenerID: listenerID}}, RedirectHosts: edge.CanonicalRedirectHosts(domainName), FirewallAllow: []int{80, 443}, ACMEEnvironment: in.Manifest.Edge.ACMEEnvironment, ACMEEmail: strings.TrimSpace(in.Manifest.Edge.Caddy.Email)}
	if releaseDigest != "" && in.ReleaseArtifacts.BundleSHA256 != "" {
		spec.PublicRelease = &domain.PublicReleaseIdentity{ReleaseDigest: releaseDigest, BundleSHA256: strings.TrimPrefix(in.ReleaseArtifacts.BundleSHA256, "sha256:")}
		spec.Digest, _ = edge.Digest(spec)
	}
	return spec
}

func encodeEdgeSpec(spec domain.EdgeSpec) string {
	encoded, err := json.Marshal(spec)
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(encoded)
}
