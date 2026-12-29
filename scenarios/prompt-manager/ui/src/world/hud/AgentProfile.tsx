import { landscape } from './islands/landscape'
import orbit from '@/assets/islands/orbit.webp'
import { RunEstimate } from '@/components/account/RunEstimate'
import { useEffect, useMemo, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Activity,
  BookOpen,
  ChevronRight,
  FileText,
  Folder,
  MessagesSquare,
  Network,
  Palette,
  Pencil,
  Plus,
  Save,
  Users,
} from 'lucide-react'
import {
  createAgentFile,
  getAgent,
  getAgentFileContent,
  getAgentSoul,
  getAgentTeams,
  listAgentFiles,
  setAgentFileContent,
  setAgentSoul,
  updateAgent,
} from '@/lib/api/agents'
import { previewPromptStructured } from '@/lib/api/heartbeat'
import type { Agent } from '@/lib/schemas'
import { agentDetailPath, agentProfilePath, graphPath, skillDetailPath, teamDetailPath } from '@/app/routes/route-paths'
import { getHeartbeat, getTeamRunAccounting } from '@/services/heartbeatService'
import { isOwnerId } from '@/services/runIdentity'
import { AgentPortrait, PortraitIcon } from '@/components/chat/motion/AgentPortrait'
import meadow from '@/assets/islands/meadow.webp'
import { chatDestinations } from '../data/chatDestinations'
import type { WorldRoster } from '../data/roster'
import { useWorldGraph } from '../data/useWorldGraph'
import { workLabel } from './observedWork'
import { connections } from './graphLinks'
import { AGENT_PROSE_FILE, DEFAULT_AGENT_COLORS } from '@/types/agent'
import './agentProfile.css'

type Address = { scope:string; id:string; team?:string }
type Props = Address & { feed?:FeedStatus; roster:WorldRoster; query:string; clear:() => void; onChat?:(key:string) => void; onReport:(id:string) => void; allowDefaultTeam?:boolean }
const tabs = ['Overview','Context','Access','Automation','Instructions','Files','Appearance']
const options = { gcTime:0, retry:false, refetchOnWindowFocus:false }

function date(value?:string) {
  return value && Number.isFinite(Date.parse(value)) ? new Date(value).toLocaleString(undefined,{dateStyle:'medium',timeStyle:'short'}) : 'Unknown'
}

function Retry({ name, retry }: { name:string; retry:() => void }) {
  return <p role="alert">Couldn’t verify {name}. <button onClick={retry}>Try again</button></p>
}

function RunHistory({ scope, id, team, onReport }: Address & { team:string; onReport:Props['onReport'] }) {
  const history = useQuery({
    ...options, queryKey:['profile-runs',scope,id,team],
    queryFn:() => getTeamRunAccounting(team,id),
  })
  const data = history.data
  if (history.isError) return <Retry name="recent work" retry={() => void history.refetch()} />
  if (!data) return <p role="status">Checking recent work…</p>
  const runs = data.runs.filter(run => run.agentIds.includes(id) && isOwnerId(run.runId))
    .sort((a,b) => Date.parse(b.declaredAt) - Date.parse(a.declaredAt))
  return <section aria-label="Recent work">
    <header><h2>Recent work</h2><button onClick={() => void history.refetch()} disabled={history.isFetching}>Refresh</button></header>
    <small>{date(data.windowStart)} – {date(data.windowEnd)}</small>
    {data.knownRuns > 0 ? <RunEstimate data={data}/> : data.coverage.partial && <p>Some work could not be checked.</p>}
    {!runs.length && <p>No recorded assignments in this window.</p>}
    {runs.slice(0,5).map(run => <button key={run.runId} className="ap-row" onClick={() => onReport(run.runId)}>
      <Activity/><span>{run.runtimeState?.replace(/_/g,' ') || 'Status unknown'} · {run.actualModel || run.runId.slice(0,8)}
        <small>{date(run.declaredAt)}</small></span><ChevronRight/>
    </button>)}
  </section>
}

