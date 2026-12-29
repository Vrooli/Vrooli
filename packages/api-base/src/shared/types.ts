/**
 * Type definitions for @vrooli/api-base
 *
 * This module contains all shared TypeScript interfaces and types used across
 * client and server implementations.
 */

import type { Agent } from 'node:http'
import type { OriginPolicy } from '../server/origin-policy.js'
import type { ExperienceTelemetryOptions } from '../experience/types.js'

/**
 * Browser-like window environment
 *
 * Allows testing and usage in different JavaScript environments by providing
 * a minimal interface compatible with browser window objects.
 */
export interface WindowLike {
  /** Browser location object */
  location?: {
    hostname?: string
    origin?: string
    pathname?: string
    protocol?: string
    port?: string
    host?: string
  }
  /** Allow any additional properties for proxy globals and other extensions */
  [key: string]: unknown
}

/**
 * Port entry in proxy metadata
 *
 * Represents a single port/endpoint that can be proxied, with metadata
 * about how to route requests to it.
 */
export interface PortEntry {
  /** Application/scenario identifier */
  appId?: string
  /** Port number */
  port: number
  /** Human-readable label (e.g., "UI", "API", "WebSocket") */
  label: string | null
  /** Normalized lowercase label */
  normalizedLabel: string | null
  /** URL-safe slug derived from label */
  slug: string
  /** Source where this port was discovered (e.g., "port_mappings", "environment") */
  source: string
  /** Priority for selecting default/primary port (higher = more priority) */
  priority?: number
  /** Port kind/type if specified */
  kind?: string | null
  /** Whether this is the primary/default port */
  isPrimary: boolean
  /** Proxy path for this port (e.g., "/apps/scenario/proxy") */
  path: string | null
  /** Additional aliases for this port */
  aliases: string[]
  /** Asset namespace path for this port */
  assetNamespace?: string
}

/**
 * Proxy metadata injected by host scenarios
 *
 * This object is injected into the global scope (e.g., window.__VROOLI_PROXY_INFO__)
 * by parent/host scenarios when embedding child scenarios in iframes. It provides
 * routing information so the child can construct correct API URLs.
 */
export interface ProxyInfo {
  /** Scenario hosting the proxy (e.g., "app-monitor", "my-dashboard") */
  hostScenario?: string
  /** Target scenario being proxied (e.g., "scenario-auditor") */
  targetScenario?: string
  /** Application/scenario ID */
  appId?: string
  /** Timestamp when metadata was generated */
  generatedAt: number
  /** Hostnames that should be proxied (typically loopback addresses) */
  hosts: string[]
  /** Primary/default port entry */
  primary: PortEntry
  /** All available ports */
  ports: PortEntry[]
  /** Base path for proxy (e.g., "/apps/scenario-name/proxy") */
  basePath?: string
  /** Host-owned endpoints that should bypass proxy rewriting */
  hostEndpoints?: HostEndpointDefinition[]
}

/**
 * Host endpoint definition for bypass rules
 */
export interface HostEndpointDefinition {
  /** Path pattern beginning with / */
  path: string
  /** Optional HTTP method */
  method?: string
}

/**
 * Indexed proxy information for fast lookups
 *
 * Built from ProxyInfo, optimized for runtime resolution by port/alias.
 */
export interface ProxyIndex {
  /** Application/scenario ID */
  appId?: string
  /** Timestamp when index was generated */
  generatedAt: number
  /** Map of port aliases to port entries */
  aliasMap: Map<string, PortEntry>
  /** Primary/default port entry */
  primary: PortEntry
  /** Set of hostnames that should be proxied */
  hosts: Set<string>
}

/**
 * Runtime scenario configuration
 *
 * Provided by the scenario's server at runtime (e.g., via /config endpoint).
 * Contains actual URLs and ports for the running scenario.
 */
export interface ScenarioConfig {
  /** Full API URL (e.g., "http://localhost:8080/api/v1") */
  apiUrl: string
  /** Full WebSocket URL (e.g., "ws://localhost:8080/ws") */
  wsUrl: string
  /** API port as string */
  apiPort: string
  /** WebSocket port as string */
  wsPort?: string
  /** UI port as string */
  uiPort: string
  /** Optional: Version info */
  version?: string
  /** Optional: Service name */
  service?: string
  /** Allow additional custom config fields */
  [key: string]: unknown
}

/**
 * Options for resolving API base URL
 */
