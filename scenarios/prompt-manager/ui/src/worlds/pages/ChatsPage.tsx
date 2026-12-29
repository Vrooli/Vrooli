import { Suspense, lazy, useEffect, useMemo, useState, useSyncExternalStore } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { Link } from 'react-router-dom'
import { Activity, BookOpen, Check, ChevronRight, FileText, Radio, User, Wallet } from 'lucide-react'
import { PageFrame } from '../PageFrame'
import { useWorldTheme } from '../worldTheme'
import { useLocalProfile } from '@/components/account/localProfile'
import { useWorldRoster } from '@/world/data/roster'
import { chatDestinations } from '@/world/data/chatDestinations'
import { createWorldConversations, conversationKey, hasUnread, type Conversation, type ConversationSnapshot } from '@/world/data/conversations'
import { runDetailPath, agentProfilePath } from '@/app/routes/route-paths'
import { PortraitIcon } from '@/components/chat/motion/AgentPortrait'
import { formatDuration } from '@/world/hud/format'
import { addPersonalTask } from '@/world/data/personalTasks'
import meadow from '@/assets/islands/meadow.webp'
import orbit from '@/assets/islands/orbit.webp'

const AgentChats = lazy(() => import('@/world/hud/AgentChats').then(module => ({ default: module.AgentChats })))

function statusLabel(status: string) {
  if (status === 'needs_review') return 'Needs you'
  if (status === 'approval_pending') return 'Waiting for review'
  if (status === 'running') return 'Working'
  if (status === 'starting') return 'Starting'
  if (status === 'pending') return 'Queued'
  if (status === 'completed') return 'Completed'
  if (status === 'failed') return 'Failed'
  return status.replace(/_/g, ' ')
}

function elapsedLabel(run: { startedAt?: string; endedAt?: string }) {
  const start = Date.parse(run.startedAt ?? '')
  if (!Number.isFinite(start)) return '—'
  const end = Date.parse(run.endedAt ?? '')
  const seconds = Math.max(0, ((Number.isFinite(end) ? end : Date.now()) - start) / 1000)
  return formatDuration(seconds)
}

