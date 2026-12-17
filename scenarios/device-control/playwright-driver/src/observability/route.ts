/**
 * Observability Route Handler
 *
 * Provides the unified health, monitoring, metrics, and session endpoints.
 *
 * ## Endpoints
 *
 * - `GET /observability` - Get observability data
 * - `POST /observability/refresh` - Force cache refresh
 */

import type { IncomingMessage, ServerResponse } from 'http';
import type { SessionManager } from '../session';
import type { SessionCleanup } from '../session/cleanup';
import type { Config } from '../config';
import { getObservabilityConfigSummary } from '../config';
import { sendJson } from '../middleware';
import { logger, scopedLog, LogContext, metrics } from '../utils';
import { createObservabilityCollector, getObservabilityCache } from './index';
import type {
  ObservabilityDepth,
  ObservabilityDependencies,
  CleanupStatus,
  RecordingStats,
} from './types';
import { recordedActionName } from '../recording/action-types';
import { createInjectionStats, createDeliveryStats } from '../recording/io/stats';
import { RECORDING_VERSION } from '../recording/capture/init-script-generator';

// =============================================================================
// Types
// =============================================================================

/** Dependencies for the observability route */
export interface ObservabilityRouteDependencies {
  sessionManager: SessionManager;
  sessionCleanup: SessionCleanup;
  config: Config;
}

// =============================================================================
// Helper Functions
// =============================================================================

/**
 * Aggregate recording stats from all sessions.
 * Combines injection stats and delivery stats from all active recording initializers.
 */
export function aggregateRecordingStats(
  sessionManager: SessionManager
): RecordingStats | undefined {
  const injections = createInjectionStats();
  const events = createDeliveryStats();
  let totalMs = 0;
  let hasHandler = false;
  let found = false;
  for (const id of sessionManager.getAllSessionIds()) {
    let session;
    try {
      session = sessionManager.peekSession(id);
    } catch {
      // The session may close between enumeration and lookup.
      continue;
    }
    const source = session.pipelineManager?.snapshot();
    if (!source) continue;
    found = true;
    hasHandler ||= source.hasHandler;

    const injection = source.injection;
    injections.attempted += injection.attempted;
    injections.successful += injection.successful;
    injections.failed += injection.failed;
    totalMs += injection.avgInjectionTimeMs * injection.attempted;
    if (injection.lastInjectionAt && injection.lastInjectionAt > (injections.lastInjectionAt ?? '')) {
      injections.lastInjectionAt = injection.lastInjectionAt;
    }

    const delivery = source.delivery;
    events.eventsReceived += delivery.eventsReceived;
    events.eventsProcessed += delivery.eventsProcessed;
    events.eventsDroppedNoHandler += delivery.eventsDroppedNoHandler;
    events.eventsWithErrors += delivery.eventsWithErrors;
    if (delivery.lastEventAt && delivery.lastEventAt > (events.lastEventAt ?? '')) {
      events.lastEventAt = delivery.lastEventAt;
      events.lastEventType = recordedActionName(delivery.lastEventType);
    }
  }
  if (!found) return undefined;
  if (injections.attempted) injections.avgInjectionTimeMs = totalMs / injections.attempted;
  return {
    script_version: RECORDING_VERSION,
    injection_stats: injections,
    delivery_stats: events,
    has_event_handler: hasHandler,
  };
}

/**
 * Parse query string from URL.
 */
function parseQueryString(url: string): URLSearchParams {
  const queryIndex = url.indexOf('?');
  if (queryIndex === -1) return new URLSearchParams();
  return new URLSearchParams(url.slice(queryIndex + 1));
}

/**
 * Validate depth parameter.
 */
function parseDepth(value: string | null): ObservabilityDepth {
  if (value === 'quick' || value === 'standard' || value === 'deep') {
    return value;
  }
  return 'quick'; // default
}

/**
 * Create cleanup status from session cleanup.
 */
function createCleanupStatus(
  sessionCleanup: SessionCleanup,
  config: Config
): CleanupStatus {
  return {
    is_running: sessionCleanup.isRunningCleanup(),
    last_run_at: sessionCleanup.getLastRunAt() ?? undefined,
    interval_ms: config.session.cleanupIntervalMs,
  };
}

// =============================================================================
// Route Handlers
// =============================================================================

/**
 * GET /observability
 *
 * Main observability endpoint. Returns health, monitoring, and diagnostic data.
 *
 * Query parameters:
 * - depth: 'quick' (default) | 'standard' | 'deep'
 * - no_cache: 'true' to bypass cache
 */