function Context({ scope,id,team }:Address) {
  const preview = useQuery({
    ...options, queryKey:['profile-context',scope,id,team],
    queryFn:async () => {
      const result = await previewPromptStructured(id,team)
      // Cache only the inventory. Raw prompt text can include private team material.
      const seen = new Set<string>()
      return result.sections.map(({label,kind,sourcePath,content}) => {
        const repeated = Boolean(sourcePath && seen.has(sourcePath))
        if (sourcePath) seen.add(sourcePath)
        return { label,kind,source:sourcePath.split(/[\\/]/).pop(),repeated,length:content.length }
      })
    },
  })
  if (preview.isError) return <Retry name="this context" retry={() => void preview.refetch()} />
  if (!preview.data) return <p role="status">Checking instructions…</p>
  return <>
    <h2>Instruction order</h2>
    <p>{team ? 'Heartbeat preview. Chats keep the role and team limits and take their task from your message.' : 'Agent files for new chats. Earlier runs may use different instructions.'}</p>
    {!preview.data.length && <p>No sections returned.</p>}
    <ol className="ap-instructions">{preview.data.map((part,i) => <li key={i}>{part.label || part.kind}
      <small>{part.source || part.kind} · {part.length.toLocaleString()} characters{part.repeated && ' · Repeated source'}</small>
    </li>)}</ol>
    <Link className="ap-row" to={agentDetailPath(id,{tab:'prompt',teamId:team})}><BookOpen/>Prompt editor<ChevronRight/></Link>
  </>
}

function Automation({ scope,id,team }:Address & { team:string }) {
  const heartbeat = useQuery({
    ...options, queryKey:['profile-schedule',scope,id,team],
    queryFn:async () => {
      const result = await getHeartbeat(team,id)
      if (result && (result.agentId !== id || result.teamId !== team)) throw new Error('Schedule mismatch')
      return result
    },
  })
  const config = heartbeat.data
  if (heartbeat.isError) return <Retry name="the schedule" retry={() => void heartbeat.refetch()}/>
  if (heartbeat.isPending) return <p role="status">Checking schedule…</p>
  return <>
    <h2>Team heartbeat</h2>
    {config ? <dl className="ap-schedule">
      <dt>Configured</dt><dd>{config.enabled ? 'Enabled' : 'Disabled'}</dd>
      <dt>Current state</dt><dd>{config.effectiveState ?? 'Unknown'}</dd>
      <dt>Schedule</dt><dd>{config.schedule || 'Unknown'}</dd>
      <dt>Next check</dt><dd>{config.nextExecution ? date(config.nextExecution) : 'None reported'}</dd>
    </dl> : <p>No heartbeat configured for this team.</p>}
    {config?.effectiveReason && <p>{config.effectiveReason}</p>}
    <Link className="ap-row" to={teamDetailPath(team)}><Users/>Open team<ChevronRight/></Link>
  </>
}

function Access({ agent }: { agent:Agent }) {
  return <>
    <h2>Declared capabilities</h2>
    <p>These describe the agent’s configuration. Permissions can change at launch.</p>
    {(['provides','requires'] as const).map(kind => <section className="ap-capabilities" key={kind}>
      <h3>{kind === 'provides' ? 'Provides' : 'Requires'}</h3>
      {!agent.capabilities?.[kind].length && <p>None listed</p>}
      {agent.capabilities?.[kind].map(item => <p className="ap-capability" key={item.capabilityId}><strong>{item.capabilityId}</strong><small>{item.verbs.join(', ') || 'No actions listed'}</small></p>)}
    </section>)}
    <h3>Connectors</h3>
    {!agent.connectors.length && <p>None listed</p>}
    {agent.connectors.map(item => <p key={item.id}>{item.type} · {item.enabled ? 'Enabled' : 'Disabled'}</p>)}
  </>
}