export default function ChatsPage() {
  const { profile, error } = useLocalProfile()
  const navigate = useNavigate()
  const roster = useWorldRoster({ includeGraph: false, includeEffort: false })
  const [params, setParams] = useSearchParams()
  const theme = useWorldTheme()
  const [taskNotice, setTaskNotice] = useState('')
  const agentParam = params.get('agent') ?? ''
  const teamParam = params.get('team') ?? undefined
  const keyParam = params.get('c') ?? ''

  const conversations = useMemo(
    () => createWorldConversations(undefined, () => {
      if (!profile) throw new Error('Local profile unavailable')
      return profile.storage
    }),
    [profile],
  )
  const snapshot: ConversationSnapshot = useSyncExternalStore(conversations.subscribe, conversations.getSnapshot)
  const destinations = useMemo(() => chatDestinations(roster), [roster])

  useEffect(() => {
    conversations.discover([...destinations.values()].map(item => item.member))
  }, [conversations, destinations])

  const selection = useMemo(() => {
    if (keyParam && destinations.has(keyParam)) return keyParam
    if (!agentParam) return ''
    const exact = destinations.get(conversationKey({ id: agentParam, teamId: teamParam }))
    if (exact) return conversationKey(exact.member)
    for (const [key, { member }] of destinations) {
      if (member.id === agentParam && (!teamParam || member.teamId === teamParam)) return key
    }
    return ''
  }, [agentParam, teamParam, keyParam, destinations])

  useEffect(() => {
    if (selection) conversations.open(destinations.get(selection)?.member ?? { id: '', name: '' })
  }, [conversations, destinations, selection])

  useEffect(() => { setTaskNotice('') }, [selection])

  useEffect(() => {
    let timer: ReturnType<typeof setTimeout> | undefined
    let cancelled = false
    const tick = async () => {
      if (!document.hidden) await conversations.tick(selection || undefined)
      if (!cancelled) timer = setTimeout(() => void tick(), 4000)
    }
    timer = setTimeout(() => void tick(), 1500)
    return () => { cancelled = true; if (timer) clearTimeout(timer) }
  }, [conversations, selection])

  const setSelection = (key: string | null) => {
    const next = new URLSearchParams(params)
    if (!key) {
      next.delete('agent'); next.delete('team'); next.delete('c')
    } else {
      const target = destinations.get(key)
      if (target) {
        next.delete('c')
        next.set('agent', target.member.id)
        if (target.member.teamId) next.set('team', target.member.teamId)
        else next.delete('team')
      }
    }
    setParams(next, { replace: true })
  }

  const active = selection ? destinations.get(selection) : undefined
  const current = selection ? snapshot[selection] as Conversation | undefined : undefined
  const unread = [...destinations.keys()].filter(key => hasUnread(snapshot[key])).length
  const run = current?.run
  const runId = current?.runId
  const waiting = run && ['needs_review', 'approval_pending'].includes(run.status)
  const latestActivity = current?.activity?.[current.activity.length - 1]?.label
  const observedSteps = useMemo(() => (current?.activity ?? []).slice(-4), [current?.activity])
  const lastAssistantMessage = useMemo(() => {
    for (let index = (current?.messages.length ?? 0) - 1; index >= 0; index--) {
      const message = current?.messages[index]
      if (message?.data.role === 'assistant' && typeof message.data.content === 'string' && message.data.content.trim()) {
        return message.data.content.trim()
      }
    }
    return ''
  }, [current?.messages])
  const chatLink = active ? `/chats?${new URLSearchParams({
    agent: active.member.id,
    ...(active.member.teamId ? { team: active.member.teamId } : {}),
  }).toString()}` : '/chats'
  const saveAsTask = () => {
    if (!profile || !active) return
    const title = lastAssistantMessage
      ? lastAssistantMessage.replace(/\s+/g, ' ').slice(0, 120)
      : `Follow up with ${active.member.name}`
    try {
      addPersonalTask(profile, {
        title,
        origin: [active.member.name, active.team].filter(Boolean).join(' · '),
        href: chatLink,
        agentId: active.member.id,
      })
      setTaskNotice('Saved to personal tasks.')
    } catch (failure) {
      setTaskNotice(failure instanceof Error ? failure.message : 'Could not save this task on this device.')
    }
  }
  const contextHref = active ? `/agents/${encodeURIComponent(active.member.id)}/profile?${new URLSearchParams({
    ...(active.member.teamId ? { team: active.member.teamId } : {}), panel: 'Context',
  }).toString()}` : '/profile'

  const inspector = active ? (
    <>
      <div className="pm-inspector-banner">
        <img src={theme === 'orbit' ? orbit : meadow} alt="" />
        <PortraitIcon agentId={active.member.id} />
      </div>
      <div>
        <span className="pm-inspector-eyebrow">
          {runId ? `Run ${runId.slice(0, 6)} · ${statusLabel(run?.status ?? '')}` : 'Conversation'}
        </span>
        <h2>{current?.title || active.team || active.member.name}</h2>
        <p className="pm-inspector-sub">{active.member.name}{active.team ? ` · ${active.team}` : ''}</p>
      </div>
      {run ? (
        <dl>
          <div><dt>Elapsed</dt><dd>{elapsedLabel(run)}</dd></div>
          <div><dt>Tokens</dt><dd>{run.reportedSummary?.tokensUsed?.toLocaleString() ?? '—'}</dd></div>
          <div><dt>Model</dt><dd>{run.actualModel || 'Local'}</dd></div>
        </dl>
      ) : <div className="pm-inspector-state">No run yet. Send a first message to start work with this agent.</div>}
      {current?.unavailable ? (
        <div className="pm-inspector-state">This conversation needs access checked before it can continue.</div>
      ) : current?.sending ? (
        <div className="pm-inspector-state">Sending your message…</div>
      ) : run ? (
        observedSteps.length > 0 ? (
          <ul className="pm-inspector-steps" aria-label="Observed run activity">
            {observedSteps.map((step, index) => (
              <li key={step.id} data-done={index < observedSteps.length - 1 || run.status === 'completed' || undefined}
                data-current={index === observedSteps.length - 1 && !['completed', 'failed'].includes(run.status) || undefined}>
                {index === observedSteps.length - 1 && !['completed', 'failed'].includes(run.status)
                  ? <Radio size={16} /> : <Check size={16} />}
                {step.label}
                <small>{Number.isFinite(Date.parse(step.timestamp)) ? new Date(step.timestamp).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' }) : ''}</small>
              </li>
            ))}
            <li data-current={waiting || undefined}>{waiting ? <Radio size={16} /> : <FileText size={16} />}{waiting ? 'Waiting for you' : statusLabel(run.status)}</li>
          </ul>
        ) : (
          <ul className="pm-inspector-steps" aria-label="Run progress">
            <li data-done="true"><Check size={16} />Started run</li>
            <li data-current="true"><Radio size={16} />{latestActivity || (waiting ? 'Waiting for you' : statusLabel(run.status))}</li>
            <li data-done={run.status === 'completed' || undefined}><FileText size={16} />{run.status === 'completed' ? 'Output ready to review' : 'Review output'}</li>
          </ul>
        )
      ) : (
        <ul className="pm-inspector-steps" aria-label="Conversation setup">
          <li data-done="true"><Check size={16} />Agent and team selected</li>
          <li data-current="true"><Radio size={16} />Choose what to work on</li>
          <li><FileText size={16} />Review the result</li>
        </ul>
      )}
      {runId && !current.unavailable && (
        <Link className="pm-inspector-file" to={`/activity?run=${encodeURIComponent(runId)}`}>
          <FileText size={16} />
          <span>
            <strong>Open run report</strong>
            <small>Evidence, output and reported usage</small>
          </span>
          <ChevronRight size={15} />
        </Link>
      )}
      {profile && (
        <div className="pm-inspector-task">
          <button type="button" className="pm-worlds-button" data-variant="quiet" onClick={saveAsTask}>
            <FileText size={16} />Save reply as task
          </button>
          {taskNotice && (
            <p role="status">
              {taskNotice}
              {taskNotice === 'Saved to personal tasks.' && <> <Link to="/tasks">Open Tasks</Link></>}
            </p>
          )}
        </div>
      )}
      <div className="pm-inspector-links">
        <Link to={agentProfilePath(active.member.id, active.member.teamId)}>
          <User />Profile<ChevronRight />
        </Link>
        <Link to={contextHref}>
          <BookOpen />Context<ChevronRight />
        </Link>
        {runId && !current.unavailable && (
          <Link to={runDetailPath(runId)} state={{ workScope: profile?.scope }}>
            <Activity />Execution history<ChevronRight />
          </Link>
        )}
        <button type="button" onClick={() => {
          try {
            sessionStorage.setItem('prompt-manager.account-return', JSON.stringify({
              href: `/chats?${new URLSearchParams({
                agent: active.member.id,
                ...(active.member.teamId ? { team: active.member.teamId } : {}),
              }).toString()}`,
              label: active.member.name,
            }))
          } catch { /* A missing return shortcut must not block Account. */ }
          navigate('/account')
        }}>
          <Wallet />Account and plan<ChevronRight />
        </button>
      </div>
    </>
  ) : null

  return (
    <PageFrame active="chats" unread={unread} className="pm-chats-page">
      <div className="pm-chats-page-scroll">
        {error && !profile ? (
          <div className="pm-worlds-page">
            <p className="pm-worlds-error" role="alert">Couldn’t check local access. Reload to try again.</p>
          </div>
        ) : !profile ? (
          <div className="pm-worlds-page"><p role="status">Checking local access…</p></div>
        ) : !roster.chatReady && !roster.ready ? (
          <div className="pm-worlds-page"><p role="status">Loading agents and teams…</p></div>
        ) : (
          <Suspense fallback={<div className="pm-worlds-page"><p role="status">Opening chats…</p></div>}>
            <AgentChats
              key={profile.scope}
              embedded
              roster={roster}
              conversations={conversations}
              snapshot={snapshot}
              selection={selection}
              onSelect={setSelection}
              inspector={inspector}
            />
          </Suspense>
        )}
      </div>
    </PageFrame>
  )
}
