import { Code, ConnectError } from '@connectrpc/connect'

/** A rejected destination or missing confirmation needs an explicit recheck.
 * Network errors, rate limits and owner outages retain automatic backoff. */
export class UnverifiedConversation extends Error {}

export function needsConversationCheck(error: unknown) {
  if (error instanceof UnverifiedConversation) return true
  if (error instanceof ConnectError) {
    return [Code.InvalidArgument, Code.NotFound, Code.PermissionDenied, Code.Unauthenticated, Code.AlreadyExists].includes(error.code)
  }
  return error instanceof Error && 'status' in error && typeof error.status === 'number' &&
    [400, 401, 403, 404, 409].includes(error.status)
}
