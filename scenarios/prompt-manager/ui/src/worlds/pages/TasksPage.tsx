import { useEffect, useMemo, useState } from 'react'
import { Link } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { ChevronRight, ListChecks, Plus, Trash2 } from 'lucide-react'
import { PageFrame } from '../PageFrame'
import { useLocalProfile, type LocalProfile } from '@/components/account/localProfile'
import { makePersonalTask, personalTasksChangeEvent, readPersonalTasks, writePersonalTasks, type PersonalTask } from '@/world/data/personalTasks'
import { useWorldRoster } from '@/world/data/roster'
import { getTaskBoard, type TeamTask } from '@/services/heartbeatService'
import { teamDetailPath } from '@/app/routes/route-paths'

function readTasks(profile: LocalProfile): PersonalTask[] {
  return readPersonalTasks(profile)
}

function writeTasks(profile: LocalProfile, tasks: PersonalTask[]) {
  writePersonalTasks(profile, tasks)
}

const statusOrder: TeamTask['status'][] = ['blocked', 'in-progress', 'todo', 'done']
const statusLabels: Record<TeamTask['status'], string> = {
  blocked: 'Blocked', 'in-progress': 'In progress', todo: 'To do', done: 'Done',
}
const statusTone: Partial<Record<TeamTask['status'], string>> = {
  blocked: 'rose', 'in-progress': 'gold', done: 'mint',
}

function taskDate(value?: string) {
  if (!value || !Number.isFinite(Date.parse(value))) return ''
  return new Date(value).toLocaleDateString(undefined, { month: 'short', day: 'numeric' })
}

type PersonalTaskFilter = 'all' | 'open' | 'blocked' | 'done'