export interface ResolveOptions {
  /**
   * Explicit URL to use (bypasses all detection)
   * @example "https://example.com/api/v1"
   */
  explicitUrl?: string | null

  /**
   * Default port to use for localhost fallback
   * @default "15000"
   */
  defaultPort?: string

  /**
   * API path suffix to append
   * @default "/api/v1"
   */
  apiSuffix?: string

  /**
   * Whether to append the API suffix
   * @default false
   */
  appendSuffix?: boolean

  /**
   * Custom window object (for testing or non-browser environments)
   */
  windowObject?: WindowLike

  /**
   * Custom global variable names to check for proxy info
   * @default ["__VROOLI_PROXY_INFO__", "__VROOLI_PROXY_INDEX__", "__APP_MONITOR_PROXY_INFO__", "__APP_MONITOR_PROXY_INDEX__"]
   */
  proxyGlobalNames?: string[]

  /**
   * Endpoint to fetch runtime config from
   * @default "./config"
   */
  configEndpoint?: string

  /**
   * Global variable name for injected config
   * @default "__VROOLI_CONFIG__"
   */
  configGlobalName?: string
}

/**
 * Options for building API URLs
 */
export interface BuildUrlOptions extends ResolveOptions {
  /**
   * Pre-resolved base URL (skips resolution if provided)
   */
  baseUrl?: string
}

/**
 * Options for proxy metadata injection
 */
export interface ProxyMetadataOptions {
  /** Application/scenario ID */
  appId: string
  /** Host scenario name */
  hostScenario?: string
  /** Target scenario name */
  targetScenario?: string
  /** Port entries to include */
  ports: PortEntry[]
  /** Primary port entry */
  primaryPort: PortEntry
  /** Loopback hostnames to proxy */
  loopbackHosts?: string[]
  /** Host-owned endpoints for patching */
  hostEndpoints?: HostEndpointDefinition[]
}

/**
 * Options for creating proxy middleware
 */
export interface ProxyOptions {
  /** Target API port */
  apiPort: number | string
  /** Target API host */
  apiHost?: string
  /** Request timeout in milliseconds */
  timeout?: number
  /** Additional headers to add/override (can be static or a function that receives the request) */
  headers?: Record<string, string> | ((req: any) => Record<string, string>)
  /** Log successful proxy requests. Failures are always logged. */
  verbose?: boolean
  /** Whether to reuse HTTP connections (defaults to true) */
  keepAlive?: boolean
  /** Custom HTTP agent to use for proxying */
  agent?: Agent
  /**
   * Set when the upstream is a different browser origin than the server the
   * browser called: another scenario's UI or a loopback service. The relay
   * has applied its own origin policy, so the browser's Origin, Referer and
   * Fetch Metadata headers are dropped instead of being judged by the
   * upstream as if the relay's origin were its own. Defaults to false (the
   * scenario's own API, which may apply its own Fetch Metadata checks).
   */
  crossOriginRelay?: boolean
}

/** Options for proxying a WebSocket upgrade. */
export interface WebSocketProxyOptions extends ProxyOptions {
  /**
   * Origin policy applied to the browser handshake before the upstream is
   * contacted. Express middleware never sees upgrades, so the WebSocket proxy
   * enforces the policy itself. Defaults to same-origin only.
   */
  originPolicy?: OriginPolicy
}

/**
 * Browser origin policy for a scenario UI server (server/origin-policy.ts).
 * With no options, only same-origin pages and non-browser callers are served.
 */
export interface OriginPolicyOptions {
  /**
   * Exact origins (`scheme://host[:port]`) that may call the server
   * cross-origin with credentials, e.g. `chrome-extension://<id>`. Wildcards,
   * `*`, `null`, paths and comma-joined strings are refused at startup.
   */
  allowedOrigins?: readonly string[]
  /**
   * Paths whose GET/HEAD responses any origin may load and read without
   * credentials (`Access-Control-Allow-Origin: *`). Strings are path prefixes
   * (`"/preview/runtime/"`); regular expressions are tested against the path.
   * Use only for content that is the same for every caller, or for capability
   * URLs whose unguessable path is the authorization, such as resources
   * imported by opaque-origin sandbox frames.
   */
  publicPaths?: ReadonlyArray<string | RegExp>
}

export interface LifecycleGuardConfig {
  /** Skip lifecycle guard checks. Intended for tests only. */
  disableLifecycleGuard?: boolean
}

