import { useEffect, useState, useRef } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { ArrowLeft, ChevronRight, FileText, Folder, Map as MapIcon, Plus, Orbit, Terminal, Monitor, User, X } from 'lucide-react'
import { agentProfilePath, worldPath } from '@/app/routes/route-paths'
import { useAgentData } from '@/hooks/useAgentData'
import { setAgentSoul } from '@/services/agentService'
import { AGENT_PROSE_FILE, DEFAULT_AGENT_COLORS } from '@/types/agent'
import { useLocalProfile } from '../account/localProfile'
import meadow from '@/assets/islands/meadow.webp'
import { CompatibilityNote } from './CompatibilityNote'
import { FolderSources } from './FolderSources'
import { parseAgentDefinition, type ImportedAgentDefinition } from './agentImport'
import './sources.css'
import './ConnectAgents.css'

const sources = [
  { name: 'OpenClaw', question: 'For OpenClaw, can you distinguish the current session from other sessions? Which permissions would be needed to list sessions, read history, send a message or cancel only the current run?' },
  { name: 'Hermes', question: 'For Hermes, how would I choose a profile and distinguish active history from an archive? Can a specific conversation be resumed without creating a new one?' },
  { name: 'Another machine', question: 'Which runtime hosts this agent on the other machine? Is there an approved read-only way to identify a session and check its status without exposing the machine or granting control?' },
]

function ExternalSources({ folders, initialSource }: { folders: () => void; initialSource: string }) {
  const [selected, select] = useState(sources.find(source => source.name === initialSource) ?? sources[0])
  return <>
    <p>Keep using your agent where it runs. You can ask it about compatibility without giving Prompt Manager access.</p>
    <div className="pm-source-card">
      <div role="group" aria-label="Agent source" className="pm-source-options">
        {sources.map(source => <button key={source.name} aria-pressed={source === selected}
          onClick={() => select(source)}>{source.name}</button>)}
      </div>
      {selected && <>
        <h2>{selected.name}</h2>
        <p>Direct connection is unavailable. Prompt Manager can’t list sessions, follow activity, chat, control runs or edit this agent.</p>
        <CompatibilityNote key={selected.name} question={selected.question} />
      </>}
      <button className="choice" onClick={folders}><Folder /><span>Have a local definition?<em>Check approved folders by filename only</em></span><ChevronRight /></button>
    </div>
  </>
}

function CreateAgent() {
  const { createAgent, isCreating } = useAgentData()
  const [name, setName] = useState('')
  const [failed, setFailed] = useState(false)
  const navigate = useNavigate()
  const mounted = useRef(true)
  useEffect(() => {
    mounted.current = true
    return () => { mounted.current = false }
  }, [])
  async function create() {
    if (!name.trim() || isCreating) return
    setFailed(false)
    try {
      const agent = await createAgent({ displayName: name.trim(), appearance: DEFAULT_AGENT_COLORS })
      if (mounted.current) navigate(agentProfilePath(agent.id))
    } catch { setFailed(true) }
  }
  return <form className="pm-source-card" onSubmit={event => {
    event.preventDefault()
    void create()
  }}>
    <label>Agent name<input autoFocus required maxLength={100} value={name} onChange={e => setName(e.target.value)} placeholder="Research assistant" /></label>
    <p>Start with a local profile. You can add instructions and choose tools next. Creating the profile won’t start a run.</p>
    {failed && <p role="alert">Couldn’t confirm creation. Check the Library before trying again.</p>}
    <button disabled={!name.trim() || isCreating} className="primary">{isCreating ? 'Creating…' : 'Create agent'}</button>
  </form>
}

interface ImportEntry {
  key: string
  fileName: string
  definition: ImportedAgentDefinition | null
  error?: string
}

interface ImportResult {
  agentId: string
  name: string
  fileName: string
}

let importEntryCounter = 0
function nextImportKey() {
  importEntryCounter += 1
  return `import-${Date.now()}-${importEntryCounter}`
}