function PersonalTasks({ profile }: { profile: LocalProfile }) {
  const [tasks, setTasks] = useState<PersonalTask[]>(() => readTasks(profile))
  const [title, setTitle] = useState('')
  const [filter, setFilter] = useState<PersonalTaskFilter>('all')
  const [failed, setFailed] = useState('')
  useEffect(() => {
    const sync = () => setTasks(readTasks(profile))
    window.addEventListener(personalTasksChangeEvent(), sync)
    window.addEventListener('storage', sync)
    return () => {
      window.removeEventListener(personalTasksChangeEvent(), sync)
      window.removeEventListener('storage', sync)
    }
  }, [profile])
  const completed = tasks.filter(task => task.done).length
  const blocked = tasks.filter(task => !task.done && task.blocked).length
  const accepted = tasks.filter(task => task.done && task.acceptedAt).length
  const visible = tasks.filter(task =>
    filter === 'all' ? true
      : filter === 'open' ? !task.done
        : filter === 'blocked' ? !task.done && Boolean(task.blocked)
          : task.done)

  const persist = (next: PersonalTask[]) => {
    setTasks(next)
    try { writeTasks(profile, next); setFailed('') }
    catch { setFailed('Couldn’t save on this device. This list may disappear when you leave the page.') }
  }
  const update = (id: string, patch: Partial<PersonalTask>) => {
    const now = new Date().toISOString()
    persist(tasks.map(task => task.id === id ? { ...task, ...patch, updatedAt: now } : task))
  }
  const add = () => {
    const value = title.trim()
    if (!value) return
    persist([...tasks, makePersonalTask({ title: value })])
    setTitle('')
  }
  const toggle = (id: string) => {
    const task = tasks.find(item => item.id === id)
    if (!task) return
    update(id, task.done
      ? { done: false, acceptedAt: undefined }
      : { done: true, blocked: false, blocker: undefined, acceptedAt: undefined })
  }
  const accept = (id: string) => update(id, { acceptedAt: new Date().toISOString() })
  const reopen = (id: string) => update(id, { done: false, acceptedAt: undefined })
  const toggleBlocked = (id: string) => {
    const task = tasks.find(item => item.id === id)
    if (!task) return
    update(id, task.blocked ? { blocked: false, blocker: undefined } : { blocked: true })
  }
  const setField = (id: string, field: 'blocker' | 'outcome', value: string) => {
    const task = tasks.find(item => item.id === id)
    if (!task || (task[field] ?? '') === value.trim()) return
    update(id, { [field]: value.trim() || undefined })
  }
  const remove = (id: string) => persist(tasks.filter(task => task.id !== id))

  return (
    <section className="pm-worlds-card" aria-label="Personal tasks">
      <div className="pm-worlds-card-head">
        <div>
          <h2>Personal Inbox</h2>
          <p>Simple work kept on this device. Mark a task done, record its outcome, accept the result or reopen it. Team and research work lives in its owning team.</p>
        </div>
        {tasks.length > 0 && (
          <span className="pm-worlds-pill" data-tone={completed === tasks.length ? 'mint' : undefined}>
            {completed}/{tasks.length} done{blocked ? ` · ${blocked} blocked` : ''}{accepted ? ` · ${accepted} accepted` : ''}
          </span>
        )}
      </div>
      <form className="pm-tasks-add" onSubmit={event => { event.preventDefault(); add() }}>
        <input className="pm-worlds-input" aria-label="New personal task" placeholder="Add a task…" maxLength={200}
          value={title} onChange={event => setTitle(event.target.value)} />
        <button type="submit" className="pm-worlds-button" disabled={!title.trim()}>
          <Plus size={17} />Add
        </button>
      </form>
      {tasks.length > 0 && (
        <div className="pm-worlds-segmented pm-task-filters" role="tablist" aria-label="Filter personal tasks">
          {([
            ['all', `All ${tasks.length}`],
            ['open', `Open ${tasks.length - completed}`],
            ['blocked', `Blocked ${blocked}`],
            ['done', `Done ${completed}`],
          ] as const).map(([id, label]) => (
            <button key={id} type="button" role="tab" aria-selected={filter === id}
              onClick={() => setFilter(id)}>{label}</button>
          ))}
        </div>
      )}
      {failed && <p className="pm-worlds-error" role="alert">{failed}</p>}
      {tasks.length === 0 ? (
        <div className="pm-worlds-empty">
          <ListChecks size={26} aria-hidden="true" />
          <strong>Nothing on your list</strong>
          <p>Add a small task you want to remember, or ask an agent in Chats to take it on.</p>
        </div>
      ) : visible.length === 0 ? (
        <div className="pm-worlds-empty">
          <ListChecks size={26} aria-hidden="true" />
          <strong>No tasks in this view</strong>
          <p>Choose another filter to see the rest of your inbox.</p>
        </div>
      ) : (
        <ul className="pm-worlds-list pm-personal-tasks">
          {visible.map(task => {
            const status = task.done
              ? (task.acceptedAt ? { label: 'Accepted', tone: 'mint' } : { label: 'Awaiting acceptance', tone: 'gold' })
              : (task.blocked ? { label: 'Blocked', tone: 'rose' } : { label: 'Open', tone: undefined })
            return (
              <li className="pm-task-row" key={task.id} data-status={status.label.toLowerCase().replace(/\s+/g, '-')}>
                <input type="checkbox" aria-label={`Mark ${task.title} ${task.done ? 'not done' : 'done'}`}
                  checked={task.done} onChange={() => toggle(task.id)} />
                <span data-done={task.done}>
                  <span className="pm-task-title">{task.title}</span>
                  <small>
                    <span className="pm-worlds-pill" data-tone={status.tone}>{status.label}</span>
                    {' · '}{task.done ? `Completed ${taskDate(task.updatedAt ?? task.createdAt)}` : `Added ${taskDate(task.createdAt)}`}
                    {task.origin ? ` · ${task.origin}` : ''}
                    {task.href && !task.done && <> · <Link to={task.href}>Open origin</Link></>}
                  </small>
                </span>
                <span className="pm-task-actions">
                  {task.done && !task.acceptedAt && (
                    <button type="button" onClick={() => accept(task.id)}>Accept</button>
                  )}
                  {task.done && task.acceptedAt && (
                    <button type="button" onClick={() => reopen(task.id)}>Reopen</button>
                  )}
                  {!task.done && (
                    <button type="button" onClick={() => toggleBlocked(task.id)}>
                      {task.blocked ? 'Unblock' : 'Block'}
                    </button>
                  )}
                  <button type="button" aria-label={`Delete ${task.title}`} onClick={() => remove(task.id)}>
                    <Trash2 size={18} />
                  </button>
                </span>
                {!task.done && task.blocked && (
                  <label className="pm-task-note-field">
                    <span>Blocker</span>
                    <input className="pm-worlds-input" key={`${task.id}-${task.updatedAt ?? ''}-blocker`}
                      defaultValue={task.blocker ?? ''} maxLength={300}
                      aria-label={`Blocker for ${task.title}`} placeholder="What is blocking this?"
                      onBlur={event => setField(task.id, 'blocker', event.target.value)}
                      onKeyDown={event => { if (event.key === 'Enter') event.currentTarget.blur() }} />
                  </label>
                )}
                {task.done && (
                  <label className="pm-task-note-field">
                    <span>Outcome or evidence</span>
                    <input className="pm-worlds-input" key={`${task.id}-${task.updatedAt ?? ''}-outcome`}
                      defaultValue={task.outcome ?? ''} maxLength={500}
                      aria-label={`Outcome for ${task.title}`} placeholder="Result, link or brief evidence"
                      onBlur={event => setField(task.id, 'outcome', event.target.value)}
                      onKeyDown={event => { if (event.key === 'Enter') event.currentTarget.blur() }} />
                  </label>
                )}
              </li>
            )
          })}
        </ul>
      )}
    </section>
  )
}