/**
 * Raw app metadata returned by host API for proxying
 */
export interface ScenarioProxyAppMetadata {
  /** Application identifier */
  id?: string
  /** Alternate application identifier */
  appId?: string
  /** Scenario name */
  scenario?: string
  /** Scenario name (snake_case) */
  scenario_name?: string
  /** Scenario name (camelCase) */
  scenarioName?: string
  /** Human readable name */
  name?: string
  /** Port mappings */
  port_mappings?: Record<string, unknown>
  /** Alternate port mappings */
  portMappings?: Record<string, unknown>
  /** Additional configuration */
  config?: Record<string, unknown>
  /** Allow arbitrary fields */
  [key: string]: unknown
}

/**
 * Options for configuring scenario proxy hosts (e.g., app-monitor)
 */
export interface ScenarioProxyHostOptions {
  /** Host scenario identifier */
  hostScenario: string
  /** Function that returns app metadata used to build proxy context */
  fetchAppMetadata: (appId: string) => Promise<ScenarioProxyAppMetadata | null | undefined>
  /** Base path prefix for hosted apps */
  appsPathPrefix?: string
  /** Segment used for proxy routes (default: "proxy") */
  proxyPathSegment?: string
  /** Segment used for explicit port routes (default: "ports") */
  portsPathSegment?: string
  /** Loopback hosts allowed for proxy metadata */
  loopbackHosts?: string[]
  /** Cache TTL for metadata lookups */
  cacheTtlMs?: number
  /** Maximum additional age for a cached target when metadata lookup fails transiently. Disabled by default. */
  metadataStaleIfErrorMs?: number
  /** Minimum interval between metadata retries while a stale target is being used. Defaults to 1000 ms. */
  metadataFailureRetryIntervalMs?: number
  /** Upstream host that runs the scenarios (default: 127.0.0.1) */
  upstreamHost?: string
  /** Timeout for upstream requests */
  timeoutMs?: number
  /** Enable verbose logging */
  verbose?: boolean
  /** Whether to patch fetch/XMLHttpRequest in injected metadata */
  patchFetch?: boolean
  /** Custom data attribute for injected base tag */
  childBaseTagAttribute?: string
  /** Header name set on proxied HTML responses */
  proxiedAppHeader?: string
  /** Host-owned endpoints that should never be rewritten */
  hostEndpoints?: HostEndpointDefinition[]
  /** Whether to reuse upstream HTTP connections (defaults to true) */
  proxyKeepAlive?: boolean
  /** Custom HTTP agent for upstream requests */
  proxyAgent?: Agent
  /** Cache proxied HTML responses for faster reloads (default: true) */
  cacheProxyHtml?: boolean
  /** TTL for cached HTML responses in milliseconds (defaults to metadata cache TTL) */
  proxyHtmlCacheTtlMs?: number
  /** Maximum number of cached HTML entries retained at once */
  proxyHtmlCacheMaxEntries?: number
  /** Interval between background health checks for upstream ports in ms (default: 5000) */
  healthCheckIntervalMs?: number
  /** Timeout for each background TCP health probe in ms (default: 500) */
  healthCheckTimeoutMs?: number
  /** Emit Server-Timing header on proxied responses (default: true) */
  enableServerTiming?: boolean
  /** Collect aggregate latency/cache metrics at /__perf (default: false) */
  enableMetrics?: boolean
  /** Ring-buffer size for percentile samples when metrics are enabled (default: 1000) */
  metricsSampleSize?: number
  /** HTML fingerprint string to detect recursive self-proxy (e.g., 'data-app-monitor-self') */
  hostHtmlFingerprint?: string
}

/**
 * Controller returned by createScenarioProxyHost
 */
export interface ScenarioProxyHostController {
  /** Express router that registers proxy routes */
  router: any
  /** Handles WebSocket upgrade events. Returns true if handled. */
  handleUpgrade: (req: any, socket: any, head: any) => Promise<boolean>
  /** Invalidate cache for single app or all apps */
  invalidate: (appId?: string) => void
  /** Clear entire cache */
  clearCache: () => void
  /** Return aggregate metrics snapshot, or null when metrics are disabled */
  getMetrics: () => object | null
  /** Reset aggregate metrics counters */
  resetMetrics: () => void
  /** Stop background health checks and release resources */
  destroy: () => void
}

/**
 * Options for config endpoint
 */
