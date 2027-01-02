/**
 * ChatPanel - Simplified chat interface for agent conversations.
 *
 * Displays messages extracted from run events and provides input
 * for continuing the conversation.
 */

import { useState, useRef, useLayoutEffect, useMemo, type ReactNode } from 'react'
import { Send, Loader2, ArrowDown, Copy, Check } from 'lucide-react'
import './conversation.css'
import { useConversationDraft } from './useConversationDraft'
import { AgentPortrait, PortraitIcon } from './motion/AgentPortrait'
import type { RunDetails, RunEvent } from '@/services/heartbeatService'
import { StartReview, type PreviewStart } from './StartReview'
import { AgentOutput } from './AgentOutput'
import type { MemberActivity } from './memberActivity'

interface ChatMessage {
  id: string
  role: 'user' | 'assistant'
  content: string
  timestamp: Date
}

interface ConversationCheck {
  recheck: () => void
  forget?: () => void
}

function SavedConversationCheck({ recheck, forget }: ConversationCheck) {
  const [confirm, setConfirm] = useState(false)
  const [failed, setFailed] = useState(false)
  return (
    <div className="pm-transcript">
      <section className="pm-turn pm-check">
        <strong role="alert">We couldn’t verify this conversation.</strong>
        <p>Check that you’re using the right account and team. Checking again won’t send a message.</p>
        {!forget && <p>A message is still awaiting confirmation. It’s saved on this device.</p>}
        {failed && <p role="alert">Couldn’t remove the shortcut. Reload to check the saved conversation.</p>}
        {confirm && forget ? <>
          <p>Remove the saved shortcut on this device? The agent’s history will stay intact.</p>
          <button type="button" onClick={() => setConfirm(false)}>Keep shortcut</button>
          <button type="button" onClick={() => {
            try { forget() } catch { setFailed(true) }
          }}>Remove shortcut</button>
        </> : <>
          <button type="button" onClick={recheck}>Check again</button>
          {forget && <button type="button" onClick={() => setConfirm(true)}>Forget on this device…</button>}
        </>}
      </section>
    </div>
  )
}

interface ChatPanelProps {
  draftIdentity?: string
  handoff?: React.ReactNode
  check?: ConversationCheck
  onClose?: () => void
  stale?: boolean
  agentId?: string
  agentName?: string
  agentMeta?: string
  instanceLabel?: string
  headerActions?: ReactNode
  stampActions?: ReactNode
  composerActions?: ReactNode
  onReport?: () => void
  threadTitle?: string
  greeting?: string
  firstMessage?: string
  run: RunDetails | null
  events: RunEvent[]
  activity?: MemberActivity[]
  eventsLoading: boolean
  onContinue: (message: string) => Promise<boolean>
  /** Allow composing the first turn before a run exists (persona conversations). */
  canStart?: boolean
  teamId?: string
  previewStart?: PreviewStart
  onStart?: (message: string, reviewedProfileSnapshot?: string) => Promise<boolean>
  pendingMessage?: string
}

const pageSize = 60
const clock = new Intl.DateTimeFormat(undefined, { hour: '2-digit', minute: '2-digit' })