function TeamTasks({ roster }: { roster: ReturnType<typeof useWorldRoster> }) {
  const [teamId, setTeamId] = useState('')
  useEffect(() => {
    if (!teamId && roster.teams.length) setTeamId(roster.teams[0]?.id ?? '')
  }, [roster.teams, teamId])
  const query = useQuery({
    queryKey: ['world', 'tasks', teamId],
    enabled: Boolean(teamId),
    staleTime: 30_000,
    gcTime: 5 * 60_000,
    retry: false,
    refetchOnWindowFocus: false,
    queryFn: () => getTaskBoard(teamId),
  })
  const board = query.data && query.data.teamId === teamId ? query.data : undefined
  const tasks = useMemo(() => [...(board?.tasks ?? [])].sort((a, b) =>
    statusOrder.indexOf(a.status) - statusOrder.indexOf(b.status)), [board])
  const selectedTeam = roster.teams.find(team => team.id === teamId)
  return (
    <section className="pm-worlds-card" aria-label="Team tasks">
      <div className="pm-worlds-card-head">
        <div>
          <h2>Team work</h2>
          <p>Tasks owned by a team stay on its board. Open one to follow its evidence and outcome.</p>
        </div>
        {selectedTeam && <span className="pm-worlds-pill">{selectedTeam.name || selectedTeam.id}</span>}
      </div>
      <label className="pm-task-team-field">
        <span>Team</span>
        <select className="pm-worlds-select" value={teamId} onChange={event => setTeamId(event.target.value)}>
          {!roster.teams.length && <option value="">No teams yet</option>}
          {roster.teams.map(team => <option key={team.id} value={team.id}>{team.name || team.id}</option>)}
        </select>
      </label>
      {!roster.teams.length ? <div className="pm-worlds-empty">
          <ListChecks size={26} aria-hidden="true" />
          <strong>No teams yet</strong>
          <p>Create or connect a team to see its task board.</p>
        </div>
        : query.isError ? <p className="pm-worlds-error" role="alert">Couldn’t load this team’s tasks.</p>
        : !board ? <p role="status">Loading tasks…</p>
        : tasks.length === 0 ? <div className="pm-worlds-empty">
          <ListChecks size={26} aria-hidden="true" />
          <strong>No tasks on this board yet</strong>
          <p>Tasks created in a conversation or team dashboard appear here.</p>
        </div> : (
          <ul className="pm-task-board">
            {tasks.map(task => (
              <li key={task.id}>
                <span className="pm-worlds-pill" data-tone={statusTone[task.status]}>
                  {statusLabels[task.status]}
                </span>
                <Link to={teamDetailPath(teamId, { task: task.id })}>
                  <strong>{task.title}</strong>
                  <small>{[roster.agents.find(agent => agent.id === task.assignee)?.name || task.assignee || 'Unassigned',
                    task.priority, task.updatedAt ? new Date(task.updatedAt).toLocaleDateString() : ''].filter(Boolean).join(' · ')}</small>
                </Link>
                <ChevronRight size={18} aria-hidden="true" />
              </li>
            ))}
          </ul>
        )}
    </section>
  )
}

export default function TasksPage() {
  const { profile, error } = useLocalProfile()
  const roster = useWorldRoster({ includeGraph: false, includeEffort: false })
  const [view, setView] = useState<'personal' | 'team'>('personal')
  return (
    <PageFrame active="tasks">
      <div className="pm-worlds-page">
        <div className="pm-worlds-eyebrow">Worlds / Personal</div>
        <h1>Tasks</h1>
        <p className="pm-worlds-subtitle">Keep personal work separate from research and team requests.</p>
        <div className="pm-worlds-segmented" role="tablist" aria-label="Task views">
          <button type="button" role="tab" aria-selected={view === 'personal'} onClick={() => setView('personal')}>Personal</button>
          <button type="button" role="tab" aria-selected={view === 'team'} onClick={() => setView('team')}>Team</button>
        </div>
        {error && !profile ? <p className="pm-worlds-error" role="alert">Couldn’t check local access. Reload to try again.</p>
          : !profile ? <p role="status">Checking local access…</p>
          : view === 'personal' ? <PersonalTasks profile={profile} /> : <TeamTasks roster={roster} />}
      </div>
    </PageFrame>
  )
}
