/**
 * Recording Validation Handlers
 *
 * Validates selectors on the active recording lease.
 */

import type { IncomingMessage, ServerResponse } from 'http';
import type { SessionManager } from '../../session';
import type { Config } from '../../config';
import { parseJsonBody, sendJson, sendError } from '../../middleware';
import type {
  ValidateSelectorRequest,
  ValidateSelectorResponse,
} from './types';
import { recordingOwner, recordingPermissionDenied } from './recording-ownership';

/**
 * Validate selector endpoint
 *
 * POST /session/:id/record/validate-selector
 *
 * Validates a selector on the current page.
 */
export async function handleValidateSelector(
  req: IncomingMessage,
  res: ServerResponse,
  sessionId: string,
  sessionManager: SessionManager,
  config: Config
): Promise<void> {
  try {
    const body = await parseJsonBody(req, config);
    const ownedSession = recordingOwner(body, sessionId, sessionManager);
    const session = ownedSession();
    const permissionDenied = recordingPermissionDenied(session, 'observe');
    if (permissionDenied) {
      sendJson(res, 403, { error: { code: 'BROWSER_PERMISSION_DENIED', message: permissionDenied, kind: 'auth', retryable: false } });
      return;
    }
    const request = body as unknown as ValidateSelectorRequest;

    if (!request.selector) {
      sendJson(res, 400, {
        error: 'MISSING_SELECTOR',
        message: 'selector field is required',
      });
      return;
    }

    // Use pipeline manager for validation
    if (!session.pipelineManager) {
      throw new Error('Pipeline manager not set on session');
    }

    const validation = await session.pipelineManager.validateSelector(request.selector);

    const response: ValidateSelectorResponse = {
      valid: validation.valid,
      match_count: validation.matchCount,
      selector: validation.selector,
      error: validation.error,
    };

    sendJson(res, 200, response);
  } catch (error) {
    sendError(res, error as Error, `/session/${sessionId}/record/validate-selector`);
  }
}
