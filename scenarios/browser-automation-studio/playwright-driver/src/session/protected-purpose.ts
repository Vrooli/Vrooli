import type { IncomingMessage } from 'node:http';
import type { SessionState } from '../types/session';

const SESSION_EXECUTION_HEADER = 'x-bas-execution-id';
const SESSION_LEASE_HEADER = 'x-bas-session-lease-id';

export const PROTECTED_SESSION_PURPOSE = 'protected-credential-use';

export function isProtectedSession(session: SessionState): boolean {
  return session.spec.labels?.purpose === PROTECTED_SESSION_PURPOSE;
}

export function isProtectedTransportPath(pathname: string): boolean {
  return pathname === '/protected/session/start' || pathname.startsWith('/protected/session/');
}

export function isProtectedLifecyclePath(pathname: string): boolean {
  return /^\/session\/[^/]+\/(release|close|force-close)$/.test(pathname);
}

/**
 * The lease is the only transport handle that can identify a protected
 * session. This returns a boolean only; it never returns the session or its
 * private document binding.
 */
export function requestHasProtectedLease(
  req: IncomingMessage,
  sessionManager: { isProtectedLease(executionId: string, leaseId: string): boolean }
): boolean {
  const executionId = req.headers[SESSION_EXECUTION_HEADER];
  const leaseId = req.headers[SESSION_LEASE_HEADER];
  return (
    typeof executionId === 'string' &&
    typeof leaseId === 'string' &&
    executionId.length > 0 &&
    leaseId.length > 0 &&
    sessionManager.isProtectedLease(executionId, leaseId)
  );
}