function Skills({ id }:{ id:string }) {
  const graph = useWorldGraph()
  const skills = useMemo(() => {
    const data = graph.data?.graph
    const agent = data?.nodes.find(n => n.type === 'agent' && n.id === id)
    if (!data || !agent) return
    return [...connections(data).get(agent)?.keys() ?? []].filter(n => n.type === 'skill')
  },[graph.data,id])
  if (graph.isError) return <Retry name="linked skills" retry={() => void graph.refetch()}/>
  return <>
    <Link className="ap-row" to={graphPath({type:'agent',focus:id})}><Network/><span>Connections<small>
      {skills ? `${skills.length} linked skills` : 'Explore the graph'}</small></span><ChevronRight/></Link>
    {skills?.slice(0,3).map(skill => <Link className="ap-row" key={skill.id} to={skillDetailPath(skill.id)}>
      <BookOpen/>{skill.label}<ChevronRight/></Link>)}
  </>
}

function Instructions({ scope, id, team }: Address) {
  const queryClient = useQueryClient()
  const query = useQuery({
    ...options,
    queryKey: ['profile-instructions', scope, id],
    queryFn: async () => {
      const soul = await getAgentSoul(id)
      if (soul.agentId !== id) throw new Error('Instructions mismatch')
      return soul.content
    },
  })
  const [draft, setDraft] = useState<string | null>(null)
  const [notice, setNotice] = useState('')
  useEffect(() => { setDraft(null); setNotice('') }, [id, scope])
  const saved = query.data ?? ''
  const value = draft ?? saved
  const save = useMutation({
    mutationFn: () => setAgentSoul(id, value),
    onSuccess: result => {
      queryClient.setQueryData(['profile-instructions', scope, id], result.content)
      setDraft(null)
      setNotice(`Instructions saved to ${AGENT_PROSE_FILE}.`)
    },
    onError: cause => setNotice(cause instanceof Error ? cause.message : 'Could not save instructions.'),
  })
  if (query.isError) return <Retry name="the instructions" retry={() => void query.refetch()} />
  if (query.isPending) return <p role="status">Checking instructions…</p>
  const dirty = draft !== null && draft !== saved
  return <div className="ap-stack">
    <h2>Instructions</h2>
    <p>New chats and heartbeats use {AGENT_PROSE_FILE}. Active runs keep their original instructions.</p>
    <label className="ap-field">
      <span>Starting instructions</span>
      <textarea rows={12} maxLength={50000} value={value} onChange={event => { setDraft(event.target.value); setNotice('') }} />
    </label>
    <div className="ap-field-actions">
      <small>{value.length.toLocaleString()} characters{dirty ? ' · Unsaved changes' : ''}</small>
      <button type="button" disabled={!dirty || save.isPending} onClick={() => save.mutate()}>
        <Save size={16} />{save.isPending ? 'Saving…' : 'Save instructions'}
      </button>
    </div>
    {notice && <p role="status">{notice}</p>}
    <Link className="ap-row" to={agentDetailPath(id, { tab: 'prompt', teamId: team })}>
      <BookOpen /><span>Prompt editor and run preview<small>Inspect the full assembled context</small></span><ChevronRight />
    </Link>
  </div>
}

