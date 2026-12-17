import { randomBytes } from 'node:crypto';
import type { Page } from 'playwright-core';
import type { SessionState } from '../types/session';
import { logger } from '../utils';
import { retirePagePointerInput } from './live-input';

type PageOwner = Pick<SessionState, 'id' | 'page' | 'leaseId' | 'accessibilityReferenceTargets'>;
const inputSources = new WeakMap<PageOwner, { page: Page; leaseId: string; token: string }>();

/** Identifies one uninterrupted selection of a page under the current lease. */
export function activePageInputSource(session: PageOwner): string {
  const current = inputSources.get(session);
  if (current?.page === session.page && current.leaseId === session.leaseId) return current.token;
  const token = randomBytes(16).toString('hex');
  inputSources.set(session, { page: session.page, leaseId: session.leaseId, token });
  return token;
}

export function selectActivePage(session: PageOwner, page: Page): void {
  const previous = session.page;
  if (previous === page) return;
  session.page = page;
  invalidateActivePageInputSource(session);
  if (previous.isClosed()) return;
  void retirePagePointerInput(previous).catch((error: unknown) => {
    logger.warn('Failed to release pointer input on the previous active page', {
      sessionId: session.id,
      error: String(error),
    });
  });
}

export function invalidateActivePageInputSource(session: PageOwner): void {
  inputSources.delete(session);
  delete session.accessibilityReferenceTargets;
}
