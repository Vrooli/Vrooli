import { PlanAccess } from '@/components/account/PlanAccess'
import { LocalAccount } from '@/components/account/LocalAccount'
import { useLocalProfile } from '@/components/account/localProfile'
import { ThreadPicker } from './ThreadPicker'
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import {
  Activity as ActivityIcon,
  Archive,
  ArchiveRestore,
  ArrowLeft,
  ArrowRight,
  Compass,
  Layers,
  MessageCircle,
  Pin,
  PinOff,
  Plus,
  Search,
} from 'lucide-react'
import { Dialog } from '@vrooli/react-component-library/Dialog/1'
import { PortraitIcon } from '@/components/chat/motion/AgentPortrait'
import type { ChatShelf } from '@/components/chat/conversationSession'
import type { WorldRoster } from '../data/roster'
import { hasUnread, type Conversation, type ConversationSnapshot, type WorldConversations } from '../data/conversations'
import { chatDestinations, matchingMessage } from '../data/chatDestinations'
import { ConversationPanel } from './ConversationPanel'
import { useWorldTheme } from '@/worlds/worldTheme'
import './agentChats.css'


export interface ChatAccountReturn {
  scope: string
  key: string
  requestId: string
  runId: string
}

function latestPreview(chat: Conversation | undefined) {
  if (!chat?.run || chat.run.id !== chat.runId || chat.unavailable) return
  for (let i = chat.messages.length - 1; i >= 0; i--) {
    const text = chat.messages[i]?.data.content
    if (typeof text === 'string' && text.trim()) return text.trim().replace(/\s+/g, ' ').slice(0, 110)
  }
}

function shortTime(ms: number) {
  const date = new Date(ms)
  const now = new Date()
  const day = (value: Date) => value.toLocaleDateString(undefined, { year: 'numeric', month: 'short', day: 'numeric' })
  if (day(date) === day(now)) return date.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })
  const yesterday = new Date(now)
  yesterday.setDate(now.getDate() - 1)
  if (day(date) === day(yesterday)) return 'Yesterday'
  if (now.getTime() - date.getTime() < 7 * 24 * 60 * 60 * 1000) return date.toLocaleDateString(undefined, { weekday: 'short' })
  return date.toLocaleDateString(undefined, { month: 'short', day: 'numeric' })
}

