import type { IncomingMessage, ServerResponse } from 'http';
import type { SessionManager } from '../session';
import type { Config } from '../config';
import { parseJsonBody, sendJson, sendError } from '../middleware';
import { logger, scopedLog, LogContext } from '../utils';
import { InvalidInstructionError } from '../utils';

/**
 * Close session endpoint
 *
 * POST /session/:id/close
 *
 * Cleanup behavior:
 * - Closes browser context and page
 * - Clears idempotency cache entries for this session
 */
export async function handleSessionClose(
  req: IncomingMessage,
  res: ServerResponse,
  sessionId: string,
  sessionManager: SessionManager
): Promise<void> {
  try {
    const body = await parseJsonBody(req, {});
    const executionID = typeof body.execution_id === 'string' ? body.execution_id : '';
    const leaseID = typeof body.lease_id === 'string' ? body.lease_id : '';
    if (!executionID || !leaseID) {
      throw new InvalidInstructionError(
        'execution_id and lease_id are required to close a session'
      );
    }
    const ownedSession = sessionManager.getSessionForLease(sessionId, executionID, leaseID);
    await ownedSession.appMonitorTraceCapture?.abort();
    logger.info(scopedLog(LogContext.SESSION, 'closing session'), { sessionId });

    const result = await sessionManager.closeSessionForLease(sessionId, executionID, leaseID);

    logger.info(scopedLog(LogContext.SESSION, 'session closed'), { sessionId });

    const response: {
      success: boolean;
      video_paths?: string[];
      trace_path?: string;
      har_path?: string;
    } = {
      success: true,
    };
    if (result.videoPaths.length > 0) {
      response.video_paths = result.videoPaths;
    }
    if (result.tracePath) {
      response.trace_path = result.tracePath;
    }
    if (result.harPath) {
      response.har_path = result.harPath;
    }
    sendJson(res, 200, response);
  } catch (error) {
    sendError(res, error as Error, `/session/${sessionId}/close`);
  }
}

export function isLoopbackRequest(req: IncomingMessage): boolean {
  const address = req.socket?.remoteAddress ?? '';
  return address === '127.0.0.1' || address === '::1' || address === '::ffff:127.0.0.1';
}

// POST /session/:id/force-close is an authenticated recovery escape hatch.
// It deliberately does not weaken normal lease-protected close semantics.
export async function handleSessionForceClose(
  req: IncomingMessage,
  res: ServerResponse,
  sessionId: string,
  sessionManager: SessionManager,
  config: Config
): Promise<void> {
  const secret = config.server.adminSecret;
  if (!isLoopbackRequest(req) || !secret || req.headers['x-playwright-admin-secret'] !== secret) {
    sendJson(res, 403, { error: 'administrative session recovery is not authorized' });
    return;
  }
  try {
    const body = await parseJsonBody(req, {});
    const ownerExecutionId =
      typeof body.expected_owner_execution_id === 'string' ? body.expected_owner_execution_id : '';
    const leaseId = typeof body.expected_lease_id === 'string' ? body.expected_lease_id : '';
    if (!ownerExecutionId || !leaseId) {
      throw new InvalidInstructionError(
        'expected_owner_execution_id and expected_lease_id are required for administrative recovery'
      );
    }
    const result = await sessionManager.forceCloseSession(sessionId, ownerExecutionId, leaseId);
    sendJson(res, 200, {
      success: true,
      video_paths: result.videoPaths,
      trace_path: result.tracePath,
      har_path: result.harPath,
    });
  } catch (error) {
    sendError(res, error as Error, `/session/${sessionId}/force-close`);
  }
}
