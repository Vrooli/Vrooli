import type { APIError, ErrorDetail } from '../../types';

const PRESS_AGAIN = 'That needs a sign-in first, so nothing was changed. Sign in, then press it again.';

/** A change that needs a sign-in first. The panel for it is open, and nothing was changed. */
export class SignInFirst extends Error implements APIError {
  readonly error = PRESS_AGAIN;
  readonly detail: ErrorDetail = { code: 'unauthorized', message: PRESS_AGAIN, retryable: false, recovery: 'authenticate' };
  readonly timestamp = new Date().toISOString();

  constructor() {
    super(PRESS_AGAIN);
    this.name = 'SignInFirst';
  }
}