function FileEditor({ scope, id, path, onSaved }: { scope: string; id: string; path: string; onSaved: () => void }) {
  const queryClient = useQueryClient()
  const query = useQuery({
    ...options,
    queryKey: ['profile-file', scope, id, path],
    queryFn: async () => {
      const file = await getAgentFileContent(id, path)
      if (file.agentId !== id || file.path !== path) throw new Error('File mismatch')
      return file.content
    },
  })
  const [draft, setDraft] = useState<string | null>(null)
  const [notice, setNotice] = useState('')
  useEffect(() => { setDraft(null); setNotice('') }, [id, path, scope])
  const saved = query.data ?? ''
  const value = draft ?? saved
  const save = useMutation({
    mutationFn: () => setAgentFileContent(id, path, value),
    onSuccess: () => {
      queryClient.setQueryData(['profile-file', scope, id, path], value)
      setDraft(null)
      onSaved()
      setNotice('File saved.')
    },
    onError: cause => setNotice(cause instanceof Error ? cause.message : 'Could not save this file.'),
  })
  if (query.isError) return <Retry name={path} retry={() => void query.refetch()} />
  if (query.isPending) return <p role="status">Opening {path}…</p>
  const dirty = draft !== null && draft !== saved
  return <div className="ap-stack">
    <div className="ap-file-heading">
      <strong>{path}</strong>
      <small>{value.length.toLocaleString()} characters{dirty ? ' · Unsaved changes' : ''}</small>
    </div>
    <textarea className="ap-file-editor" rows={12} value={value} aria-label={`Content of ${path}`}
      onChange={event => { setDraft(event.target.value); setNotice('') }} />
    <div className="ap-field-actions">
      <span />
      <button type="button" disabled={!dirty || save.isPending} onClick={() => save.mutate()}>
        <Save size={16} />{save.isPending ? 'Saving…' : 'Save file'}
      </button>
    </div>
    {notice && <p role="status">{notice}</p>}
  </div>
}

function Files({ scope, id, team }: Address) {
  const queryClient = useQueryClient()
  const query = useQuery({
    ...options,
    queryKey: ['profile-files', scope, id],
    queryFn: async () => {
      const result = await listAgentFiles(id)
      if (result.agentId !== id) throw new Error('File list mismatch')
      return result.files
    },
  })
  const [selectedPath, setSelectedPath] = useState('')
  const [newPath, setNewPath] = useState('')
  const [notice, setNotice] = useState('')
  const files = query.data ?? []
  const activePath = selectedPath && files.some(file => !file.isDir && file.path === selectedPath)
    ? selectedPath
    : files.find(file => !file.isDir && file.path === AGENT_PROSE_FILE)?.path
      ?? files.find(file => !file.isDir)?.path ?? ''
  const createFile = useMutation({
    mutationFn: () => createAgentFile(id, { path: newPath.trim(), content: '' }),
    onSuccess: () => {
      const path = newPath.trim()
      void queryClient.invalidateQueries({ queryKey: ['profile-files', scope, id] })
      setSelectedPath(path)
      setNewPath('')
      setNotice('File created.')
    },
    onError: cause => setNotice(cause instanceof Error ? cause.message : 'Could not create this file.'),
  })
  if (query.isError) return <Retry name="the files" retry={() => void query.refetch()} />
  if (query.isPending) return <p role="status">Checking agent files…</p>
  const cleanNewPath = newPath.trim()
  const newPathInvalid = !cleanNewPath || cleanNewPath.startsWith('/') || cleanNewPath.includes('\\') ||
    cleanNewPath.split('/').some(part => !part || part === '.' || part === '..')
  return <div className="ap-stack">
    <h2>Files</h2>
    <p>New chats and heartbeats include every Markdown file listed here. Use a .txt file for notes you want left out of the prompt.</p>
    {files.length === 0 ? <p>No files in this agent folder yet.</p> : (
      <ul className="ap-file-list" aria-label="Agent files">
        {files.map(file => file.isDir ? (
          <li key={file.path} className="ap-file-row" data-dir="true"><Folder size={17} /><span>{file.path}</span><small>Folder</small></li>
        ) : (
          <li key={file.path}>
            <button type="button" className="ap-file-row" aria-pressed={file.path === activePath}
              onClick={() => { setSelectedPath(file.path); setNotice('') }}>
              <FileText size={17} /><span>{file.path}</span>
              {file.size !== undefined && <small>{file.size.toLocaleString()} bytes</small>}
            </button>
          </li>
        ))}
      </ul>
    )}
    {activePath && <FileEditor key={activePath} scope={scope} id={id} path={activePath}
      onSaved={() => void queryClient.invalidateQueries({ queryKey: ['profile-files', scope, id] })} />}
    <form className="ap-new-file" onSubmit={event => {
      event.preventDefault()
      if (newPathInvalid || createFile.isPending) return
      setNotice('')
      createFile.mutate()
    }}>
      <label className="ap-field">
        <span>New file path</span>
        <input value={newPath} maxLength={200} placeholder="notes/checklist.txt" aria-label="New file path"
          onChange={event => { setNewPath(event.target.value); setNotice('') }} />
      </label>
      <button type="submit" className="ap-row ap-inline-button" disabled={newPathInvalid || createFile.isPending}>
        <Plus size={16} />{createFile.isPending ? 'Creating…' : 'Create file'}
      </button>
    </form>
    {notice && <p role="status">{notice}</p>}
    <Link className="ap-row" to={agentDetailPath(id, { tab: 'files', teamId: team })}>
      <Folder /><span>Open full file editor<small>Rename, templates, previews and highlights</small></span><ChevronRight />
    </Link>
  </div>
}

