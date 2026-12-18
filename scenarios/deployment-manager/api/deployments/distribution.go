package deployments

import (
	"fmt"
	"strings"

	"deployment-manager/bundles"
	runtimeManifest "github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
)

var storeDistributionChannels = map[string]bool{"apple-store": true, "google-play": true, "microsoft-store": true}

func applyDistribution(manifest *bundles.Manifest, scenario, channel string, optInTunnel bool) (string, error) {
	channel = strings.TrimSpace(channel)
	if channel == "" {
		channel = "direct"
	}
	if channel != "direct" && !storeDistributionChannels[channel] {
		return "", fmt.Errorf("unsupported distribution channel %q", channel)
	}
	manifest.Distribution = channel
	if storeDistributionChannels[channel] {
		manifest.Peers = withoutTunnelPeer(manifest.Peers)
		manifest.ProgramBindingPeers = withoutTunnelPeer(manifest.ProgramBindingPeers)
		filtered := manifest.Services[:0]
		for _, service := range manifest.Services {
			if service.ID != "tunnel-manager--api" && service.ID != "tunnel-manager--ui" {
				filtered = append(filtered, service)
			}
		}
		manifest.Services = filtered
		return channel, nil
	}
	if scenario != "web-console" && !optInTunnel {
		return channel, nil
	}
	peerFound := false
	for _, peer := range manifest.Peers {
		if peer.Scenario == "tunnel-manager" && peer.BundlePolicy == "embed" {
			peerFound = true
			break
		}
	}
	if !peerFound {
		return "", fmt.Errorf("analyzer snapshot does not declare tunnel-manager as an embedded peer")
	}
	services := make(map[string]bool, len(manifest.Services))
	for _, service := range manifest.Services {
		services[service.ID] = true
	}
	for _, id := range []string{"tunnel-manager--api", "tunnel-manager--ui"} {
		if !services[id] {
			return "", fmt.Errorf("analyzer snapshot is missing required tunnel-manager service %s", id)
		}
	}
	return channel, nil
}

func withoutTunnelPeer(peers []runtimeManifest.Peer) []runtimeManifest.Peer {
	filtered := peers[:0]
	for _, peer := range peers {
		if peer.Scenario != "tunnel-manager" {
			filtered = append(filtered, peer)
		}
	}
	return filtered
}
