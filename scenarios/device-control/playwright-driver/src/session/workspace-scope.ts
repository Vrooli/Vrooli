import type { BrowserContext, Page } from 'playwright-core';
import type { IncomingMessage } from 'http';
import type { SessionState } from '../types/session';
import { installDocumentNavigationGuard } from './navigation-scope';

const workspacePurpose = 'managed-browser-target';

interface WorkspaceScope {
  controlID: string;
  stop: AbortController;
  origins: ReadonlySet<string>;
  view: boolean;
  expiresAt: number;
  requireCurrentOrigin: boolean;
}

interface WorkspaceContext {
  sequence: number;
  scope?: WorkspaceScope;
}

const contexts = new WeakMap<BrowserContext, WorkspaceContext>();

export function isWorkspaceTarget(session: Pick<SessionState, 'spec'>): boolean {
  return session.spec?.labels?.purpose === workspacePurpose;
}

export async function installWorkspaceScope(context: BrowserContext): Promise<void> {
  const state: WorkspaceContext = { sequence: 0 };
  await installDocumentNavigationGuard(context, target =>
    state.scope === undefined || (!state.scope.stop.signal.aborted && state.scope.expiresAt > Date.now() && allowsOrigin(state.scope, target)),
    () => state.scope !== undefined,
  );
  contexts.set(context, state);
}

function origin(raw: string): string | undefined {
  try {
    const url = new URL(raw);
    if (['https:', 'http:'].includes(url.protocol) && !url.username && !url.password) return url.origin;
  } catch {
    // Invalid and opaque origins are denied.
  }
  return undefined;
}

function allowsOrigin(scope: WorkspaceScope, raw: string): boolean {
  const candidate = origin(raw);
  return candidate !== undefined && scope.origins.has(candidate);
}

export function workspaceSignal(session: SessionState): AbortSignal | undefined {
  return contexts.get(session.context)?.scope?.stop.signal;
}

export async function setWorkspaceScope(session: SessionState, sequence: unknown, input: unknown): Promise<boolean> {
  const state = contexts.get(session.context);
  if (!state || typeof sequence !== 'number' || !Number.isSafeInteger(sequence) || sequence <= state.sequence) return false;
  if (input === null) {
    // Fence this turn immediately. Keep its navigation guard installed
    // until the old instruction settles, even if the caller disconnected.
    if (session.instructionInFlight && !session.instructionSettlement) return false;
    state.sequence = sequence;
    state.scope?.stop.abort();
    if (session.instructionSettlement) await session.instructionSettlement;
    if (state.sequence !== sequence) return false;
    state.scope = undefined;
  } else {
    if (session.instructionInFlight || state.scope?.stop.signal.aborted) return false;
    const body = input as {
      control_id?: unknown;
      origins?: unknown;
      view?: unknown;
      expires_at?: unknown;
      require_current_origin?: unknown;
    } | undefined;
    if (!body || typeof body.control_id !== 'string' || !body.control_id || !Array.isArray(body.origins) ||
        body.origins.length === 0 || typeof body.view !== 'boolean' || typeof body.expires_at !== 'string') return false;
    const expiresAt = Date.parse(body.expires_at);
    if (!Number.isFinite(expiresAt) || expiresAt <= Date.now()) return false;
    const origins = new Set<string>();
    for (const candidate of body.origins) {
      if (typeof candidate !== 'string') return false;
      const parsed = origin(candidate);
      if (!parsed) return false;
      const url = new URL(candidate);
      if (url.pathname !== '/' || url.search || url.hash) return false;
      origins.add(parsed);
    }
    if (body.require_current_origin !== undefined && typeof body.require_current_origin !== 'boolean') return false;
    if (body.require_current_origin && (origins.size !== 1 || !origins.has(origin(session.page.url()) ?? ''))) return false;
    state.scope = {
      stop: new AbortController(), controlID: body.control_id, origins, view: body.view, expiresAt,
      requireCurrentOrigin: body.require_current_origin === true,
    };
    session.frameStack.length = 0;
  }
  session.accessibilityReferenceTargets?.clear();
  state.sequence = sequence;
  return true;
}

export function workspaceControl(req: IncomingMessage): string | undefined {
  const value = req.headers['x-bas-workspace-control'];
  return typeof value === 'string' ? value : undefined;
}

// An active page inherited from the human turn may already contain a foreign
// iframe. Its content cannot be observed or interacted with through agent tools.
export function workspaceOperationAllowed(
  session: SessionState, control: string | undefined, page: Page, kind: 'act' | 'observe', destination?: string,
): boolean {
  if (!isWorkspaceTarget(session)) return true;
  const scope = contexts.get(session.context)?.scope;
  if (!control || !scope || scope.controlID !== control || scope.stop.signal.aborted || scope.expiresAt <= Date.now()) return false;
  const currentAllowed = allowsOrigin(scope, page.url());
  if (scope.requireCurrentOrigin && !currentAllowed) return false;
  if (destination !== undefined) return kind === 'act' && allowsOrigin(scope, destination);
  if (kind === 'observe' && !scope.view) return false;
  return currentAllowed && page.frames().every(frame => allowsOrigin(scope, frame.url()));
}