function Appearance({ scope, id, agent }: Address & { agent: Agent }) {
  const queryClient = useQueryClient()
  const [displayName, setDisplayName] = useState(agent.displayName)
  const [description, setDescription] = useState(agent.description ?? '')
  const [status, setStatus] = useState<Agent['status']>(agent.status)
  const [tags, setTags] = useState(agent.tags.join(', '))
  const [appearance, setAppearance] = useState(agent.appearance ?? DEFAULT_AGENT_COLORS)
  const [notice, setNotice] = useState('')
  const save = useMutation({
    mutationFn: () => updateAgent(id, {
      displayName: displayName.trim(),
      description: description.trim(),
      status,
      tags: [...new Set(tags.split(',').map(tag => tag.trim()).filter(Boolean))],
      appearance,
    }),
    onSuccess: saved => {
      queryClient.setQueryData(['world-profile', scope, id], (previous: { agent: Agent; teams: unknown } | undefined) =>
        previous ? { ...previous, agent: saved } : previous)
      void queryClient.invalidateQueries({ queryKey: ['agents'] })
      void queryClient.invalidateQueries({ queryKey: ['world-profile', scope, id] })
      setNotice('Profile saved.')
    },
    onError: cause => setNotice(cause instanceof Error ? cause.message : 'Could not save this profile.'),
  })
  return <div className="ap-stack">
    <h2>Appearance</h2>
    <p>Name, description, status, tags and world colors. Saving updates the agent profile; active runs keep their current identity.</p>
    <label className="ap-field">
      <span>Display name</span>
      <input value={displayName} maxLength={100} aria-label="Agent display name"
        onChange={event => { setDisplayName(event.target.value); setNotice('') }} />
    </label>
    <label className="ap-field">
      <span>Description</span>
      <textarea rows={3} maxLength={500} value={description} aria-label="Agent description"
        onChange={event => { setDescription(event.target.value); setNotice('') }} />
    </label>
    <div className="ap-field-grid">
      <label className="ap-field">
        <span>Status</span>
        <select value={status} onChange={event => { setStatus(event.target.value as Agent['status']); setNotice('') }}>
          <option value="active">Active</option>
          <option value="inactive">Inactive</option>
          <option value="suspended">Suspended</option>
        </select>
      </label>
      <label className="ap-field">
        <span>Tags</span>
        <input value={tags} maxLength={300} placeholder="research, local" aria-label="Agent tags"
          onChange={event => { setTags(event.target.value); setNotice('') }} />
      </label>
    </div>
    <fieldset className="ap-colors">
      <legend>World colors</legend>
      {(['body', 'head', 'accent'] as const).map(part => (
        <label key={part}>
          <span>{part}</span>
          <input type="color" value={appearance[part]} aria-label={`${part} color`}
            onChange={event => { setAppearance(current => ({ ...current, [part]: event.target.value })); setNotice('') }} />
          <code>{appearance[part]}</code>
        </label>
      ))}
    </fieldset>
    <div className="ap-field-actions">
      <small>{agent.appearance ? 'Custom colors' : 'Default colors'}</small>
      <button type="button" disabled={!displayName.trim() || save.isPending} onClick={() => save.mutate()}>
        <Palette size={16} />{save.isPending ? 'Saving…' : 'Save profile'}
      </button>
    </div>
    {notice && <p role="status">{notice}</p>}
    <Link className="ap-row" to={agentDetailPath(id)}>
      <Pencil /><span>Open advanced editor<small>Raw fields, file order and validation</small></span><ChevronRight />
    </Link>
  </div>
}

