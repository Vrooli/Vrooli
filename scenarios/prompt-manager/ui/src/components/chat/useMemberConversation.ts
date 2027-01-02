/**
 * useMemberConversation - durable, idempotent persona conversation state.
 *
 * The hook is the consuming half of the conversation contract delivered in
 * conversationSession.ts. It binds one immutable identity to one server-owned
 * run and keeps the operator's turns idempotent across retry and reload:
 *
 * - the first turn persists `requestId` before dispatch, so a lost response
 *   resumes the same conversation instead of starting a second one;
 * - each later turn persists a `pendingTurn` request id and reuses it while
 *   retrying that same message;
 * - a reload reads the durable session and reloads the recorded run rather than
 *   sending anything;
 * - a failure records which operation failed (start vs continue).
 *
 * World and detail share turn dispatch. This hook owns the detail view.
 */

import { needsConversationCheck, UnverifiedConversation } from '@/services/conversationAccess'
import { memberMessage } from './memberMessage'
import { memberActivity, type MemberActivity } from './memberActivity'
import { dispatchMemberTurn, prepareMemberTurn } from './memberTurn'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import {
  clearConversationSession,
  clearPendingStart,
  conversationIdentityKey,
  createConversationSession,
  readPointer, samePointer, type Pointer,
  updateConversationSession,
  writeConversationSession,
  writePendingStart,
  type ConversationIdentity,
  type SessionStorage,
} from './conversationSession'
import {
  getRunDetails,
  getRunEventPage,
  type RunDetails,
  type RunEvent,
} from '@/services/heartbeatService'

export type ConversationOperation = 'start' | 'continue' | 'changed'

export interface ConversationRecovery {
  operation: ConversationOperation
  message: string
}

export interface UseMemberConversationOptions {
  identity: ConversationIdentity
  storage?: SessionStorage
  pollIntervalMs?: number
}

export interface UseMemberConversationResult {
  identityKey: string
  run: RunDetails | null
  events: RunEvent[]
  activity: MemberActivity[]
  firstRequestId?: string
  firstMessage?: string
  unavailable: boolean
  recheck: () => void
  reconnecting: boolean
  loading: boolean
  sending: boolean
  recovery: ConversationRecovery | null
  pendingMessage: string
  send: (message: string, reviewedProfileSnapshot?: string) => Promise<boolean>
  end: () => void
}

const ACTIVE_STATUSES = new Set(['pending', 'starting', 'running'])

function eventOptions(afterSequence: number): { afterSequence?: number } | undefined {
  return afterSequence >= 0 ? { afterSequence } : undefined
}

