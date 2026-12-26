// Shared extension contract. Keep this in one place so the handshake, host
// registration and local probes cannot drift from each other.
const BRIDGE_PROTOCOL_VERSIONS = ['1'];
const BRIDGE_CAPABILITIES = [
  'agent-tab', 'close-tabs', 'host-poll', 'permission-inventory', 'recording',
  'selected-tab-control', 'selected-tab-observations', 'workspace-registration',
];

function bridgeStatusContract() {
  return {
    version: 1,
    extensionVersion: chrome.runtime.getManifest().version,
    protocolVersions: BRIDGE_PROTOCOL_VERSIONS.slice(),
    capabilities: BRIDGE_CAPABILITIES.slice(),
  };
}

function bridgeHostContract() {
  return {
    extension_version: chrome.runtime.getManifest().version,
    protocol_versions: BRIDGE_PROTOCOL_VERSIONS.slice(),
    capabilities: BRIDGE_CAPABILITIES.slice(),
  };
}
