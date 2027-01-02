/**
 * Client-side API resolution
 *
 * Re-exports all client functionality for convenient importing.
 */

// Resolution
export { resolveApiBase, resolveWsBase } from './resolve.js'
export { resolveRouterBasename } from './router-basename.js'

// URL building
export { buildApiUrl, buildWsUrl } from './url.js'

// Proxy detection
export { isProxyContext, getProxyInfo, getProxyIndex } from './detect.js'

// Runtime configuration
export {
  fetchRuntimeConfig,
  getInjectedConfig,
  getRuntimeConfigValue,
  resolveWithConfig,
  createConfigCache,
} from './config.js'

// Connect-RPC transport
export { createScenarioConnectTransport } from './connect.js'
export type { ScenarioConnectTransportOptions } from './connect.js'

// Stale-chunk recovery for code-split UIs
export {
  installChunkReloadGuard,
  isStaleChunkError,
  reloadForStaleChunk,
} from './chunk-reload.js'

// Framework-neutral live change watching
export { watchLiveChanges } from './live-changes.js'
export type { LiveChangesState, WatchLiveChangesOptions } from './live-changes.js'
export { createLiveQueryWatch } from './live-query-watch.js'
export type { LiveQueryWatchOptions } from './live-query-watch.js'

// Per-workspace localStorage outbox
export { createWorkspaceOutbox } from './workspace-outbox.js'
export type { WorkspaceOutbox, WorkspaceOutboxOptions } from './workspace-outbox.js'
