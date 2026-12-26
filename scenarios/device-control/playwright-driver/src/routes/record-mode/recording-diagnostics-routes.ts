import type { IncomingMessage, ServerResponse } from 'http';
import type { SessionManager } from '../../session';
import { sendJson } from '../../middleware';
import { recordingPermissionDenied, sendRecordingError } from './recording-ownership';
import { requireSessionLease } from '../session-lease';

/** Inspect the recording owner without evaluating or navigating a live page. */
export function handleRecordDebug(
  req: IncomingMessage,
  res: ServerResponse,
  sessionId: string,
  sessionManager: SessionManager
): void {
  try {
    const owner = requireSessionLease(req, res, sessionId, sessionManager);
    if (!owner) return;
    const { session } = owner;
    const denied = recordingPermissionDenied(session, 'observe');
    if (denied) {
      sendJson(res, 403, { error: { code: 'BROWSER_PERMISSION_DENIED', message: denied, kind: 'auth', retryable: false } });
      return;
    }
    const state = session.pipelineManager?.getState();
    const stats = session.pipelineManager?.snapshot();
    const verification = state?.verification;
    sendJson(res, 200, {
      server: {
        is_recording: state?.phase === 'capturing',
        has_event_handler: stats?.hasHandler ?? false,
        phase: session.phase,
      },
      pipeline: {
        phase: state?.phase,
        action_count: state?.recording?.actionCount ?? 0,
        generation: state?.recording?.generation ?? 0,
        verification: verification && {
          script_loaded: verification.scriptLoaded,
          script_ready: verification.scriptReady,
          in_main_context: verification.inMainContext,
          handlers_count: verification.handlersCount,
          binding_active: verification.bindingActive,
          verified_at: verification.verifiedAt,
        },
        error: state?.error && { code: state.error.code, recoverable: state.error.recoverable },
      },
      delivery: stats?.delivery,
      injection: stats?.injection,
    });
  } catch (error) {
    sendRecordingError(res, error as Error, `/session/${sessionId}/record/debug`);
  }
}
