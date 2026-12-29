import { continueRun, createMemberConversation, newConversationRequestId } from '@/services/heartbeatService'
import type { ConversationIdentity, PendingTurn } from './conversationSession'

const owner = { start: createMemberConversation, continue: continueRun }

/** Reserve a logical turn before either surface can dispatch it. */
export function prepareMemberTurn(message: string, pending?: PendingTurn | null, reviewedProfileSnapshot?: string): PendingTurn {
  if (!message.trim() || new TextEncoder().encode(message).length > 16000) {
    throw new Error('Enter a message of at most 16,000 bytes.')
  }
  if (pending && pending.message !== message) {
    throw new Error('Retry the original message first. Delivery has not been confirmed.')
  }
  const key = typeof reviewedProfileSnapshot === 'string' ? reviewedProfileSnapshot : undefined
  if (pending && key !== undefined && pending.reviewedProfileSnapshot !== key) {
    throw new Error('The reviewed profile changed. Retry the original message with its original profile.')
  }
  return pending ?? { message, requestId: newConversationRequestId(), ...(key !== undefined && { reviewedProfileSnapshot: key }) }
}

export async function dispatchMemberTurn(
  identity: ConversationIdentity,
  session: { runId: string; firstRequestId: string } | null,
  turn: PendingTurn,
  api = owner,
) {
  if (!session) return api.start({ ...identity, ...turn })
  await api.continue(session.runId, turn.message, {
    requestId: turn.requestId,
    conversation: { ...identity, firstRequestId: session.firstRequestId },
  })
  return null
}