function ImportAgent() {
  const { createAgent, isCreating } = useAgentData()
  const navigate = useNavigate()
  const [raw, setRaw] = useState('')
  const [entries, setEntries] = useState<ImportEntry[]>([])
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [reading, setReading] = useState(false)
  const [importing, setImporting] = useState(false)
  const [created, setCreated] = useState<ImportResult[]>([])
  const [failed, setFailed] = useState<Array<{ fileName: string; message: string }>>([])
  const busy = reading || importing || isCreating

  const readPasted = () => {
    setError('')
    setNotice('')
    setCreated([])
    setFailed([])
    try {
      const definition = parseAgentDefinition(raw)
      setEntries([{ key: nextImportKey(), fileName: 'Pasted definition', definition }])
    } catch (cause) {
      setEntries([])
      setError(cause instanceof Error ? cause.message : 'Could not read that definition.')
    }
  }

  const chooseFiles = async (files: File[]) => {
    if (!files.length) return
    setReading(true)
    setError('')
    setNotice('')
    setCreated([])
    setFailed([])
    try {
      const limited = files.slice(0, 50)
      const next: ImportEntry[] = []
      for (const file of limited) {
        const key = nextImportKey()
        if (file.size > 1_000_000) {
          next.push({ key, fileName: file.name, definition: null, error: 'File is larger than 1 MB.' })
          continue
        }
        try {
          const text = await file.text()
          if (text.length > 200_000) {
            next.push({ key, fileName: file.name, definition: null, error: 'Definition is larger than 200,000 characters.' })
            continue
          }
          next.push({ key, fileName: file.name, definition: parseAgentDefinition(text, file.name) })
        } catch (cause) {
          next.push({
            key, fileName: file.name, definition: null,
            error: cause instanceof Error ? cause.message : 'Could not read that file. Check it is a text Markdown or JSON file.',
          })
        }
      }
      setEntries(next)
      setRaw('')
      if (files.length > 50) setNotice('Only the first 50 files were read.')
    } finally {
      setReading(false)
    }
  }

  const updateEntry = (key: string, patch: Partial<ImportedAgentDefinition>) => {
    setEntries(current => current.map(entry => entry.key === key && entry.definition
      ? { ...entry, definition: { ...entry.definition, ...patch } }
      : entry))
    setNotice('')
  }

  const removeEntry = (key: string) => {
    setEntries(current => current.filter(entry => entry.key !== key))
    setNotice('')
  }

  const validEntries = entries.filter(entry => entry.definition && entry.definition.displayName.trim())
  const nameCounts = new Map<string, number>()
  for (const entry of validEntries) {
    const name = entry.definition?.displayName.trim().toLowerCase() ?? ''
    nameCounts.set(name, (nameCounts.get(name) ?? 0) + 1)
  }
  const duplicateNames = new Set([...nameCounts].filter(([, count]) => count > 1).map(([name]) => name))
  const canImport = entries.length > 0 && validEntries.length === entries.length &&
    duplicateNames.size === 0 && !busy

  const importDefinitions = async () => {
    if (!canImport) return
    setImporting(true)
    setError('')
    setNotice('')
    setCreated([])
    setFailed([])
    const remaining: ImportEntry[] = []
    const imported: ImportResult[] = []
    const failures: Array<{ fileName: string; message: string }> = []
    try {
      for (const entry of entries) {
        const definition = entry.definition
        if (!definition) {
          remaining.push(entry)
          continue
        }
        const displayName = definition.displayName.trim()
        try {
          const agent = await createAgent({
            displayName,
            ...(definition.description?.trim() ? { description: definition.description.trim() } : {}),
            appearance: DEFAULT_AGENT_COLORS,
          })
          if (definition.soul.trim()) {
            try {
              await setAgentSoul(agent.id, definition.soul)
            } catch {
              imported.push({ agentId: agent.id, name: displayName, fileName: entry.fileName })
              failures.push({
                fileName: entry.fileName,
                message: `Created ${displayName}, but the instructions file could not be saved. Open the profile to retry.`,
              })
              continue
            }
          }
          imported.push({ agentId: agent.id, name: displayName, fileName: entry.fileName })
        } catch (cause) {
          const message = cause instanceof Error ? cause.message : 'Could not import this definition.'
          remaining.push({ ...entry, error: message })
          failures.push({ fileName: entry.fileName, message })
        }
      }
      setEntries(remaining)
      setCreated(imported)
      setFailed(failures)
      if (entries.length === 1 && imported.length === 1 && remaining.length === 0) {
        navigate(agentProfilePath(imported[0]?.agentId ?? ''))
      }
    } finally {
      setImporting(false)
    }
  }

  return (
    <div className="pm-source-card pm-import-agent">
      <p>Import one or more portable Markdown or JSON agent definitions. Each creates a local agent profile and writes its starting instructions; nothing is executed.</p>
      <label>
        Definition files
        <input type="file" multiple accept=".md,.markdown,.json,.txt,text/markdown,application/json,text/plain"
          aria-label="Agent definition files"
          onChange={event => {
            const selected = Array.from(event.currentTarget.files ?? [])
            event.currentTarget.value = ''
            void chooseFiles(selected)
          }} />
      </label>
      <label>
        Or paste one definition
        <textarea rows={7} maxLength={50000} value={raw} aria-label="Agent definition text"
          placeholder={`# Field Scout\n\nYou inspect approved folders and report findings with evidence.`}
          onChange={event => { setRaw(event.target.value); setEntries([]); setError(''); setNotice(''); setCreated([]); setFailed([]) }} />
      </label>
      <div className="pm-import-actions">
        <button type="button" disabled={!raw.trim() || reading} onClick={readPasted}>
          {reading ? 'Reading…' : 'Read definition'}
        </button>
      </div>
      {entries.length > 0 && (
        <div className="pm-import-list">
          {entries.length > 1 && (
            <p className="pm-import-count" role="status">
              {entries.length} definitions selected{duplicateNames.size > 0 ? ' · rename or remove duplicate names' : ''}
            </p>
          )}
          {entries.map(entry => {
            const definition = entry.definition
            const duplicate = definition ? duplicateNames.has(definition.displayName.trim().toLowerCase()) : false
            const nameLabel = entries.length === 1 ? 'Agent name' : `Agent name for ${entry.fileName}`
            const descriptionLabel = entries.length === 1 ? 'Description' : `Description for ${entry.fileName}`
            return (
              <div className="pm-import-preview" key={entry.key} data-invalid={!definition || duplicate || undefined}>
                <div className="pm-import-entry-head">
                  <strong>{entry.fileName}</strong>
                  <button type="button" className="pm-import-remove" aria-label={`Remove ${entry.fileName}`}
                    onClick={() => removeEntry(entry.key)}><X size={16} /></button>
                </div>
                {!definition ? (
                  <p role="alert">{entry.error || 'Could not read that definition.'}</p>
                ) : <>
                  {entry.error && <p role="alert">{entry.error}</p>}
                  {duplicate && (
                    <p role="alert">{definition.displayName.trim()} duplicates another selected definition. Rename or remove one before importing.</p>
                  )}
                  <label>
                    Agent name
                    <input value={definition.displayName} maxLength={100} aria-label={nameLabel}
                      onChange={event => updateEntry(entry.key, { displayName: event.target.value })} />
                  </label>
                  <label>
                    Description
                    <input value={definition.description ?? ''} maxLength={500} aria-label={descriptionLabel}
                      onChange={event => updateEntry(entry.key, { description: event.target.value || undefined })} />
                  </label>
                  <p><strong>Starting instructions</strong> · {definition.soul.length.toLocaleString()} characters will be saved to {AGENT_PROSE_FILE}.</p>
                </>}
              </div>
            )
          })}
        </div>
      )}
      {error && <p role="alert">{error}</p>}
      {notice && <p role="status">{notice}</p>}
      {created.length > 0 && (
        <div className="pm-import-results" aria-label="Imported agents">
          <p role="status">Imported {created.length} {created.length === 1 ? 'agent' : 'agents'}.</p>
          <ul>
            {created.map(item => (
              <li key={item.agentId}>
                <Link to={agentProfilePath(item.agentId)}><User size={18} />Open {item.name}</Link>
                <small>{item.fileName}</small>
              </li>
            ))}
          </ul>
        </div>
      )}
      {failed.length > 0 && (
        <div className="pm-import-failures" role="alert">
          <strong>{failed.length} {failed.length === 1 ? 'definition needs' : 'definitions need'} attention</strong>
          <ul>
            {failed.map((item, index) => <li key={`${item.fileName}-${index}`}><bdi>{item.fileName}</bdi> · {item.message}</li>)}
          </ul>
        </div>
      )}
      <button className="primary" disabled={!canImport}
        onClick={() => void importDefinitions()}>
        {importing || isCreating ? 'Importing…' : entries.length > 1 ? `Import ${entries.length} agents` : 'Import agent'}
      </button>
    </div>
  )
}

