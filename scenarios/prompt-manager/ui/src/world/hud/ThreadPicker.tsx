import { useEffect, useRef, useState } from 'react'
import { Download, MessagesSquare, Plus, Trash2, X } from 'lucide-react'
import { useLocalProfile } from '@/components/account/localProfile'
import { listConversationThreads } from '@/lib/api/heartbeat'
import { verifySavedTarget } from '@/services/heartbeatService'
import { threadNameLimit } from '@/components/chat/conversationSession'
import { conversationKey, pendingWorldTurn, type Conversation, type ConversationMember, type WorldConversations } from '../data/conversations'

interface Thread {
  firstRequestId: string
  runId: string
  createdAt: string
  title?: string
  shelf?: string
  local?: boolean
  remote?: boolean
}

function sortedThreads(values: Iterable<Thread>) {
  return [...values].sort((a, b) => b.createdAt.localeCompare(a.createdAt))
}

export function ThreadPicker({ member, current, conversations }: {
  member: ConversationMember
  current?: Conversation
  conversations: WorldConversations
}) {
  const { profile } = useLocalProfile()
  const [open, setOpen] = useState(false)
  const [threads, setThreads] = useState<Thread[]>([])
  const [query, setQuery] = useState('')
  const [notice, setNotice] = useState('')
  const [failure, setFailure] = useState('')
  const [busy, setBusy] = useState(false)
  const cancel = useRef<AbortController | null>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const { id, teamId } = member
  const requestId = current?.requestId
  const pending = Boolean(current?.sending || pendingWorldTurn(current))
  const remote = profile?.kind === 'operator'
  useEffect(() => {
    if (!open) return
    const controller = new AbortController()
    const { signal } = controller
    cancel.current = controller
    setFailure('')
    setBusy(false)
    setQuery('')
    const saved = new Map<string, Thread>()
    try {
      for (const item of conversations.history({ id, teamId, name: member.name })) {
        saved.set(item.firstRequestId, { firstRequestId: item.firstRequestId, runId: item.runId, title: item.title, createdAt: item.updatedAt, shelf: item.shelf, local: true })
      }
    } catch {
      setFailure('Could not read saved threads on this device.')
    }
    setThreads(sortedThreads(saved.values()))
    setNotice(remote ? 'Checking server history…' : 'Saved in this browser')
    if (remote) void listConversationThreads(id, teamId, signal).then(response => {
      if (signal.aborted) return
      for (const item of response.threads) {
        if (item.agentId !== id || item.teamId !== (teamId ?? '') || !item.firstRequestId) throw new Error('Unexpected destination')
        if (item.firstRequestId === requestId) continue
        const local = saved.get(item.firstRequestId)
        if (local && local.runId !== item.runId) throw new Error('Conflicting destination')
        saved.set(item.firstRequestId, { ...item, title: local?.title, shelf: local?.shelf, local: Boolean(local), remote: true })
      }
      setThreads(sortedThreads(saved.values()))
      setNotice('Saved here and on this server')
    }).catch(() => { if (!signal.aborted) setNotice('Server history unavailable. Showing this browser only.') })
    return () => controller.abort()
  }, [open, conversations, id, teamId, member.name, requestId, remote])

  function close() {
    cancel.current?.abort()
    setOpen(false)
    trigger.current?.focus()
  }
  async function select(next?: Thread) {
    const controller = cancel.current
    if (!controller || busy || pending) return
    setBusy(true)
    setFailure('')
    try {
      if (next) await verifySavedTarget(next.runId, {
        agentId: id, teamId, firstRequestId: next.firstRequestId,
      }, AbortSignal.any([controller.signal, AbortSignal.timeout(10000)]))
      if (controller.signal.aborted) return
      if (!conversations.selectThread(member, requestId, next)) {
        setFailure('This chat changed. Reopen it before switching.')
        return
      }
      close()
    } catch {
      if (!controller.signal.aborted) setFailure('Could not open that thread. Your current chat is unchanged.')
    } finally {
      if (!controller.signal.aborted) setBusy(false)
    }
  }
  function removeLocal(thread: Thread) {
    if (busy || !conversations.removeLocalThread(member, thread.firstRequestId)) {
      setFailure('Could not remove that local copy. Reopen this chat and try again.')
      return
    }
    setFailure('')
    setThreads(list => {
      const next = list.flatMap(item => {
        if (item.firstRequestId !== thread.firstRequestId) return [item]
        return item.remote ? [{ ...item, local: false }] : []
      })
      return sortedThreads(next)
    })
    setNotice(thread.remote
      ? 'Removed this browser\'s local copy. Server history remains.'
      : 'Removed the local record from this browser.')
  }
  function exportThread() {
    if (!current) return
    const payload = {
      schema: 'prompt-manager.thread-export/v1',
      exportedAt: new Date().toISOString(),
      agent: { id: current.member.id, name: current.member.name, teamId: current.member.teamId ?? null },
      thread: {
        firstRequestId: current.requestId,
        runId: current.runId ?? null,
        title: current.title ?? null,
        shelf: current.shelf ?? null,
        firstMessage: current.firstMessage,
      },
      run: current.run ? {
        id: current.run.id,
        status: current.run.status,
        startedAt: current.run.startedAt ?? null,
        endedAt: current.run.endedAt ?? null,
        model: current.run.actualModel ?? null,
        tokensUsed: current.run.reportedSummary?.tokensUsed ?? null,
        costEstimate: current.run.reportedSummary?.costEstimate ?? null,
      } : null,
      messages: current.messages
        .filter(event => event.data.role === 'user' || event.data.role === 'assistant')
        .map(event => ({
          id: event.id,
          sequence: event.sequence,
          timestamp: event.timestamp,
          role: event.data.role,
          content: typeof event.data.content === 'string' ? event.data.content : '',
        })),
      activity: (current.activity ?? []).map(item => ({ id: item.id, label: item.label, timestamp: item.timestamp })),
    }
    const blob = new Blob([JSON.stringify(payload, null, 2)], { type: 'application/json' })
    const url = URL.createObjectURL(blob)
    const anchor = document.createElement('a')
    anchor.href = url
    anchor.download = `prompt-manager-thread-${(current.runId ?? current.requestId).slice(0, 36)}.json`
    anchor.click()
    window.setTimeout(() => URL.revokeObjectURL(url), 0)
    setNotice('Exported this thread as JSON.')
  }
  const term = query.trim().toLowerCase()
  const matches = threads.filter(item => !term ||
    [item.title, item.runId, item.firstRequestId].some(value => value?.toLowerCase().includes(term)))
  return <div className="pm-threads-menu">
    <button ref={trigger} type="button" className="pm-chat-threads" aria-expanded={open} onClick={() => open ? close() : setOpen(true)}>
      <MessagesSquare size={16} />Threads
    </button>
    {open && <section className="pm-threads" aria-label="Conversation threads" onKeyDown={event => {
      if (event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); close() }
    }}>
      <header><strong>Threads with {member.name}</strong><button type="button" aria-label="Close thread history" onClick={close}><X size={18} /></button></header>
      <p>{pending ? 'Resolve the unconfirmed message before switching.' : notice}</p>
      {failure && <p role="alert">{failure}</p>}
      {current && <button type="button" className="pm-new-thread" disabled={busy || pending || !current.run} onClick={() => void select()}>
        <Plus size={17} />New chat
      </button>}
      {current?.run && !current.unavailable && <form key={requestId} onSubmit={event => {
        event.preventDefault()
        const title = new FormData(event.currentTarget).get('title')
        if (typeof title !== 'string') return
        const key = conversationKey(member)
        if (conversations.getSnapshot()[key]?.requestId !== requestId || !conversations.organize(key, { title })) {
          setFailure('Could not save the name. Reopen this chat and try again.')
          return
        }
        close()
      }}>
        <label>Chat name on this device
          <input name="title" dir="auto" defaultValue={current.title} maxLength={threadNameLimit} placeholder="Untitled chat" />
        </label>
        <button type="submit" disabled={busy || current.sending}>Save</button>
      </form>}
      {current && <div className="pm-threads-tools">
        <button type="button" disabled={busy} onClick={exportThread}><Download size={14} />Export JSON</button>
      </div>}
      {threads.length > 0 && <input type="search" aria-label="Search thread names or IDs" placeholder="Find by name or ID"
        value={query} onChange={event => setQuery(event.target.value)} />}
      {threads.length > 0 && !matches.length && <p role="status">No matching threads.</p>}
      {!threads.length && <p>No other threads here yet.</p>}
      {matches.some(item => item.local) && <p className="pm-threads-note">Local removal forgets this browser&apos;s copy only. Server transcripts stay unchanged.</p>}
      {matches.map(item => <div key={item.firstRequestId} className="pm-thread-row">
        <button type="button" className="pm-thread-option" disabled={!item.runId || pending || busy}
          onClick={() => void select(item)}>
          <span>{item.title && <bdi>{item.title}</bdi>}
            {Number.isFinite(Date.parse(item.createdAt)) && <time dateTime={item.createdAt}>{new Date(item.createdAt).toLocaleString()}</time>}
            {item.shelf && ' · ' + item.shelf}
            {item.local && !item.remote && ' · This device'}
            <small>{item.runId ? 'Run · ' + item.runId : 'Awaiting confirmation · ' + item.firstRequestId}</small>
          </span>
        </button>
        {item.local && <button type="button" className="pm-thread-remove" disabled={busy}
          aria-label={`Remove local copy of ${item.title || item.runId}`} title="Remove local copy"
          onClick={() => removeLocal(item)}>
          <Trash2 size={14} />
        </button>}
      </div>)}
    </section>}
  </div>
}