export interface ConfigEndpointOptions {
  /** API port */
  apiPort: number | string
  /** API host */
  apiHost?: string
  /** WebSocket port (defaults to API port) */
  wsPort?: number | string
  /** WebSocket host (defaults to API host) */
  wsHost?: string
  /** UI port */
  uiPort: number | string
  /** Service version */
  version?: string
  /** Service name */
  serviceName?: string
  /** Additional config fields */
  additionalConfig?: Record<string, unknown>
  /** Custom config builder that overrides default behavior */
  configBuilder?: () => ScenarioConfig
  /** Add timestamp to response */
  includeTimestamp?: boolean
  /** Add cache control headers */
  cacheControl?: boolean | string
}

/**
 * Options for health endpoint
 */
export interface HealthOptions {
  /** Service name */
  serviceName: string
  /** Service version */
  version?: string
  /** Authored build identity reported by the managed process */
  buildIdentity?: string
  /** Runtime release selected by the lifecycle supervisor */
  runtimeReleaseId?: string
  /** Operation that selected the runtime release */
  runtimeReleaseOperationId?: string
  /** Lifecycle start operation currently served by this process */
  startOperationId?: string
  /** API port for connectivity check */
  apiPort?: number | string
  /** API host for connectivity check */
  apiHost?: string
  /** Health check timeout in milliseconds */
  timeout?: number
  /** Additional health check function */
  customHealthCheck?: () => Promise<Record<string, unknown>>
}

/**
 * Options for the built-in embedded scenario proxy.
 * When `true`, uses defaults. When an object, allows fine-tuning.
 */
/** Options for the built-in app notifications (see server/app-notifications.ts) */
export interface AppNotificationsOptions {
  /** Force on or off; by default the scenario's notifications.json decides */
  enabled?: boolean
  /** Scenario slug the hub sees; defaults to the server's serviceName */
  scenario?: string
  /** Path to .vrooli/notifications.json; defaults to ../.vrooli/notifications.json from the UI directory */
  manifestPath?: string
  /** Notification Hub API base URL; resolved through the lifecycle when omitted */
  hubBaseUrl?: string
  /** Timeout for Hub calls in ms (default 15000, capped at 60000) */
  timeoutMs?: number
}

export interface EmbeddedProxyOptions {
  /** Enable/disable the proxy (default: true when object provided) */
  enabled?: boolean
  /** Restrict to specific scenario names (default: allow all) */
  allowedScenarios?: string[]
  /** TTL for port resolution cache in ms (default: 30000) */
  cacheTtlMs?: number
  /** Timeout for upstream proxy requests in ms (default: 30000) */
  timeoutMs?: number
  /** Upstream host where scenarios run (default: '127.0.0.1') */
  upstreamHost?: string
}

/**
 * Options for creating scenario server
 */