export default function ConnectAgents({ embedded = false }: { embedded?: boolean }) {
  const [step, setStep] = useState<'home' | 'folders' | 'create' | 'import' | 'external'>('home')
  const { profile, refresh, error } = useLocalProfile()
  const [externalSource, setExternalSource] = useState('OpenClaw')
  const openExternal = (name: string) => { setExternalSource(name); setStep('external') }
  const back = <><ArrowLeft size={18} />Back</>
  const header = embedded ? null : <header>{step === 'home' ? <Link to="/world">{back}</Link> :
    <button type="button" onClick={() => setStep('home')}>{back}</button>}
    <strong>Connect</strong><Link to="/world">World</Link>
  </header>
  const section = <section>
      {embedded && step !== 'home' && <button type="button" onClick={() => setStep('home')} style={{ marginBottom: 8 }}>{back}</button>}
      <div className="pm-worlds-eyebrow">Worlds / Personal</div>
      <h1>{step === 'home' ? 'Give your agents a home' : step === 'external' ? 'Check compatibility' : step === 'folders' ? 'Agent folders' : step === 'import' ? 'Import an agent' : 'Create an agent'}</h1>
      {step === 'home' ? <>
        <p>Start locally. Nothing moves and no account is required.</p>
        <div className="pm-source-card pm-connect-choices">
          <img src={meadow} alt="" />
          <div className="pm-connect-list">
            <button className="choice" onClick={() => setStep('folders')}><Folder /><span>Choose a folder<em>Review files before importing</em></span><ChevronRight /></button>
            <button className="choice" onClick={() => setStep('import')}><FileText /><span>Import agent definition<em>Paste or choose Markdown or JSON</em></span><ChevronRight /></button>
            <button className="choice" onClick={() => openExternal('OpenClaw')}><Orbit /><span>OpenClaw<em>Preview a gateway connection</em></span><ChevronRight /></button>
            <button className="choice" onClick={() => openExternal('Hermes')}><Terminal /><span>Hermes<em>Preview a local profile</em></span><ChevronRight /></button>
            <button className="choice" onClick={() => openExternal('Another machine')}><Monitor /><span>Another machine<em>Inspect a trusted source</em></span><ChevronRight /></button>
          </div>
        </div>
        <footer><button onClick={() => setStep('create')}><Plus size={19} />Create agent</button>
          <Link to={worldPath({ sample: 1 })}><MapIcon size={19} />Explore a sample</Link></footer>
      </> : step === 'external' ? <ExternalSources folders={() => setStep('folders')} initialSource={externalSource} /> : !profile ? <div className="pm-source-card">
        {error ? <><p>Local access couldn’t be verified.</p><button onClick={refresh}>Check again</button></> : <p role="status">Checking local access…</p>}
      </div> : step === 'create' ? <CreateAgent key={profile.scope} /> : step === 'import' ? <ImportAgent key={profile.scope} /> : <FolderSources key={profile.scope} />}
    </section>
  if (embedded) return <div className="pm-sources pm-sources-embedded">{section}</div>
  return <main className="pm-sources">{header}{section}</main>
}
