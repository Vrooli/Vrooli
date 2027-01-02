import { DefinitionPreview } from './DefinitionPreview'
import { useState, useEffect, useRef } from 'react'
import { ChevronRight, Folder, RefreshCw } from 'lucide-react'
import {
  folderDirectorySchema as directory,
  folderReportSchema as report,
  requestFolderSource as request,
  type FolderAction as Action,
  type FolderRoot as Root,
} from '@/lib/api/folders'

export function FolderSources() {
  const [filter, setFilter] = useState('')
  const [limit, setLimit] = useState(25)
  const [confirm, setConfirm] = useState(false)
  const [selection, select] = useState<Root>()
  const [data, setData] = useState<ReturnType<typeof directory.parse> | ReturnType<typeof report.parse>>()
  const [error, setError] = useState<string>()
  const pending = useRef<AbortController | null>(null)
  async function open(folder?: Root, action: Action = 'preview') {
    if (pending.current) return
    const controller = new AbortController()
    pending.current = controller
    const { signal } = controller
    setFilter('')
    setLimit(25)
    select(folder)
    setConfirm(false)
    setError(undefined)
    setData(undefined)
    try {
      if (!folder) {
        const list = directory.parse(await request(signal))
        if (!signal.aborted) setData(list)
        return
      }
      const result = report.parse(await request(signal,action,folder.id))
      if (result.root.id !== folder.id) throw new Error('Invalid source')
      if (!signal.aborted) setData(result)
    } catch (cause) {
      if (!signal.aborted) setError(cause instanceof Error ? cause.message : 'Unavailable')
    } finally {
      if (pending.current === controller) pending.current = null
    }
  }
  useEffect(() => {
    void open()
    return () => {
      pending.current?.abort()
      pending.current = null
    }
  }, [])
  const matches = data && 'matches' in data ? data.matches.filter(match =>
    [match.name,match.path].some(value => value.toLowerCase().includes(filter.trim().toLowerCase()))) : []
  return <>
    <p>Only folders approved on this installation appear here. Preview looks for agent.json or AGENT.md in each directory. Linking keeps a read-only reference to the whole folder.</p>
    <div className="pm-source-card">
      {selection && <button disabled={!data && !error} onClick={() => void open()}>All folders</button>}
      {!data && !error ? <p role="status">Checking folders…</p>
        : !data ? <>
          <p role="alert">{['401','403'].includes(error ?? '') ? 'This action needs local operator access. Check your permissions with the installation owner.' :
            'Couldn’t confirm folder access. Check the current links before making changes.'}</p>
          <button onClick={() => void open()}><RefreshCw />Check folders again</button>
        </> : 'roots' in data ? <>
          {!data.enabled || !data.roots.length ? <p>No approved folders yet. Ask the installation owner to set <code>PROMPT_MANAGER_AGENT_ROOTS</code> to the folders you want to review.</p> :
            data.roots.map(folder => <button className="choice" key={folder.id} onClick={() => void open(folder)}>
              <Folder /><span><bdi>{folder.name}</bdi><em>{folder.linked ? 'Linked · Review agents' : 'Preview folder'} · {folder.id.slice(0,8)}</em></span><ChevronRight />
            </button>)}
        </> : <>
          <h2><bdi>{data.root.name}</bdi> <small>{data.root.id.slice(0,8)}</small></h2>
          <p role="status">{data.root.linked ? 'Linked' : 'Unlinked'} · Read only</p>
          {data.status === 'unlinked' ? <p>Original files are unchanged.</p> : <>
            {data.status === 'missing' && <p>Folder unavailable. Check the mount or ask the owner about its location.</p>}
            {data.status === 'partial' && <p>Some locations couldn’t be checked. Results may be incomplete.</p>}
            <strong>{data.matches.length} {data.matches.length === 1 ? 'definition' : 'definitions'} found · {data.duplicates} repeated {data.duplicates === 1 ? 'name' : 'names'}</strong>
            <p>Names and paths only. No chat, execution, editing or file contents.</p>
            {data.matches.length > 5 && <label>Find by name or path<input type="search" value={filter}
              onChange={event => { setFilter(event.target.value); setLimit(25) }} /></label>}
            {data.matches.length > 0 && !matches.length && <p>No matches. Try a different name or path.</p>}
            {matches.slice(0,limit).map(match => <DefinitionPreview rootId={data.root.id} candidateId={match.id} key={match.id} name={match.name} path={match.path}/>)}
            {matches.length > limit && <button onClick={() => setLimit(n => n + 25)}>Show more ({limit} of {matches.length})</button>}
          </>}
          <button onClick={() => void open(data.root)}><RefreshCw size={18} />Refresh preview</button>
          {data.root.linked ? confirm ? <>
            <p>Remove this link? All files will stay in place.</p>
            <footer><button onClick={() => void open(data.root,'unlink')}>Remove link</button><button onClick={() => setConfirm(false)}>Cancel</button></footer>
          </> : <button onClick={() => setConfirm(true)}>Unlink folder</button>
            : data.status === 'available' && data.matches.length > 0 && <button className="primary" onClick={() => void open(data.root,'link')}>Link folder</button>}
        </>}
    </div>
  </>
}
