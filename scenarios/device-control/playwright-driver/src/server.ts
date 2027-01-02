import { admitsCommand, requireOwnerChannel } from './owner-channel';
import { handleAgentHarness } from './routes/agent-harness';
import * as protectedRoutes from './routes/protected-session';
import { isLoopbackRequest } from './routes/session-close';
import { isProtectedTransportPath, requestHasProtectedLease } from './session/protected-purpose';
import { handleWorkspaceScope } from './routes/workspace-scope';
import { createServer, type IncomingMessage, type ServerResponse } from 'http';
import { loadConfig, type Config } from './config';
import { SessionManager, SessionCleanup } from './session';
import { createHandlerRegistry } from './handlers/defaults';
import * as routes from './routes';
import * as observability from './observability';
import { recordingOwner } from './routes/record-mode/recording-ownership';
import { sendError, sendJson } from './middleware';
import { createLogger, setLogger, logger, metrics, createMetricsServer } from './utils';
import { SERVER_DRAIN_TIMEOUT_MS, SERVER_DRAIN_INTERVAL_MS } from './constants';
import { FaultController } from './fault-control';

function requireRouteParam(
  res: ServerResponse,
  params: Record<string, string>,
  key: string
): string | null {
  const value = params[key];
  if (!value) {
    sendJson(res, 400, {
      error: {
        code: 'MISSING_PARAM',
        message: `Missing route parameter: ${key}`,
      },
    });
    return null;
  }
  return value;
}

/**
 * Main Playwright Driver Server
 *
 * Entry point for the TypeScript-based Playwright driver
 */