export function handleObservability(
  req: IncomingMessage,
  res: ServerResponse,
  deps: ObservabilityRouteDependencies
): void {
  const { sessionManager, sessionCleanup, config } = deps;

  // Parse query parameters
  const query = parseQueryString(req.url || '');
  const depth = parseDepth(query.get('depth'));
  const noCache = query.get('no_cache') === 'true';

  // Check cache first (unless bypassed)
  const cache = getObservabilityCache();
  if (!noCache) {
    const cached = cache.get(depth);
    if (cached) {
      logger.debug(scopedLog(LogContext.HEALTH, 'serving cached observability'), {
        depth,
        cachedAt: cached.cached_at,
      });
      sendJson(res, cached.status === 'error' ? 503 : 200, cached);
      return;
    }
  }

  // Create collector with dependencies
  const collectorDeps: ObservabilityDependencies = {
    getSessionSummary: () => sessionManager.getSessionSummary(),
    getBrowserStatus: () => sessionManager.getBrowserStatus(),
    getCleanupStatus: () => createCleanupStatus(sessionCleanup, config),
    getMetricsConfig: () => ({
      enabled: config.metrics.enabled,
      port: config.metrics.port,
    }),
    getRecordingStats: () => aggregateRecordingStats(sessionManager),
    getConfigSummary: () => getObservabilityConfigSummary(),
  };

  const collector = createObservabilityCollector(collectorDeps);

  // Collect data
  const response = collector.collect(depth);

  // Cache the result
  cache.set(depth, response);

  // Send response
  const httpStatus = response.status === 'error' ? 503 : 200;
  sendJson(res, httpStatus, response);
}

/**
 * POST /observability/refresh
 *
 * Force cache refresh. Returns { refreshed: true, timestamp: string }.
 */
export function handleObservabilityRefresh(
  _req: IncomingMessage,
  res: ServerResponse
): void {
  const cache = getObservabilityCache();
  cache.invalidateAll();

  logger.info(scopedLog(LogContext.HEALTH, 'observability cache refreshed'));

  sendJson(res, 200, {
    refreshed: true,
    timestamp: new Date().toISOString(),
  });
}

/** Operator capacity view. Project at the driver boundary so neither
 * recovery secrets nor user-specific activity leave the private channel. */
export function handleOccupancy(res: ServerResponse, manager: SessionManager): void {
  const sessions = manager.getSessionList().map((session) => ({
    phase: session.phase,
    created_at: session.created_at,
    last_used_at: session.last_used_at,
    idle_time_ms: session.idle_time_ms,
    is_idle: session.is_idle,
    is_recording: session.is_recording,
    instruction_count: session.instruction_count,
    page_count: session.page_count,
  }));
  sendJson(res, 200, { sessions, summary: manager.getSessionSummary(), timestamp: new Date().toISOString() });
}

// Lease recovery has a separate authority and never backs the operator view.
export function handleSessionList(
  req: IncomingMessage,
  res: ServerResponse,
  deps: ObservabilityRouteDependencies
): void {
  const secret = deps.config.server.adminSecret;
  const address = req.socket?.remoteAddress ?? '';
  const loopback = address === '127.0.0.1' || address === '::1' || address === '::ffff:127.0.0.1';
  if (!loopback || !secret || req.headers['x-playwright-admin-secret'] !== secret) {
    sendJson(res, 403, { error: 'administrative session inventory is not authorized' });
    return;
  }
  try {
    const sessions = deps.sessionManager.getSessionList();
    const summary = deps.sessionManager.getSessionSummary();

    sendJson(res, 200, {
      sessions,
      summary: {
        total: summary.total,
        active: summary.active,
        idle: summary.idle,
        active_recordings: summary.active_recordings,
        capacity: summary.capacity,
      },
      timestamp: new Date().toISOString(),
    });
  } catch {
    logger.error(scopedLog(LogContext.HEALTH, 'session list failed'));
    sendJson(res, 500, {
      error: 'Failed to get session list',
    });
  }
}

/**
 * GET /observability/metrics
 *
 * Get metrics in JSON format (as opposed to Prometheus text format).
 * Returns all registered metrics with their current values.
 */
export async function handleMetrics(
  _req: IncomingMessage,
  res: ServerResponse,
  deps: Pick<ObservabilityRouteDependencies, 'config'>
): Promise<void> {
  try {
    // Keep counter names, histogram families and escaped labels exactly
    // as registered. Text exposition belongs to the scrape endpoint alone.
    const families = await metrics.getRegistry().getMetricsAsJSON();
    const metricsJson = Object.fromEntries(
      families.map(({ name, type, help, values }) => [name, { type, help, values }]),
    );

    // Add summary stats
    const summary = {
      total_metrics: families.length,
      timestamp: new Date().toISOString(),
      config: {
        enabled: deps.config.metrics.enabled,
        port: deps.config.metrics.port,
      },
    };

    sendJson(res, 200, { summary, metrics: metricsJson });
  } catch {
    logger.error(scopedLog(LogContext.HEALTH, 'metrics fetch failed'));
    sendJson(res, 500, {
      error: 'Failed to fetch metrics',
    });
  }
}