export interface ServerTemplateOptions extends LifecycleGuardConfig {
  /** UI server port */
  uiPort: number | string
  /** UI bind address for startScenarioServer. Defaults to all IPv4 interfaces. */
  listenHost?: string
  /** API server port */
  apiPort: number | string
  /** API server host */
  apiHost?: string
  /** WebSocket port (defaults to API port) */
  wsPort?: number | string
  /** WebSocket host (defaults to API host) */
  wsHost?: string
  /** Directory containing built UI files */
  distDir?: string
  /** Service name */
  serviceName?: string
  /** Service version */
  version?: string
  /**
   * Exact browser origins that may call this server cross-origin, with
   * credentials. Same-origin access, including through the tunnel and Web
   * Console's `/_local` proxy, needs no entry. See OriginPolicyOptions.
   */
  allowedOrigins?: OriginPolicyOptions['allowedOrigins']
  /** Paths any origin may read without credentials. See OriginPolicyOptions. */
  publicPaths?: OriginPolicyOptions['publicPaths']
  /**
   * Scenarios (by name) or exact origins whose pages may show this one in a
   * frame. Its own pages and Portal, which opens every scenario, need no entry.
   */
  framedBy?: readonly string[]
  /**
   * Removed. Wildcard CORS let any page the operator visited read and change
   * scenario data. createScenarioServer refuses this option; use
   * `allowedOrigins` for exact origins, or nothing for same-origin access.
   */
  corsOrigins?: never
  /** Enable/disable logging */
  verbose?: boolean
  /** Custom config builder */
  configBuilder?: (env: Record<string, string | undefined>) => ScenarioConfig
  /** Custom route setup */
  setupRoutes?: (app: any) => void
  /** Register ingress middleware before API and Connect proxies. */
  setupBeforeProxy?: (app: any) => void
  /** Inject proxy metadata into HTML */
  proxyMetadata?: ProxyInfo
  /** Inject scenario config into HTML */
  scenarioConfig?: ScenarioConfig
  /**
   * Match filter for WebSocket upgrades (e.g. '/ws'). Upgrades whose URL starts
   * with one of the configured prefixes are proxied to the API; all others are refused. Setting it
   * installs the upgrade handler on whichever http.Server serves the app, so it
   * works with both `startScenarioServer` and `createScenarioServer` + `listen`.
   *
   * This selects requests. It does not rewrite them — see `wsPathTransform`.
   */
  wsPathPrefix?: string | readonly string[]
  /**
   * Optional remap of the upstream WebSocket path. Receives the incoming URL
   * (path plus query) and returns the path to request from the API.
   *
   * Defaults to preserving the path unchanged, which is what a prefix the API
   * also serves requires. Supply this only to mount the socket at a different
   * upstream path, e.g. `(url) => url.replace(/^\/ws/, '/api/v1')`.
   */
  wsPathTransform?: (path: string) => string
  /** Additional headers to inject into proxied requests */
  proxyHeaders?: Record<string, string> | ((req: any) => Record<string, string>)
  /** Override default 15s API proxy timeout (in milliseconds) */
  proxyTimeoutMs?: number
  /** Enable/disable keep-alive between UI and API (defaults to true) */
  proxyKeepAlive?: boolean
  /** Custom HTTP agent for UI->API proxying */
  proxyAgent?: Agent
  /** Body parser to apply AFTER the /api proxy. Pass false to disable or provide a custom configurator */
  bodyParser?: 'json' | false | ((app: any) => void)
  /** Cache dist/index.html between requests (auto-invalidates when the file changes) */
  cacheIndexHtml?: boolean
  /** Enable built-in embedded scenario proxy at /embedded. Pass true for defaults or an options object */
  embeddedProxy?: EmbeddedProxyOptions | boolean
  /**
   * Opt-in same-origin proxy for arbitrary HTTP services on this host's
   * loopback interface. Destinations are selected only by a validated port;
   * UI/API/WebSocket listener ports are excluded automatically.
   */
  localPortProxy?: LocalPortProxyOptions | boolean
  /**
   * Built-in app notifications at /vrooli-notify (shared push worker plus a
   * route to Notification Hub). On by default when the scenario's
   * .vrooli/notifications.json sets "appDelivery": true; pass false to turn
   * it off or an options object to override.
   */
  appNotifications?: AppNotificationsOptions | boolean
  /**
   * Local-only interaction telemetry (see docs/guides/experience-telemetry.md).
   * Defaults to on for loopback requests outside tests/CI; pass false to turn
   * it off, or an options object to tune retention and sampling.
   */
  experienceTelemetry?: ExperienceTelemetryOptions | boolean
}

/** Options for the opt-in arbitrary loopback-port proxy. */
export interface LocalPortProxyOptions {
  /** URL path prefix (default: /_local). */
  pathPrefix?: string
  /** Ports owned by the proxy host that must never be proxied. */
  excludedPorts?: Array<number | string>
  /** Upstream request timeout in milliseconds (default: 30000). */
  timeoutMs?: number
  /** Enable proxy diagnostics (default: false). */
  verbose?: boolean
}

/**
 * Result of a health check
 */
export interface HealthCheckResult {
  /** Overall health status */
  status: 'healthy' | 'degraded' | 'unhealthy'
  /** Service identifier */
  service: string
  /** Timestamp of check */
  timestamp: string
  /** Service version */
  version?: string
  /** Authored build identity reported by the managed process */
  build_identity?: string
  /** Runtime release selected by the lifecycle supervisor */
  runtime_release_id?: string
  /** Operation that selected the runtime release */
  runtime_release_operation_id?: string
  /** Lifecycle start operation currently served by this process */
  start_operation_id?: string
  /** Whether service is ready to accept traffic */
  readiness: boolean
  /** API connectivity status */
  api_connectivity?: {
    connected: boolean
    api_url: string | null
    last_check: string
    error: {
      code: string
      message: string
      category: string
      retryable: boolean
    } | null
    latency_ms: number | null
    upstream?: unknown
  }
  /** Additional health details */
  [key: string]: unknown
}