async function main(): Promise<void> {
  // Load configuration
  requireOwnerChannel();
  const config = loadConfig();
  delete process.env.PLAYWRIGHT_DRIVER_ADMIN_SECRET;

  // Setup logger
  const appLogger = createLogger(config);
  setLogger(appLogger);

  logger.info('server: starting', {
    version: '2.0.0',
    port: config.server.port,
    host: config.server.host,
    logLevel: config.logging.level,
    metricsEnabled: config.metrics.enabled,
    configStatus: config.diagnostics.summary,
    configured: config.diagnostics.modified_options?.map(option => option.env_var),
  });

  // Create session manager
  const sessionManager = new SessionManager(config);
  const protectedManager = new SessionManager(config);
  const startup = new AbortController();

  // Start session cleanup task
  const cleanup = new SessionCleanup(sessionManager, config);
  cleanup.start();

  // Verify browser can launch (P0 hardening - catch Chromium issues early)
  const browserError = await sessionManager.verifyBrowserLaunch();
  if (browserError) {
    logger.error('server: browser verification failed - sessions will fail', {
      error: browserError,
      hint: 'Common causes: missing Chromium, sandbox issues, insufficient memory',
    });
    // Continue running - health endpoint will report error state
    // This allows operators to diagnose via /health without restart loops
  } else {
    // The ordinary session browser can use a different audio strategy from
    // the verification browser. Prepare it while the server begins listening.
    void sessionManager.warmDefaultSessionBrowser(startup.signal).catch((error: unknown) => {
      logger.warn('browser: default session warmup failed', {
        error: error instanceof Error ? error.message : String(error),
      });
    });
  }

  // Create metrics server if enabled
  let metricsServer: ReturnType<typeof createServer> | null = null;
  if (config.metrics.enabled) {
    try {
      metricsServer = await createMetricsServer(config.metrics.port, config.server.host);
    } catch (error) {
      logger.warn('server: metrics server failed to start, continuing without metrics', {
        error: error instanceof Error ? error.message : String(error),
        port: config.metrics.port,
      });
      // Continue without metrics - this is non-fatal
    }
  }

  // Setup router with all routes
  const router = setupRoutes(
    sessionManager,
    cleanup,
    config,
    appLogger,
    new FaultController(),
    protectedManager
  );

  // Create main HTTP server
  const server = createServer((req: IncomingMessage, res: ServerResponse) => {
    if (!admitsCommand(req)) {
      res.writeHead(401, { 'Cache-Control': 'no-store' });
      res.end();
      return;
    }
    const pathname = new URL(req.url || '/', `http://localhost`).pathname;
    const method = req.method || 'GET';

    logger.debug('request: received', {
      method,
      path: pathname,
    });

    void router.handle(req, res).catch((error) => {
      logger.error('request: handler error', {
        method,
        path: pathname,
        error: error instanceof Error ? error.message : String(error),
      });
      sendError(res, error as Error, pathname);
    });
  });

  // Set server timeout (default Node.js timeout is 2 minutes, we need more for long-running playwright operations)
  server.timeout = config.server.requestTimeout;
  server.keepAliveTimeout = config.server.requestTimeout + 5000; // Slightly longer than request timeout
  server.headersTimeout = config.server.requestTimeout + 10000; // Slightly longer than keepAlive

  // Start listening
  server.listen(config.server.port, config.server.host, () => {
    logger.info('server: listening', {
      port: config.server.port,
      host: config.server.host,
      url: `http://${config.server.host}:${config.server.port}`,
      requestTimeout: config.server.requestTimeout,
    });

    // Emit explicit "ready" signal for operators/orchestrators
    // This is the key signal that the driver is operational and accepting traffic
    logger.info('server: ready', {
      status: browserError ? 'degraded' : 'ok',
      healthEndpoint: `http://${config.server.host}:${config.server.port}/health`,
      metricsEndpoint: config.metrics.enabled
        ? `http://${config.server.host}:${config.metrics.port}/metrics`
        : 'disabled',
      browserVerified: !browserError,
    });
  });

  // Track active requests for graceful shutdown
  let activeRequests = 0;
  let isShuttingDown = false;

  // Wrap request handler to track active requests
  const originalEmit = server.emit.bind(server);
  server.emit = function (event: string, ...args: unknown[]) {
    if (event === 'request') {
      activeRequests++;
      const res = args[1] as ServerResponse;
      res.on('finish', () => {
        activeRequests--;
      });
      res.on('close', () => {
        // Handle aborted requests
        if (!res.writableEnded) {
          activeRequests--;
        }
      });
    }
    return originalEmit(event, ...args);
  } as typeof server.emit;

  // Graceful shutdown with request draining.
  //
  // exitCode distinguishes an operator-requested stop from a fault. Exiting 0
  // on a fault makes the supervisor report "exited normally", which hid a
  // driver death mid-suite behind a clean-looking restart.
  const shutdown = async (signal: string, exitCode = 0): Promise<void> => {
    if (isShuttingDown) {
      logger.warn('server: shutdown already in progress, ignoring signal', { signal });
      return;
    }
    isShuttingDown = true;
    startup.abort();

    logger.info('server: shutdown initiated', { signal, activeRequests });

    // Stop accepting new connections immediately
    server.close(() => {
      logger.info('server: http closed (no longer accepting connections)');
    });

    // Stop cleanup task and wait for any in-flight cleanup to complete
    await cleanup.stop();

    // Close metrics server
    if (metricsServer) {
      metricsServer.close(() => {
        logger.info('server: metrics closed');
      });
    }

    // Close browser sessions before draining request handlers. A request may
    // be blocked on a browser effect (for example, a held navigation); waiting
    // for that request first leaves the external effect live during shutdown.
    // Closing the owned browser makes the effect uncertain immediately, and
    // the request then observes the normal aborted-session path.
    const closed = await Promise.allSettled([sessionManager.shutdown(), protectedManager.shutdown()]);
    if (closed.some(result => result.status === 'rejected')) {
      logger.error('server: session cleanup failed');
      exitCode = 1;
    }

    // Wait for in-flight requests to settle (with timeout)
    // Timeouts from constants.ts
    const drainStart = Date.now();

    while (activeRequests > 0 && Date.now() - drainStart < SERVER_DRAIN_TIMEOUT_MS) {
      logger.debug('server: draining active requests', {
        remaining: activeRequests,
        elapsedMs: Date.now() - drainStart,
      });
      await new Promise((resolve) => setTimeout(resolve, SERVER_DRAIN_INTERVAL_MS));
    }

    if (activeRequests > 0) {
      logger.warn('server: drain timeout, proceeding with shutdown', {
        remainingRequests: activeRequests,
        drainTimeoutMs: SERVER_DRAIN_TIMEOUT_MS,
      });
    } else {
      logger.info('server: all requests drained');
    }

    logger.info('server: shutdown complete', { exitCode });
    process.exit(exitCode);
  };

  if (process.env.DEVICE_CONTROL_OWNER_PIPE === '1') {
    process.stdin.once('end', () => void shutdown('owner closed'));
    process.stdin.once('error', () => void shutdown('owner disconnected', 1));
    process.stdin.resume();
  }
  if (process.platform === 'win32') process.on('SIGBREAK', () => void shutdown('SIGBREAK'));
  process.on('SIGTERM', () => {
    void shutdown('SIGTERM');
  });
  process.on('SIGINT', () => {
    void shutdown('SIGINT');
  });

  // An uncaught exception can leave module state inconsistent, so the process
  // still goes down — but with a non-zero code so the supervisor and its logs
  // name it a fault rather than a normal exit.
  process.on('uncaughtException', (error) => {
    logger.error('server: uncaught exception', {
      error: error.message,
      stack: error.stack,
    });
    void shutdown('uncaughtException', 1);
  });

  // A stray rejection is a bug on one code path, not a reason to destroy every
  // live browser session. Tearing the driver down here turned a single orphaned
  // page.screenshot promise into a suite-wide outage: every in-flight execution
  // failed with connection-refused while the exit looked clean. Log it loudly,
  // keep serving, and let the failing path surface on its own terms.
  process.on('unhandledRejection', (reason) => {
    logger.error('server: unhandled rejection (continuing)', {
      reason: reason instanceof Error ? reason.message : String(reason),
      stack: reason instanceof Error ? reason.stack : undefined,
    });
  });
}

