import type { IncomingMessage, ServerResponse } from 'http';
import type { SessionManager } from '../session';
import type { SessionState } from '../types/session';
import { sendJson } from '../middleware';
import { authorizeOperation } from '../session/permission-policy';
import {
  parseObservationModalities,
  startPageObservations,
  type ObservationModality,
  type PageObservationHandle,
} from '../session/cdp-observations';
import { isWorkspaceTarget, workspaceControl, workspaceOperationAllowed } from '../session/workspace-scope';
import { requireSessionLease } from './session-lease';

const maxBufferedObservationBytes = 4 * 1024 * 1024;

/**
 * GET /session/:id/observations/stream?modality=console&modality=network
 *
 * Streams bounded, projected console/network events as NDJSON. The browser
 * session lease, view permission, URL scope and current caller are checked
 * before any event is returned. The stream is read-only and never exposes a
 * raw CDP endpoint, script evaluation or page mutation.
 */
export async function handleSessionObservations(
  req: IncomingMessage,
  res: ServerResponse,
  sessionId: string,
  sessionManager: SessionManager,
  opener: (
    page: SessionState['page'],
    modalities: readonly ObservationModality[],
    emit: (observation: unknown) => void,
    options: { onReady?: () => void }
  ) => Promise<PageObservationHandle> = startPageObservations,
): Promise<void> {
  const owner = requireSessionLease(req, res, sessionId, sessionManager);
  if (!owner) return;
  const { session } = owner;

  let modalities: ObservationModality[];
  try {
    const query = new URL(req.url ?? '', 'http://localhost').searchParams;
    modalities = parseObservationModalities(query.getAll('modality'));
  } catch (error) {
    sendJson(res, 400, {
      error: {
        code: 'INVALID_OBSERVATION_SELECTION',
        message: error instanceof Error ? error.message : 'invalid observation modalities',
        kind: 'validation',
        retryable: false,
      },
    });
    return;
  }

  const profile = session.spec?.permission_profile;
  const workspaceAllowed = (): boolean =>
    workspaceOperationAllowed(session, workspaceControl(req), session.page, 'observe');
  if (!(isWorkspaceTarget(session) ? workspaceAllowed() : profile?.view)) {
    sendJson(res, 403, {
      error: {
        code: 'BROWSER_PERMISSION_DENIED',
        message: 'browser viewing is disabled',
        kind: 'auth',
        retryable: false,
      },
    });
    return;
  }
  if (!['ready', 'executing', 'recording'].includes(session.phase)) {
    sendJson(res, 409, {
      error: {
        code: 'SESSION_BUSY',
        message: `Session cannot be observed while ${session.phase}`,
        kind: 'orchestration',
        retryable: true,
      },
    });
    return;
  }

  let currentURL = '';
  try {
    currentURL = session.page.url();
  } catch {
    // Authorization below fails closed on an unreadable page URL.
  }
  const decision = authorizeOperation(
    profile,
    'observe',
    currentURL,
    currentURL,
    Date.now(),
    session.createdAt.getTime(),
    session.instructionCount,
  );
  if (!decision.allowed) {
    sendJson(res, 403, {
      error: {
        code: 'BROWSER_PERMISSION_DENIED',
        message: decision.reason,
        kind: 'auth',
        retryable: false,
      },
    });
    return;
  }
  if (!currentURL || session.page.isClosed()) {
    sendJson(res, 409, {
      error: {
        code: 'STALE_PAGE',
        message: 'The current browser page is no longer observable',
        kind: 'orchestration',
        retryable: true,
      },
    });
    return;
  }

  let headersSent = false;
  let handle: PageObservationHandle | undefined;
  let stopping = false;
  let ended = false;
  let resolveDone: () => void = () => {};
  const done = new Promise<void>(resolve => {
    resolveDone = resolve;
  });
  const finish = (): void => {
    if (ended) return;
    ended = true;
    res.off('close', onClose);
    if (!res.writableEnded && !res.destroyed) res.end();
    resolveDone();
  };
  const stop = (): void => {
    if (stopping) return;
    stopping = true;
    if (handle) void handle.stop().finally(finish);
    else finish();
  };
  const onClose = (): void => {
    if (handle) stop();
    else finish();
  };

  const emit = (observation: unknown): void => {
    if (res.destroyed || res.writableEnded) return;
    if (res.writableLength > maxBufferedObservationBytes) {
      stop();
      return;
    }
    res.write(JSON.stringify(observation) + '\n');
  };

  res.once('close', onClose);
  if (res.socket) res.socket.setTimeout(0);
  try {
    handle = await opener(session.page, modalities, emit, {
      onReady: () => {
        if (res.destroyed || res.writableEnded) return;
        headersSent = true;
        res.writeHead(200, {
          'Content-Type': 'application/x-ndjson',
          'Cache-Control': 'no-store, no-transform',
          'X-Content-Type-Options': 'nosniff',
        });
        res.flushHeaders();
      },
    });
  } catch (error) {
    stopping = true;
    if (!headersSent) {
      sendJson(res, 503, {
        error: {
          code: 'OBSERVATION_UNAVAILABLE',
          message: error instanceof Error ? error.message : 'browser observation is unavailable',
          kind: 'infra',
          retryable: true,
        },
      });
    }
    finish();
    return;
  }
  if (stopping || res.destroyed || res.writableEnded) {
    await handle.stop();
    finish();
    return;
  }
  // The observation remains open until the caller disconnects or the page
  // closes; both paths resolve done through stop() or finish().
  await done;
  await handle.stop();
  finish();
}