type FeedStatus = { runs?: readonly { agentId: string; teamId?: string; runId: string; state?: string; startedAt?: number }[]; mode: string; lastError?: string | null }

export default function AgentProfile({id,scope,feed,roster,query,clear,onChat,onReport,allowDefaultTeam=false}:Props) {
  const scene = landscape.useChoice()
  const [params,setParams] = useSearchParams()
  const selected = params.get('team')
  const tab = tabs.find(label => label === params.get('panel')) ?? 'Overview'
  const result = useQuery({
    ...options, queryKey:['world-profile',scope,id],
    queryFn:async () => {
      const [agent,teams] = await Promise.all([getAgent(id),getAgentTeams(id)])
      if (agent.id !== id || teams.agentId !== id) throw new Error('Profile mismatch')
      return { agent, teams:teams.memberships }
    },
  })
  const term = query.trim().toLowerCase()
  if (term) {
    const matches = roster.agents.filter(a => a.memberType !== 'contractor' && [a.name,a.id].some(s => s.toLowerCase().includes(term)))
    return <section className="ap"><article><header><h1>Agents</h1><button onClick={clear}>Clear</button></header>
      {!matches.length && <p>No matches.</p>}
      {matches.map(a => <Link className="ap-row" key={a.id} to={agentProfilePath(a.id)} onClick={clear}>
        <PortraitIcon agentId={a.id}/>{a.name}<ChevronRight/></Link>)}</article></section>
  }
  if (result.isError) return <Retry name="this agent" retry={() => void result.refetch()} />
  if (!result.data) return <p role="status">Opening profile…</p>
  const { agent,teams } = result.data
  const membership = selected
    ? teams.find(t => t.teamId === selected)
    : teams.length === 1
      ? teams[0]
      : allowDefaultTeam
        ? teams.find(t => t.status === 'active') ?? teams[0]
        : undefined
  const team = membership?.teamId
  const unresolved = !membership && (teams.length > 0 || Boolean(selected))
  const destination = !unresolved && roster.chatReady ? [...chatDestinations(roster)].find(([,d]) =>
    d.member.id === id && d.member.teamId === team)?.[0] : undefined
  const address = { scope,id,team }
  const observed = team ? feed?.runs?.filter(run => run.agentId === id && run.teamId === team) : undefined
  const working = Boolean(observed?.some(run => !run.state))
  const stale = feed?.lastError || feed?.mode === 'stopped'

  const canAnimate = feed?.mode === 'stream' && feed.runs && !stale && !unresolved && (!observed?.length || working)
  return <section className="ap" aria-label="Agent profile"><div>
    <article className="ap-hero">
      <div className="ap-banner"><img src={scene === 'orbit' ? orbit : meadow} alt=""/><span className="ap-banner-label">Agent profile</span><AgentPortrait agentId={id} working={working} stale={!canAnimate}/></div>
      <header className="ap-identity"><div><h1>{agent.displayName}</h1><small>{[membership?.roles.join(', '),membership?.teamDisplayName].filter(Boolean).join(' · ') || (teams.length ? 'Choose a team' : 'Independent agent')}</small></div>
        <button className="ap-chat" disabled={!destination || !onChat} onClick={() => destination && onChat?.(destination)}><MessagesSquare/>Chat</button></header>
      <div className="ap-hero-meta"><div className="ap-profile-state"><span className="ap-state-dot" aria-hidden="true"/>Profile {agent.status}</div>
        {observed && observed.length > 0 && <span className="ap-work-state"><Activity aria-hidden="true"/>{stale ? 'Last known · ' : ''}{observed.length} tracked {observed.length === 1 ? 'run' : 'runs'}</span>}</div>
      {teams.length > 0 ? <label className="ap-team"><span>Team <small>Work and instructions are scoped to this team</small></span>
        <select value={team ?? ''} onChange={event => setParams({team:event.target.value,panel:tab})}>
          <option value="" disabled>Choose a team</option>
          {teams.map(t => <option key={t.teamId} value={t.teamId}>{(t.teamDisplayName || t.teamId)}{t.roles.length ? ` · ${t.roles.join(', ')}` : ''}</option>)}
        </select></label> : <p>Independent agent</p>}
      {unresolved ? <p className="ap-notice" role="status">{selected ? 'This team is unavailable.' : 'Choose a team for chat, work and instructions.'}</p>
        : !destination && <p className="ap-notice" role="status">{roster.chatReady ? 'Chat is unavailable for this membership.' : 'Checking chat availability…'}</p>}
    </article>
    <nav aria-label="Profile sections">{tabs.map(label => <button key={label} aria-current={label === tab ? 'page' : undefined}
      onClick={() => setParams({...selected ? {team:selected} : {},panel:label})}>{label}</button>)}</nav>
    <article key={JSON.stringify([tab,team])}>
      {tab === 'Overview' ? <>
        {observed && observed.length > 0 && <section aria-label="Tracked runs">
          <h2>Tracked runs</h2>
          {observed.map(run => <button className="ap-row" key={run.runId} disabled={!isOwnerId(run.runId)} onClick={() => onReport(run.runId)}>
            <Activity/><span>{stale ? `Last known · ${workLabel(run.state)}` : workLabel(run.state)} · {membership?.teamDisplayName || run.teamId}
              <small>{run.startedAt ? date(new Date(run.startedAt*1000).toISOString()) : 'Start unknown'} · {run.runId.slice(0,8)}</small></span>
            <ChevronRight/>
          </button>)}
        </section>}
        {agent.description && <section className="ap-about"><h2>About</h2><p>{agent.description}</p></section>}
        {team && <RunHistory {...address} team={team} onReport={onReport}/>}
        <Skills id={id}/>
        <section aria-label="Profile facts">
          <h2>Profile</h2>
          <dl className="ap-schedule">
            <dt>Agent ID</dt><dd>{agent.id}</dd>
            <dt>Status</dt><dd>{agent.status}</dd>
            <dt>Memberships</dt><dd>{teams.length ? teams.map(t => t.teamDisplayName || t.teamId).join(', ') : 'Independent agent'}</dd>
            <dt>Tags</dt><dd>{agent.tags.length ? agent.tags.join(', ') : 'None'}</dd>
            <dt>Created</dt><dd>{date(agent.createdAt)}</dd>
            <dt>Updated</dt><dd>{date(agent.updatedAt)}</dd>
          </dl>
        </section>
        <button type="button" className="ap-row" onClick={() => setParams({ ...(selected ? { team: selected } : {}), panel: 'Appearance' })}>
          <Pencil/><span>Edit profile<small>Name, description, status, tags and world colors</small></span><ChevronRight/>
        </button>
        <small className="ap-updated">Profile updated {date(agent.updatedAt)}</small>
      </> : tab === 'Instructions' ? <Instructions {...address}/> :
        tab === 'Files' ? <Files {...address}/> :
        tab === 'Appearance' ? <Appearance {...address} agent={agent}/> :
        tab === 'Access' ? <Access agent={agent}/> : unresolved ? <p>Choose a team above.</p> :
        tab === 'Context' ? <Context {...address}/> : team ? <Automation {...address} team={team}/> : <p>Team schedules require a team membership.</p>}
    </article>
  </div></section>
}
