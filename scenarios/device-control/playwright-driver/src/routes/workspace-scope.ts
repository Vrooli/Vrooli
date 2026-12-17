import type { IncomingMessage, ServerResponse } from 'http';
import type { Config } from '../config';
import { parseJsonBody, sendError, sendJson } from '../middleware';
import type { SessionManager } from '../session';
import { isWorkspaceTarget, setWorkspaceScope } from '../session/workspace-scope';
import { requireSessionLease } from './session-lease';

export async function handleWorkspaceScope(
  req: IncomingMessage, res: ServerResponse, id: string, sessions: SessionManager, config: Config,
): Promise<void> {
  try {
    const body = await parseJsonBody(req, config);
    const owner = requireSessionLease(req, res, id, sessions);
    if (!owner) return;
    if (!isWorkspaceTarget(owner.session)) {
      sendJson(res, 403, { error: 'session is not a managed browser target' });
      return;
    }
    if (!(await setWorkspaceScope(owner.session, body.sequence, body.scope))) {
      sendJson(res, 409, { error: 'workspace scope transition refused' });
      return;
    }
    sendJson(res, 200, { status: 'confirmed' });
  } catch (error) {
    sendError(res, error as Error, '/session/:id/workspace-scope');
  }
}