export function ChatPanel({
  check,
  draftIdentity,
  handoff,
  agentId,
  agentName = 'Agent',
  agentMeta,
  instanceLabel,
  headerActions,
  stampActions,
  composerActions,
  onReport,
  threadTitle,
  onClose,
  stale = false,
  greeting,
  firstMessage,
  run,
  events,
  activity: observations = [],
  eventsLoading,
  onContinue,
  canStart = false,
  onStart, teamId, previewStart,
  pendingMessage = '',
}: ChatPanelProps) {
  const { draft, edit, accepted, volatile } = useConversationDraft(draftIdentity, run?.id)
  const input = pendingMessage || draft
  const [review, setReview] = useState(false)
  const reviewing = !run && !pendingMessage && canStart && !!agentId && !!previewStart
  const [isSending, setIsSending] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [copiedMessage, setCopiedMessage] = useState<string | null>(null)
  const [copyError, setCopyError] = useState(false)
  const transcript = useRef<HTMLDivElement>(null)
  const [reading, setReading] = useState<{ start: number; seen: number } | null>(null)
  const previousHeight = useRef<number | null>(null)
  const textareaRef = useRef<HTMLTextAreaElement>(null)

  const messages = useMemo<ChatMessage[]>(() => {
    return events
      .filter((e) => e.eventType === 'message')
      .map((e) => {
        const rawRole = typeof e.data.role === 'string' ? e.data.role : ''
        const role = rawRole.toLowerCase()
        if (role !== 'user' && role !== 'assistant') return null
        const rawContent = typeof e.data.content === 'string' ? e.data.content : ''
        return {
          id: e.id,
          role,
          content: rawContent,
          timestamp: new Date(e.timestamp),
        }
      })
      .filter((m): m is ChatMessage => m !== null)
  }, [events])

  const isGenerating = run != null && ['running', 'pending', 'starting'].includes(run.status)
  const canContinue = !stale && run?.actions?.canContinue === true
  const working = !stale && !eventsLoading && run?.status === 'running'
  const activity = stale ? 'Reconnecting…' : eventsLoading ? 'Loading…'
    : working ? 'Working' : run?.status === 'pending' ? 'Queued'
      : run?.status === 'starting' ? 'Starting' : run ? (canContinue ? 'Ready for a follow-up' : 'Read only · ' + run.status)
        : 'New conversation'
  const canSend = run ? canContinue : canStart && onStart != null

  const showFirstMessage = firstMessage && messages[0]?.role !== 'user'
  const start = reading?.start ?? Math.max(0, messages.length - pageSize)
  const unread = reading ? Math.max(0, messages.length - reading.seen) : 0

  useLayoutEffect(() => {
    const box = transcript.current
    const field = textareaRef.current
    if (field) {
      field.style.height = 'auto'
      field.style.height = String(Math.min(field.scrollHeight, 180)) + 'px'
    }
    if (!box) return
    if (previousHeight.current !== null) {
      box.scrollTop += box.scrollHeight - previousHeight.current
      previousHeight.current = null
    } else if (!reading) {
      box.scrollTop = box.scrollHeight
    }
  }, [input, messages, reading, isGenerating, canSend])

  useLayoutEffect(() => {
    const box = transcript.current
    if (!box || reading || typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(() => {
      box.scrollTop = box.scrollHeight
    })
    observer.observe(box)
    return () => observer.disconnect()
  }, [reading])

  function trackPosition() {
    const box = transcript.current
    if (!box) return
    const atEnd = box.scrollHeight - box.clientHeight - box.scrollTop <= 12
    if (!atEnd && !reading) setReading({ start, seen: messages.length })
    if (atEnd && reading) setReading(null)
  }

  function showEarlier() {
    const box = transcript.current
    if (!box) return
    previousHeight.current = box.scrollHeight
    setReading({ start: Math.max(0, start - pageSize), seen: reading?.seen ?? messages.length })
  }

  const handleSend = async (profileKey?: string) => {
    const trimmed = input.trim()
    if (!canSend || !trimmed || isSending) return
    if (reviewing && !profileKey) {
      setReview(true)
      return
    }
    setReview(false)
    setIsSending(true)
    setError(null)
    try {
      const sent = run ? await onContinue(trimmed) : profileKey ? await onStart?.(trimmed, profileKey) : await onStart?.(trimmed)
      if (sent) accepted(trimmed)
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to send message')
    } finally {
      setIsSending(false)
    }
  }

  const copyMessage = async (message: ChatMessage) => {
    try {
      await navigator.clipboard.writeText(message.content)
      setCopiedMessage(message.id)
      setCopyError(false)
    } catch {
      setCopyError(true)
    }
  }

  const handleKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
      e.preventDefault()
      void handleSend()
    }
  }

  const header = (
    <div className="pm-agent-bar">
      <AgentPortrait agentId={agentId} working={working} stale={Boolean(check) || stale || eventsLoading} />
      <div className="pm-agent-identity">
        <strong>{agentName}{agentMeta && <span className="pm-agent-meta"> · {agentMeta}</span>}</strong>
        <span className="pm-agent-subline">
          <span role="status" className="pm-agent-status" data-working={working}>{check ? 'Conversation paused' : activity}</span>
          {instanceLabel && <span className="pm-agent-instance"> · {instanceLabel}</span>}
        </span>
      </div>
      <div className="pm-agent-bar-actions">
        {onReport && <button type="button" className="pm-chat-report" onClick={onReport}>Report</button>}
        {headerActions}
        {onClose && <button type="button" className="pm-agent-close" aria-label="Close conversation" onClick={onClose}>×</button>}
      </div>
    </div>
  )
  if (check) return <div className="pm-conversation">{header}<SavedConversationCheck {...check} /></div>

  if (review && reviewing) return <div className="pm-conversation">
    {header}
    <StartReview agentId={agentId} teamId={teamId} preview={previewStart} message={input.trim()}
      cancel={() => {
        setReview(false)
        requestAnimationFrame(() => textareaRef.current?.focus())
      }}
      confirm={key => void handleSend(key)} />
  </div>

  return (
    <div className="pm-conversation">
      {header}
      {run && <details className="pm-activity" data-testid="conversation-activity">
        <summary className="cursor-pointer">Activity · {observations.length} observed</summary>
        <p>Recent run events; details may be incomplete.</p>
        {observations.length === 0 ? <p>No activity reported yet.</p> : <ol>
          {observations.map((item) => {
            const time = new Date(item.timestamp)
            return <li key={item.id}>{item.label}{Number.isFinite(time.getTime()) && <> · <time dateTime={time.toISOString()}>{clock.format(time)}</time></>}</li>
          })}
        </ol>}
      </details>}
      <div className="pm-history">
        <div ref={transcript} className="pm-transcript" role="region" aria-label="Conversation history"
          tabIndex={0} onScroll={trackPosition}>
          {run && !eventsLoading && <div className="pm-chat-stamp">
            <span>{threadTitle || 'Conversation'}</span>
            {stampActions && <div className="pm-chat-stamp-actions">{stampActions}</div>}
          </div>}
          {run && !eventsLoading && <div className="pm-transcript-heading">
            <span>CONVERSATION</span>
            <span>{messages.length + (showFirstMessage ? 1 : 0)} {messages.length + (showFirstMessage ? 1 : 0) === 1 ? 'message' : 'messages'}{start > 0 ? ' · showing recent' : ''}</span>
          </div>}
          {!run && !messages.length && !eventsLoading && <div className="pm-conversation-welcome">
            <span className="pm-conversation-welcome-avatar"><PortraitIcon agentId={agentId} /></span>
            <p className="pm-conversation-welcome-label">NEW CONVERSATION</p>
            <h2>Start something with {agentName}</h2>
            <p>{greeting || `Share what you’d like to work on. ${agentName} will have the context of this conversation as you go.`}</p>
          </div>}
          {start === 0 && showFirstMessage && (
            <div className="pm-message" data-author="user">
              <article className="pm-turn" data-author="user">
                <header><strong>You</strong></header>
                <p dir="auto">{firstMessage}</p>
              </article>
            </div>
          )}
          {start > 0 && <button type="button" className="pm-earlier" onClick={showEarlier}>Show earlier messages</button>}
          {eventsLoading && !messages.length && <p role="status">Loading messages…</p>}
          {messages.slice(start).map((msg) => (
            <div key={msg.id} className="pm-message" data-author={msg.role}>
              {msg.role === 'assistant' && <span className="pm-message-avatar" aria-hidden="true"><PortraitIcon agentId={agentId} /></span>}
              <article className="pm-turn" data-author={msg.role}>
              <header>
                <strong>{msg.role === 'user' ? 'You' : agentName}</strong>
                {Number.isFinite(msg.timestamp.getTime()) && (
                  <time dateTime={msg.timestamp.toISOString()}>{clock.format(msg.timestamp)}</time>
                )}
              </header>
              {msg.role === 'assistant' ? <AgentOutput text={msg.content} /> : <p dir="auto">{msg.content}</p>}
              {msg.role === 'assistant' && <button type="button" className="pm-copy-message"
                onClick={() => void copyMessage(msg)} aria-label={copiedMessage === msg.id ? 'Copied response' : 'Copy response'}>
                {copiedMessage === msg.id ? <Check size={14} aria-hidden="true" /> : <Copy size={14} aria-hidden="true" />}
                {copiedMessage === msg.id ? 'Copied' : 'Copy'}
              </button>}
              </article>
            </div>
          ))}
          {working && <div className="pm-message pm-thinking" role="status">
            <span className="pm-message-avatar" aria-hidden="true"><PortraitIcon agentId={agentId} /></span>
            <span><span className="pm-thinking-dots" aria-hidden="true"><i /><i /><i /></span>{agentName} is working</span>
          </div>}
        </div>
        {reading && (
          <button type="button" className="pm-live" onClick={() => {
            setReading(null)
            transcript.current?.focus({ preventScroll: true })
          }}>
            <ArrowDown size={16} aria-hidden="true" /> Jump to live
            {unread > 0 && <span aria-live="polite">{unread} new</span>}
          </button>
        )}
      </div>
      {copyError && <p role="alert">Couldn’t copy the response. Select the text to copy it.</p>}
      {error && <p role="alert">{error}</p>}
      {(canSend || isGenerating) && (
        <div className="pm-compose">
          {volatile && draft && <p role="status">Keep this view open. Your draft can’t be saved in this tab.</p>}
          {pendingMessage && !isSending && (
            <p role="status">Delivery unconfirmed. Retry this message before sending another.</p>
          )}
          <textarea
            ref={textareaRef}
            value={input}
            readOnly={Boolean(pendingMessage)}
            onChange={(e) => edit(e.target.value)}
            onKeyDown={handleKeyDown}
            aria-label={'Message ' + agentName}
            placeholder={canSend ? 'Message ' + agentName + '…' : 'Draft a follow-up…'}
            disabled={isSending}
            rows={1}
          />
          <div className="pm-compose-tools">
            {composerActions}
            <small className={reviewing ? 'pm-compose-charge' : undefined}>{reviewing ? 'Enter to review · Provider charges may apply' : canSend ? 'Enter to send · Shift + Enter for a new line' : 'Wait for the agent to finish before sending.'}</small>
            <button type="button" className="pm-compose-send" onClick={() => void handleSend()} disabled={!canSend || isSending || !input.trim()}
              aria-label={pendingMessage ? 'Retry message' : reviewing ? 'Review message' : 'Send message'}>
              {isSending ? <Loader2 size={18} /> : <Send size={18} />}
            </button>
          </div>
        </div>
      )}
      {!stale && !eventsLoading && handoff}
    </div>
  )
}
