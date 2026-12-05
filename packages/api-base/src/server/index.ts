/**
 * Server-side utilities for @vrooli/api-base
 *
 * Import from '@vrooli/api-base/server' to access server-side functionality.
 *
 * @example
 * ```typescript
 * import { createScenarioServer } from '@vrooli/api-base/server'
 *
 * const app = createScenarioServer({
 *   uiPort: process.env.UI_PORT || 3000,
 *   apiPort: process.env.API_PORT || 8080,
 *   distDir: './dist',
 *   serviceName: 'my-scenario'
 * })
 *
 * app.listen(process.env.UI_PORT || 3000)
 * ```
 *
 * @module server
 */

// Metadata injection
export {
  buildProxyMetadata,
  injectProxyMetadata,
  injectScenarioConfig,
  injectBaseTag,
} from './inject.js'

// Proxy middleware
export {
  proxyToApi,
  createProxyMiddleware,
  proxyWebSocketUpgrade,
} from './proxy.js'

// Browser origin policy
export {
  BROWSER_CONTEXT_HEADERS,
  SAME_ORIGIN_POLICY,
  canonicalOrigin,
  createOriginPolicy,
  isCorsResponseHeader,
  normalizeAllowedOrigins,
  refuseUpgrade,
  withoutBrowserContext,
} from './origin-policy.js'
export type {
  OriginDecision,
  OriginPolicy,
  OriginPolicyRequest,
  OriginVerdict,
} from './origin-policy.js'

// Config endpoint
export {
  buildScenarioConfig,
  createConfigEndpoint,
  createDynamicConfigEndpoint,
} from './config.js'

// Health endpoint
export {
  createHealthEndpoint,
  createSimpleHealthEndpoint,
} from './health.js'

// Full server template
export {
  createScenarioServer,
  startScenarioServer,
  attachWsUpgradeHandler,
} from './template.js'

export {
  assertLifecycleManagedUI,
} from './lifecycle.js'

// Built-in app notifications (/vrooli-notify)
export {
  APP_NOTIFICATIONS_PREFIX,
  APP_SCENARIO_HEADER,
  appDeliveryDeclared,
  createAppNotificationsRouter,
  resolveAppNotifications,
} from './app-notifications.js'
export { APP_NOTIFICATIONS_WORKER_SOURCE } from './app-notifications-worker.js'

// Host scenario helpers
export {
  createScenarioProxyHost,
  ProxyMetadataUnavailableError,
} from './host.js'

export { createLocalPortProxy } from './local-port-proxy.js'
export type { LocalPortProxyController } from './local-port-proxy.js'

// Embedded scenario proxy
export {
  createEmbeddedProxyRouter,
  createPortResolver,
  resolveExternalUrl,
} from './embedded.js'

// Performance instrumentation
export {
  RequestTimer,
  ProxyMetrics,
  NOOP_TIMER,
  PHASE,
} from './perf.js'

// Local experience telemetry (agent injection, ingest, status, analysis)
export {
  createExperienceTelemetryRouter,
  injectExperienceTelemetry,
  installExperienceTelemetry,
  looksAutomated,
  resolveExperienceTelemetry,
  shouldInstrumentRequest,
  analyzeExperience,
  buildSessions,
  readSessions,
  renderFrictionMarkdown,
  computeReportDigest,
  createObservedEvidence,
  createPacketObservedBlock,
  deriveAdvisoryFindings,
  deriveCorrectionCandidates,
  validateReport,
  experienceDataDir,
  experienceScenarioName,
} from '../experience/index.js'

// Re-export types that are useful for server code
export type {
  ProxyInfo,
  ProxyMetadataOptions,
  ScenarioConfig,
  PortEntry,
  ProxyOptions,
  WebSocketProxyOptions,
  OriginPolicyOptions,
  ConfigEndpointOptions,
  HealthOptions,
  HealthCheckResult,
  ServerTemplateOptions,
  ScenarioProxyHostOptions,
  ScenarioProxyHostController,
  ScenarioProxyAppMetadata,
  HostEndpointDefinition,
  EmbeddedProxyOptions,
  LocalPortProxyOptions,
} from '../shared/types.js'
