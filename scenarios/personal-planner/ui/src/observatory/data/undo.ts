import { Code, ConnectError } from "@connectrpc/connect";

/**
 * Undo tokens lapse once the work changes again; the server then answers
 * FailedPrecondition. Callers say "can no longer undo" instead of an error.
 */
export function undoLapsed(error: unknown): boolean {
  return ConnectError.from(error).code === Code.FailedPrecondition;
}