// =============================================================================
// Route & Handler Registration
// =============================================================================

/**
 * Setup all HTTP routes.
 *
 * Route organization:
 * - /health: Health check
 * - /session/*: Session lifecycle (start, run, reset, close)
 * - /session/:id/record/*: Record mode (start, stop, status, actions, validation)
 */
export function setupRoutes(
  sessionManager: SessionManager,
  sessionCleanup: SessionCleanup,
  config: Config,
  appLogger: typeof logger,
  faultController: FaultController,
  protectedManager: SessionManager
): routes.Router {
  const router = routes.createRouter();
  const registry = createHandlerRegistry();
  appLogger.info('server: handlers registered', {
    count: registry.getHandlerCount(),
    types: registry.getSupportedTypes(),
  });

  // Keep protected pages out of ordinary session lookup, monitoring and reuse.
  if (protectedManager === sessionManager)
    throw new Error('Protected sessions require an isolated manager');
  router.guard = (req, path): boolean => {
    if (isProtectedTransportPath(path)) return isLoopbackRequest(req);
    const id = /^\/session\/([^/]+)/.exec(path)?.[1];
    if (id && protectedManager.hasSession(id)) return false;
    return !requestHasProtectedLease(req, protectedManager);
  };
  router.post('/agent/harness', handleAgentHarness);
  router.post('/protected/session/start', (req, res) =>
    protectedRoutes.handleProtectedSessionStart(req, res, protectedManager, config)
  );
  router.post('/protected/session/:id/close', async (req, res, params) => {
    const id = requireRouteParam(res, params, 'id');
    if (id) await routes.handleSessionClose(req, res, id, protectedManager);
  });
  router.get('/protected/session/:id/observation', async (req, res, params) => {
    const id = requireRouteParam(res, params, 'id');
    if (id) await protectedRoutes.handleProtectedObservation(req, res, id, protectedManager);
  });
  for (const [operation, handler] of Object.entries({
    navigate: protectedRoutes.handleProtectedNavigate,
    fill: protectedRoutes.handleProtectedFill,
    clear: protectedRoutes.handleProtectedClear,
    submit: protectedRoutes.handleProtectedSubmit,
    confirm: protectedRoutes.handleProtectedConfirm,
    'count-records': protectedRoutes.handleProtectedCountRecords,
  })) {
    router.post('/protected/session/:id/' + operation, async (req, res, params) => {
      const id = requireRouteParam(res, params, 'id');
      if (id) await handler(req, res, id, protectedManager, config);
    });
  }

  // Health check
  router.get('/health', (req, res) => {
    routes.handleHealth(req, res, sessionManager);
    return Promise.resolve();
  });

  // Observability (unified health, monitoring, diagnostics)
  const observabilityDeps: observability.ObservabilityRouteDependencies = {
    sessionManager,
    sessionCleanup,
    config,
  };
  router.get('/observability', (req, res) => {
    observability.handleObservability(req, res, observabilityDeps);
    return Promise.resolve();
  });
  router.post('/observability/refresh', (req, res) => {
    observability.handleObservabilityRefresh(req, res);
    return Promise.resolve();
  });
  router.get('/observability/metrics', async (req, res) => {
    await observability.handleMetrics(req, res, observabilityDeps);
  });
  router.get('/observability/occupancy', (_req, res) => {
    observability.handleOccupancy(res, observabilityDeps.sessionManager);
    return Promise.resolve();
  });
  router.get('/observability/sessions', (req, res) => {
    observability.handleSessionList(req, res, observabilityDeps);
    return Promise.resolve();
  });
  router.post('/test-control/faults/arm', async (req, res) =>
    routes.handleFaultArm(req, res, config, faultController)
  );
  router.get('/test-control/faults', (req, res) => {
    routes.handleFaultSnapshot(req, res, config, faultController);
    return Promise.resolve();
  });
  router.post('/test-control/faults/disarm', async (req, res) =>
    routes.handleFaultDisarm(req, res, config, faultController)
  );

  router.get('/artifacts', async (req, res) => {
    await routes.handleArtifactDownload(req, res);
  });

  router.post('/ux-capture/public', async (req, res) => {
    await routes.handlePublicPageCapture(req, res, sessionManager, config);
  });
  router.post('/ux-capture/file', async (req, res) => {
    await routes.handleHTMLFileCapture(req, res, sessionManager, config);
  });
  router.post('/ux-capture/scenario', async (req, res) => {
    await routes.handleScenarioPageCapture(req, res, sessionManager, config);
  });

  // Session lifecycle
  router.post('/session/start', async (req, res) => {
    await routes.handleSessionStart(req, res, sessionManager, config, faultController);
  });
  router.post('/session/:id/workspace-scope', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (sessionId) await handleWorkspaceScope(req, res, sessionId, sessionManager, config);
  });
  router.post('/session/:id/run', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return;
    }
    await routes.handleSessionRun(
      req,
      res,
      sessionId,
      sessionManager,
      registry,
      config,
      appLogger,
      metrics
    );
  });
  router.get('/session/:id/status', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) return;
    const query = Object.fromEntries(new URL(req.url ?? '', 'http://driver').searchParams);
    const owner = recordingOwner(query, sessionId, sessionManager);
    const { readTransfers } = owner();
    if (!readTransfers) {
      sendJson(res, 503, { error: 'Transfer measurements unavailable' });
      return;
    }
    const totals = await readTransfers();
    owner();
    sendJson(res, 200, { session_id: sessionId, ...totals });
  });
  router.get('/session/:id/accessibility-tree', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) return;
    await routes.handleSessionAccessibilityTree(req, res, sessionId, sessionManager);
  });
  router.get('/session/:id/observations/stream', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) return;
    await routes.handleSessionObservations(req, res, sessionId, sessionManager);
  });
  router.get('/session/:id/app-monitor-metrics', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) return;
    await routes.handleSessionAppMonitorMetrics(req, res, sessionId, sessionManager);
  });
  router.post('/session/:id/app-monitor-capture/start', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) return;
    await routes.handleSessionAppMonitorCapture(req, res, sessionId, 'begin', sessionManager);
  });
  router.post('/session/:id/app-monitor-capture/finish', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) return;
    await routes.handleSessionAppMonitorCapture(req, res, sessionId, 'finish', sessionManager);
  });
  router.get('/session/:id/storage-state', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return;
    }
    await routes.handleSessionStorageState(req, res, sessionId, sessionManager);
  });

  // Service worker management
  router.get('/session/:id/service-workers', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return;
    }
    await routes.handleSessionServiceWorkers(req, res, sessionId, sessionManager);
  });
  router.delete('/session/:id/service-workers', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return;
    }
    await routes.handleSessionServiceWorkersDelete(req, res, sessionId, sessionManager);
  });
  router.delete('/session/:id/service-workers/:scopeURL', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return;
    }
    const scopeUrl = requireRouteParam(res, params, 'scopeURL');
    if (!scopeUrl) {
      return;
    }
    await routes.handleSessionServiceWorkerDelete(req, res, sessionId, scopeUrl, sessionManager);
  });

  // Extension lifecycle calls are available only on permission-admitted,
  // session-isolated managed Chromium processes. They never attach another
  // browser or accept an extension supplied by an external browser session.
  router.post('/session/:id/extensions/install', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) return;
    await routes.handleSessionExtensionInstall(req, res, sessionId, sessionManager, config);
  });
  router.post('/session/:id/extensions/load', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) return;
    await routes.handleSessionExtensionLoad(req, res, sessionId, sessionManager, config);
  });
  router.post('/session/:id/extensions/reload', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) return;
    await routes.handleSessionExtensionReload(req, res, sessionId, sessionManager, config);
  });
  router.post('/session/:id/extensions/unload', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) return;
    await routes.handleSessionExtensionUnload(req, res, sessionId, sessionManager, config);
  });
  router.post('/session/:id/extensions/action', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) return;
    await routes.handleSessionExtensionAction(req, res, sessionId, sessionManager, config);
  });
  router.post('/session/:id/extensions/validate', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) return;
    await routes.handleSessionExtensionValidate(req, res, sessionId, sessionManager, config);
  });
  router.get('/session/:id/extensions/inventory', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) return;
    await routes.handleSessionExtensionInventory(req, res, sessionId, sessionManager, config);
  });
  router.post('/session/:id/extensions/inventory', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) return;
    await routes.handleSessionExtensionInventory(req, res, sessionId, sessionManager, config);
  });

  router.post('/session/:id/reset', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return;
    }
    await routes.handleSessionReset(req, res, sessionId, sessionManager);
  });
  router.post('/session/:id/release', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return;
    }
    await routes.handleSessionRelease(req, res, sessionId, sessionManager);
  });
  router.post('/session/:id/audio/restart', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) return;
    await routes.handleSessionAudioRestart(req, res, sessionId, sessionManager);
  });
  router.post('/session/:id/audio/stop', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) return;
    await routes.handleSessionAudioStop(req, res, sessionId, sessionManager);
  });
  router.post('/session/:id/audio/diagnostics', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) return;
    await routes.handleSessionAudioDiagnostics(req, res, sessionId, sessionManager);
  });
  router.post('/session/:id/close', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return;
    }
    await routes.handleSessionClose(
      req,
      res,
      sessionId,
      sessionManager
    );
  });
  router.post('/session/:id/force-close', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return;
    }
    await routes.handleSessionForceClose(req, res, sessionId, sessionManager, config);
  });

  // Record mode lifecycle
  router.post('/session/:id/record/start', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return;
    }
    await routes.handleRecordStart(req, res, sessionId, sessionManager, config);
  });
  router.post('/session/:id/record/stop', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return;
    }
    await routes.handleRecordStop(req, res, sessionId, sessionManager);
  });
  router.get('/session/:id/record/status', (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return Promise.resolve();
    }
    routes.handleRecordStatus(req, res, sessionId, sessionManager);
    return Promise.resolve();
  });
  router.get('/session/:id/record/actions', (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return Promise.resolve();
    }
    routes.handleRecordActions(req, res, sessionId, sessionManager);
    return Promise.resolve();
  });
  router.post('/session/:id/record/actions/ack', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) return;
    await routes.handleRecordActionsAck(req, res, sessionId, sessionManager, config);
  });
  router.get('/session/:id/record/debug', (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (sessionId) routes.handleRecordDebug(req, res, sessionId, sessionManager);
    return Promise.resolve();
  });
  // Record mode validation & interaction
  router.post('/session/:id/record/validate-selector', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return;
    }
    await routes.handleValidateSelector(req, res, sessionId, sessionManager, config);
  });
  router.post('/session/:id/record/navigate', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return;
    }
    await routes.handleRecordNavigate(req, res, sessionId, sessionManager, config);
  });
  router.post('/session/:id/record/reload', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return;
    }
    await routes.handleRecordReload(req, res, sessionId, sessionManager, config);
  });
  router.post('/session/:id/record/traverse', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return;
    }
    await routes.handleRecordTraverse(req, res, sessionId, sessionManager, config);
  });
  router.post('/session/:id/record/go-back', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return;
    }
    await routes.handleRecordGoBack(req, res, sessionId, sessionManager, config);
  });
  router.post('/session/:id/record/go-forward', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return;
    }
    await routes.handleRecordGoForward(req, res, sessionId, sessionManager, config);
  });
  router.get('/session/:id/record/navigation-state', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return;
    }
    await routes.handleRecordNavigationState(req, res, sessionId, sessionManager, config);
  });
  router.get('/session/:id/record/navigation-stack', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return;
    }
    await routes.handleRecordNavigationStack(req, res, sessionId, sessionManager, config);
  });
  router.post('/session/:id/record/screenshot', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return;
    }
    await routes.handleRecordScreenshot(req, res, sessionId, sessionManager, config);
  });
  router.post('/session/:id/record/input', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return;
    }
    await routes.handleRecordInput(req, res, sessionId, sessionManager, config);
  });
  router.get('/session/:id/record/frame', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return;
    }
    await routes.handleRecordFrame(req, res, sessionId, sessionManager, config);
  });
  router.get('/session/:id/record/frame-stream', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return;
    }
    await routes.handleManagedFrameStream(
      req,
      res,
      sessionId,
      sessionManager,
      config.frameStreaming
    );
  });
  router.post('/session/:id/record/viewport', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return;
    }
    await routes.handleRecordViewport(req, res, sessionId, sessionManager, config);
  });
  router.post('/session/:id/record/stream-settings', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return;
    }
    await routes.handleStreamSettings(req, res, sessionId, sessionManager, config);
  });
  router.post('/session/:id/record/new-page', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return;
    }
    await routes.handleRecordNewPage(req, res, sessionId, sessionManager, config);
  });
  router.post('/session/:id/record/active-page', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return;
    }
    await routes.handleRecordActivePage(req, res, sessionId, sessionManager, config);
  });

  router.post('/session/:id/record/close-page', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) return;
    await routes.handleRecordClosePage(req, res, sessionId, sessionManager, config);
  });

  // AI Navigation
  router.post('/session/:id/ai-navigate', async (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return;
    }
    await routes.handleSessionAINavigate(req, res, sessionId, sessionManager, config);
  });
  router.post('/session/:id/ai-navigate/abort', (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return Promise.resolve();
    }
    routes.handleSessionAINavigateAbort(req, res, sessionId, sessionManager, config);
    return Promise.resolve();
  });
  router.post('/session/:id/ai-navigate/resume', (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return Promise.resolve();
    }
    routes.handleSessionAINavigateResume(req, res, sessionId, sessionManager, config);
    return Promise.resolve();
  });
  router.get('/session/:id/ai-navigate/status', (req, res, params) => {
    const sessionId = requireRouteParam(res, params, 'id');
    if (!sessionId) {
      return Promise.resolve();
    }
    routes.handleSessionAINavigateStatus(req, res, sessionId, sessionManager, config);
    return Promise.resolve();
  });
  router.get('/ai/models', (req, res) => {
    routes.handleListAIModels(req, res);
    return Promise.resolve();
  });

  return router;
}

// Start server
if (require.main === module)
  main().catch((error: unknown) => {
    logger.error('server: startup failed', { error });
    process.exit(1);
  });