export function useMemberConversation({
  identity,
  storage,
  pollIntervalMs = 2000,
}: UseMemberConversationOptions): UseMemberConversationResult {
  const agentId = identity.agentId.trim()
  const teamId = identity.teamId?.trim() || undefined
  const resolvedIdentity = useMemo<ConversationIdentity>(
    () => ({ agentId, teamId }),
    [agentId, teamId],
  )
  const identityKey = conversationIdentityKey(resolvedIdentity)

  const [pendingMessage, setPendingMessage] = useState('')
  const [run, setRun] = useState<RunDetails | null>(null)
  const [events, setEvents] = useState<RunEvent[]>([])
  const [activity, setActivity] = useState<MemberActivity[]>([])
  const [loading, setLoading] = useState(true)
  const [sending, setSending] = useState(false)
  const [recovery, setRecovery] = useState<ConversationRecovery | null>(null)
  const pointer = useRef<Pointer>({ session: null, pending: null })
  const inFlight = useRef(false)
  const afterSequence = useRef(-1)
  const [unavailable, setUnavailable] = useState(false)
  const [reconnecting, setReconnecting] = useState(false)
  const [watch, setWatch] = useState<{ runId: string; firstRequestId: string; firstMessage?: string; verify?: boolean } | null>(null)

  const recheck = useCallback(() => {
    setUnavailable(false)
    afterSequence.current = -1
    setRun(null)
    setEvents([])
    setActivity([])
    setRecovery(null)
    setReconnecting(false)
    pointer.current = readPointer(resolvedIdentity, storage)
    const { session, pending } = pointer.current
    setPendingMessage(pending?.message ?? '')
    setLoading(Boolean(session))
    setWatch(session ? { runId: session.runId, firstRequestId: session.firstRequestId, firstMessage: session.firstMessage, verify: true } : null)
  }, [resolvedIdentity, storage])

  useEffect(recheck, [recheck])

  // Each accepted turn starts a new read cycle, even on a previously completed
  // run. Schedule only after the last read settles so slow polls cannot overlap.
  useEffect(() => {
    if (!watch) return
    let retryDelay = pollIntervalMs
    let cancelled = false
    const isCancelled = () => cancelled
    let timer: ReturnType<typeof setTimeout> | undefined
    const { runId } = watch
    let verify = watch.verify ? watch.firstRequestId : undefined
    async function refresh() {
      let delay = pollIntervalMs
      try {
        const [details, first] = await Promise.all([
          getRunDetails(runId),
          getRunEventPage(runId, verify !== undefined ? { conversation: { ...resolvedIdentity, firstRequestId: verify } } : eventOptions(afterSequence.current)),
        ])
        if (isCancelled()) return
        if (details.id !== runId) throw new UnverifiedConversation('Unexpected conversation run')
        verify = undefined
        setRun(details)
        let page = first
        while (!isCancelled()) {
          const { events, hasMore } = page
          if (events.some((event) => event.runId !== runId)) throw new UnverifiedConversation('Unexpected event source')
          const cursor = events.reduce((max, event) => Math.max(max, event.sequence), afterSequence.current)
          if (hasMore && cursor <= afterSequence.current) throw new Error('Conversation cursor stalled')
          afterSequence.current = cursor
          const messages = events.map(memberMessage).filter((message) => message !== null)
          const observations = events.map(memberActivity).filter((item) => item !== null)
          if (observations.length) {
            setActivity((previous) => {
              const byId = new Map(previous.map((item) => [item.id, item]))
              for (const item of observations) byId.set(item.id, item)
              return Array.from(byId.values()).sort((a, b) => a.sequence - b.sequence).slice(-200)
            })
          }
          if (messages.length) {
            setEvents((previous) => {
              const byId = new Map(previous.map((event) => [event.id, event]))
              for (const event of messages) byId.set(event.id, event)
              return Array.from(byId.values())
            })
          }
          if (!hasMore) break
          page = await getRunEventPage(runId, eventOptions(cursor))
        }
        if (isCancelled()) return
        setReconnecting(false)
        retryDelay = pollIntervalMs
        if (!ACTIVE_STATUSES.has(details.status)) return
      } catch (error) {
        if (isCancelled()) return
        if (needsConversationCheck(error)) {
          setWatch(null)
          setRun(null)
          setEvents([])
          setActivity([])
          setUnavailable(true)
          setReconnecting(false)
          return
        }
        setReconnecting(true)
        delay = retryDelay
        retryDelay = Math.min(retryDelay * 2, 30000)
      } finally {
        if (!isCancelled()) setLoading(false)
      }
      timer = setTimeout(() => void refresh(), delay)
    }
    void refresh()
    return () => {
      cancelled = true
      clearTimeout(timer)
    }
  }, [watch, pollIntervalMs, resolvedIdentity])

  const send = useCallback(
    async (rawMessage: string, reviewedProfileSnapshot?: string) => {
      const message = rawMessage.trim()
      if (!message || inFlight.current || unavailable || loading || reconnecting) return false
      setRecovery(null)
      const { session, pending } = pointer.current
      inFlight.current = true
      try {
        if (!samePointer(pointer.current, readPointer(resolvedIdentity, storage))) {
          throw new Error('This conversation changed in another tab. Reopen it before sending.')
        }
        const turn = prepareMemberTurn(message, pending, session ? undefined : reviewedProfileSnapshot)
        if (session) updateConversationSession(resolvedIdentity, { pendingTurn: turn }, storage)
        else writePendingStart(resolvedIdentity, turn, storage)
        const reservation = { session, pending: turn }
        pointer.current = reservation
        setPendingMessage(message)
        setSending(true)
        const started = await dispatchMemberTurn(resolvedIdentity, session, turn)
        // A late response must never replace another tab's run or clear its turn.
        if (!samePointer(reservation, readPointer(resolvedIdentity, storage))) {
          setRecovery({ operation: 'changed', message: 'Message accepted. Reopen the conversation to see the latest session.' })
          return true
        }
        if (started) {
          writeConversationSession({ ...createConversationSession(resolvedIdentity, started.id, turn.requestId), firstMessage: message }, storage)
          clearPendingStart(resolvedIdentity, storage)
          afterSequence.current = -1
          setEvents([])
          setActivity([])
          setRun(started)
          setWatch({ runId: started.id, firstRequestId: turn.requestId, firstMessage: message })
        } else if (session) {
          updateConversationSession(resolvedIdentity, { pendingTurn: undefined }, storage)
          setWatch({ runId: session.runId, firstRequestId: session.firstRequestId, firstMessage: session.firstMessage })
        }
        pointer.current = readPointer(resolvedIdentity, storage)
        setPendingMessage('')
        return true
      } catch (error) {
        if (session && needsConversationCheck(error)) {
          setWatch(null)
          setRun(null)
          setEvents([])
          setActivity([])
          setUnavailable(true)
          return false
        }
        setRecovery({
          operation: session ? 'continue' : 'start',
          message: error instanceof Error ? error.message : 'Could not send the message',
        })
        return false
      } finally {
        inFlight.current = false
        setSending(false)
      }
    },
    [resolvedIdentity, storage, unavailable, loading, reconnecting],
  )

  const end = useCallback(() => {
    if (inFlight.current) return
    if (!samePointer(pointer.current, readPointer(resolvedIdentity, storage))) {
      setRecovery({ operation: 'changed', message: 'This conversation changed in another tab. Reopen it before ending.' })
      return
    }
    setUnavailable(false)
    pointer.current = { session: null, pending: null }
    setPendingMessage('')
    setWatch(null)
    setReconnecting(false)
    setLoading(false)
    clearConversationSession(resolvedIdentity, storage)
    clearPendingStart(resolvedIdentity, storage)
    afterSequence.current = -1
    setRun(null)
    setEvents([])
    setActivity([])
    setRecovery(null)
  }, [resolvedIdentity, storage])

  return { identityKey, firstMessage: run ? watch?.firstMessage : undefined, firstRequestId: watch?.firstRequestId, unavailable, recheck, reconnecting, pendingMessage, run, events, activity, loading, sending, recovery, send, end }
}
