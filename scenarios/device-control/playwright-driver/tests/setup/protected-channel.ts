import { randomBytes } from 'node:crypto';
import { once } from 'node:events';
import { createServer } from 'node:http';
import type { Page } from 'playwright-core';
import type { SessionManager } from '../../src/session';

// Test-only channel. The driver consumes the keys before it launches Chromium.
// Each Jest suite owns its own driver and callback endpoint.
export const fixtureDriverKey = randomBytes(32).toString('hex');
export const fixtureCallbackKey = randomBytes(32).toString('hex');

export async function openDriverFixture(callbackPort = 1): Promise<{
  origin: string;
  protectedManager: SessionManager;
  leasePage(sessionId: string, executionId: string, leaseId: string): Page;
  request(path: string, init?: RequestInit): Promise<Response>;
  close(): Promise<void>;
}> {
  process.env.DEVICE_CONTROL_DRIVER_KEY = fixtureDriverKey;
  process.env.DEVICE_CONTROL_CALLBACK_KEY = fixtureCallbackKey;
  process.env.DEVICE_CONTROL_OWNER_PORT = String(callbackPort);
  const { admitsCommand, requireOwnerChannel } = await import('../../src/owner-channel');
  requireOwnerChannel();

  process.env.PLAYWRIGHT_DRIVER_PORT = '1';
  const { loadConfig } = await import('../../src/config');
  const { SessionCleanup, SessionManager } = await import('../../src/session');
  const { setupRoutes } = await import('../../src/server');
  const { FaultController } = await import('../../src/fault-control');
  const { logger } = await import('../../src/utils');
  const config = loadConfig();
  const ordinary = new SessionManager(config);
  const protectedManager = new SessionManager(config);
  const cleanup = new SessionCleanup(ordinary, config);
  const router = setupRoutes(
    ordinary,
    cleanup,
    config,
    logger,
    new FaultController(),
    protectedManager
  );
  const server = createServer((req, res) => {
    if (!admitsCommand(req)) {
      res.writeHead(401).end();
      return;
    }
    void router.handle(req, res);
  });
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  const address = server.address();
  if (!address || typeof address === 'string') throw new Error('Driver fixture did not bind');
  const origin = `http://127.0.0.1:${address.port}`;
  return {
    origin,
    protectedManager,
    leasePage(sessionId: string, executionId: string, leaseId: string): Page {
      return ordinary.getSessionForLease(sessionId, executionId, leaseId).page;
    },
    request(path: string, init: RequestInit = {}): Promise<Response> {
      const url = new URL(path, origin);
      if (url.origin !== origin || url.username || url.password) {
        throw new Error('Driver fixture requests must stay on their own origin');
      }
      const headers = new Headers(init.headers);
      headers.set('X-Device-Control-Driver', fixtureDriverKey);
      return fetch(url, { ...init, headers, redirect: 'error' });
    },
    async close(): Promise<void> {
      await Promise.all([
        new Promise<void>((resolve) => server.close(() => resolve())),
        ordinary.shutdown(),
        protectedManager.shutdown(),
      ]);
    },
  };
}
