import type { APIError, ErrorDetail } from '../../types';

/**
 * Error subclass that also carries the normalized APIError fields.
 *
 * Thrown by the fetch helpers so that callers can `throw` a real `Error`
 * (satisfying lint/runtime expectations) while still reading `.error`,
 * `.detail`, and `.timestamp` via `isApiError`/`toApiError`.
 */
export class ApiErrorException extends Error implements APIError {
  error: string;
  detail?: ErrorDetail;
  timestamp?: string;

  constructor(payload: APIError) {
    super(payload.error);
    this.name = 'ApiErrorException';
    this.error = payload.error;
    this.detail = payload.detail;
    this.timestamp = payload.timestamp;
  }
}