export function AgentChats({ roster, conversations, snapshot, selection, onSelect, accountReturn, onAccount, onReport, embedded, inspector }: {
  embedded?: boolean
  inspector?: ReactNode
  onReport?: (runId: string, requestId: string) => void
  accountReturn?: ChatAccountReturn
  onAccount?: (target: ChatAccountReturn) => void
  roster: WorldRoster
  conversations: WorldConversations
  snapshot: ConversationSnapshot
  selection: string
  onSelect: (key: string | null) => void
}) {
  const { profile } = useLocalProfile()
  const theme = useWorldTheme()
  const back = useRef<HTMLButtonElement>(null)
  const chats = useRef<HTMLDivElement>(null)
  useEffect(() => { if (accountReturn) back.current?.focus() }, [accountReturn])
  const origin = useRef<HTMLElement | null>(null)
  const [search, setSearch] = useState('')
  const [archive, setArchive] = useState(false)
  const [unreadOnly, setUnreadOnly] = useState(false)
  const [failed, setFailed] = useState('')
  const destinations = useMemo(() => chatDestinations(roster), [roster])
  useEffect(() => {
    conversations.discover([...destinations.values()].map(item => item.member))
  }, [conversations, destinations])
  const active = destinations.get(selection)
  const current = snapshot[selection] as Conversation | undefined
  const pinned = current?.shelf === 'pinned'
  const archived = current?.shelf === 'archived'
  const sameOperator = accountReturn?.scope === profile?.scope
  const canResume = accountReturn && sameOperator && active && selection === accountReturn.key &&
    current?.requestId === accountReturn.requestId && current.runId === accountReturn.runId
  const runId = current?.run?.id
  const showAccount = onAccount && profile && current && runId ? () => {
    origin.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
    onAccount({ scope: profile.scope, key: selection, requestId: current.requestId, runId })
  } : undefined
  const close = () => {
    if (!accountReturn) return onSelect(null)
    onSelect(canResume ? selection : '')
    requestAnimationFrame(() => {
      const button = origin.current
      if (button?.isConnected && button.getClientRects().length) button.focus()
      else chats.current?.querySelector<HTMLElement>('.pm-search input')?.focus()
    })
  }
  const choose = (key: string) => { setFailed(''); onSelect(key) }
  function organize(shelf?: ChatShelf) {
    if (!conversations.organize(selection, { shelf })) {
      setFailed('Could not save this change. Reopen the chat and try again.')
      return
    }
    setFailed('')
    if (shelf === 'archived' || archived) {
      setArchive(shelf === 'archived')
      setSearch('')
    }
  }
  const unreadTotal = [...destinations.keys()].filter(key => {
    const chat = snapshot[key]
    return (chat?.shelf === 'archived') === archive && hasUnread(chat)
  }).length
  const rows = useMemo(() => {
    const labels = new Map<string, number>()
    const query = search.toLowerCase().trim()
    const matches = [...destinations].flatMap(([key, { member, team }]) => {
      const label = JSON.stringify([member.name, team])
      labels.set(label, (labels.get(label) ?? 0) + 1)
      const chat = snapshot[key]
      if ((chat?.shelf === 'archived') !== archive || (unreadOnly && !hasUnread(chat))) return []
      const matching = matchingMessage(chat, query)
      const preview = matching ?? (!query ? latestPreview(chat) : undefined)
      if (!matching && !preview && ![member.name, member.id, team, member.teamId, chat?.title].some(value => value?.toLowerCase().includes(query))) return []
      const timestamp = chat?.messages[chat.messages.length - 1]?.timestamp || chat?.run?.startedAt
      return [{ key, member, team, label, preview, chat, unread: hasUnread(chat),
        time: timestamp ? Date.parse(timestamp) || 0 : 0,
        group: chat?.shelf === 'pinned' ? 0 : chat ? 1 : 2 }]
    })
    matches.sort((a, b) => a.group - b.group || Number(b.unread) - Number(a.unread) ||
      b.time - a.time || a.member.name.localeCompare(b.member.name))
    return matches.map(row => ({ ...row, duplicate: (labels.get(row.label) ?? 0) > 1 }))
  }, [destinations, search, snapshot, archive, unreadOnly])

  const recent = rows.filter(row => row.chat?.run && !row.chat.unavailable).slice(0, 3)
  const unreadCount = rows.filter(row => row.unread).length

  function startNew() {
    setFailed('')
    if (!active) {
      const first = rows[0]
      if (first) choose(first.key)
      return
    }
    if (!current?.run) {
      chats.current?.querySelector<HTMLTextAreaElement>('.pm-open-chat textarea')?.focus()
      return
    }
    if (!conversations.selectThread(active.member, current.requestId, undefined)) {
      setFailed('Resolve the unconfirmed message before starting another chat.')
      return
    }
    requestAnimationFrame(() => chats.current?.querySelector<HTMLTextAreaElement>('.pm-open-chat textarea')?.focus())
  }

  const body = <>
    {!embedded && accountReturn && <div className="pm-chat-account">
      <button type="button" ref={back} onClick={close}>
        <ArrowLeft size={18} />{canResume ? 'Back to chat' : 'All chats'}
      </button>
      {canResume ? <div className="pm-return-destination">
        <PortraitIcon agentId={active.member.id} />
        <div>
          <strong>{active.member.name}</strong>
          <span>{active.team}</span>
          {current.run && current.title && <bdi>{current.title}</bdi>}
        </div>
      </div> : <p role="status">The profile or conversation changed. Choose a chat to continue.</p>}
      {sameOperator && (profile?.kind === 'operator' ? <PlanAccess /> : <LocalAccount />)}
    </div>}
    <div className="pm-chats" ref={chats} hidden={Boolean(accountReturn)} data-selected={Boolean(active)}>
      <aside className="pm-chat-shelf" aria-label="Chats">
        <div className="pm-browse">
          <strong>{archive ? 'Archive' : 'Chats'}</strong>
          <button type="button" className="pm-new-chat" onClick={startNew} title="New conversation">
            <Plus size={17} />New
          </button>
        </div>
        <label className="pm-search"><Search size={18} />
          <input type="search" aria-label="Search agents, teams and loaded messages" placeholder="Search conversations" value={search}
            onChange={event => setSearch(event.target.value)} />
        </label>
        <div className="pm-shelf-toolbar">
          <span className="pm-shelf-caption">{archive ? 'Archived' : 'Recent'}</span>
          <button type="button" className="pm-archive-toggle" onClick={() => { setArchive(!archive); setSearch(''); setUnreadOnly(false) }}>
            {archive ? <ArrowLeft size={15} /> : <Archive size={15} />}{archive ? 'Show recent' : 'Archive'}
          </button>
        </div>
        {!archive && <div className="pm-chat-filters" role="group" aria-label="Filter conversations">
          <button type="button" aria-pressed={!unreadOnly} onClick={() => setUnreadOnly(false)}>All</button>
          <button type="button" aria-pressed={unreadOnly} onClick={() => setUnreadOnly(true)}>Unread <span>{unreadTotal}</span></button>
        </div>}
        {selection && !active && <p role="alert">That agent is no longer available. Choose another chat.</p>}
        {!rows.length && <p role="status">{search.trim() ? 'No matches in agents, teams, current chat names or loaded messages.' : unreadOnly ? 'You’re all caught up. No unread replies.' : archive ? 'No archived chats.' : 'No agents available for chat.'}</p>}
        {rows.length > 0 && (unreadCount > 0 || Boolean(search.trim()) || unreadOnly) && <div className="pm-shelf-summary" aria-live="polite">
          {unreadCount > 0 && <span>{unreadCount} new {unreadCount === 1 ? 'reply' : 'replies'}</span>}
          {search.trim() && <span>{rows.length} matching</span>}
        </div>}
        <ul aria-label="Chat destinations">
          {rows.map(({ key, member, team, duplicate, chat, unread, preview, group, time }, i) => <li key={key}>
            {rows[i - 1]?.group !== group && <h3>{archive ? 'Archived' : ['Pinned', 'Recent', 'Agents'][group]}</h3>}
            <button type="button" aria-current={key === selection ? 'true' : undefined} onClick={() => choose(key)}>
              <PortraitIcon agentId={member.id} />
              <span className="pm-thread-copy">
                <span className="pm-thread-head">
                  <strong>{member.name}</strong>
                  {time > 0 && <time className="pm-chat-time" dateTime={new Date(time).toISOString()}>{shortTime(time)}</time>}
                </span>
                <small className="pm-thread-title">{chat?.title || team}</small>
                {chat?.title && <small className="pm-chat-team">{team}</small>}
                {duplicate && <small>{member.id} · {member.teamId ?? 'Independent'}</small>}
                {preview && <span dir="auto">{preview}</span>}
                {chat?.unavailable && <small>Check access</small>}
              </span>
              {unread && <span className="pm-unread" aria-label="New reply" role="img" />}
            </button>
          </li>)}
        </ul>
        <Link className="pm-connect-agent" to="/connect"><Compass size={16} />Connect an agent</Link>
      </aside>
      {!active && <div className="pm-chat-welcome">
        <div className="pm-welcome-inner">
          <div className="pm-chat-welcome-icon"><MessageCircle size={30} strokeWidth={1.8} /></div>
          <p className="pm-chat-eyebrow">YOUR AGENTS, ONE PLACE</p>
          <h2>{archive ? 'Your archived chats' : 'Pick up a conversation'}</h2>
          <p>{archive ? 'Open an archived conversation to review it or restore it to your inbox.' : 'Choose an agent to see your conversation, follow their work, or start something new together.'}</p>
          {recent.length > 0 && <section className="pm-welcome-recent" aria-label={archive ? 'Archived conversations' : 'Recent conversations'}>
            <div className="pm-welcome-recent-heading"><strong>{archive ? 'Archived conversations' : 'Continue where you left off'}</strong><span>{recent.length} shown</span></div>
            {recent.map(({ key, member, team, chat, preview, unread }) => <button type="button" key={key} onClick={() => choose(key)}>
              <PortraitIcon agentId={member.id} />
              <span className="pm-welcome-recent-copy"><strong>{member.name}{unread && <i aria-label="New reply" />}</strong>
                <small>{chat?.title ? `${chat.title} · ${team}` : team}</small>
                {preview && <span dir="auto">{preview}</span>}
              </span>
              <ArrowRight size={18} aria-hidden="true" />
            </button>)}
          </section>}
          {!recent.length && <span className="pm-welcome-count">{rows.length} {archive ? 'archived' : 'available'} {rows.length === 1 ? 'chat' : 'chats'}</span>}
        </div>
      </div>}
      {active && (!accountReturn || sameOperator) && <div className="pm-open-chat">
        {failed && <p className="pm-chats-error" role="alert">{failed}</p>}
        <div className="min-h-0 flex-1">
          <ConversationPanel
            key={selection}
            member={active.member}
            conversations={conversations}
            onReport={onReport && current && runId && !current.sending ? () => onReport(runId, current.requestId) : undefined}
            obscured={Boolean(accountReturn)}
            docked
            preview={false}
            onClose={close}
            agentMeta={active.team}
            instanceLabel={runId ? [current.run?.actualModel || 'Local', runId.slice(0, 8)].join(' · ') : 'Local'}
            headerActions={<>
              <button type="button" className="pm-chat-back" onClick={() => choose('')}><ArrowLeft size={16} />All chats</button>
              <ThreadPicker key={selection} member={active.member} current={current} conversations={conversations} />
              {runId && !current.unavailable && <Link className="pm-chat-watch" to={`/activity?run=${encodeURIComponent(runId)}`}><ActivityIcon size={16} />Watch</Link>}
              {showAccount && <button type="button" onClick={showAccount}>Account</button>}
            </>}
            stampActions={current?.run && !current.unavailable ? <>
              {!archived && <button type="button" disabled={current.sending} onClick={() => organize(pinned ? undefined : 'pinned')}>
                {pinned ? <PinOff size={14} /> : <Pin size={14} />}{pinned ? 'Unpin' : 'Pin'}
              </button>}
              <button type="button" disabled={current.sending} onClick={() => organize(archived ? undefined : 'archived')}>
                {archived ? <ArchiveRestore size={14} /> : <Archive size={14} />}{archived ? 'Restore' : 'Archive'}
              </button>
            </> : undefined}
            composerActions={<Link className="pm-compose-context"
              to={`/agents/${encodeURIComponent(active.member.id)}/profile?${new URLSearchParams({ ...(active.member.teamId ? { team: active.member.teamId } : {}), panel: 'Context' }).toString()}`}>
              <Layers size={15} />Context
            </Link>}
          />
        </div>
      </div>}
      {embedded && inspector && active && <aside className="pm-chat-inspector" aria-label="Run inspector">{inspector}</aside>}
    </div>
  </>
  if (embedded) return <div className="pm-chats-embedded">{body}</div>
  return <Dialog open onClose={close} title={accountReturn ? 'Account and plan' : active?.team ?? (archive ? 'Archived chats' : 'Chats')} fullScreenMobile closeLabel={accountReturn ? 'Close account' : 'Close conversation'}
    panelClassName="pm-chat-dialog" contentClassName="pm-chat-body"><div className="pm-worlds-portal h-full" data-world={theme}>{body}</div></Dialog>
}
