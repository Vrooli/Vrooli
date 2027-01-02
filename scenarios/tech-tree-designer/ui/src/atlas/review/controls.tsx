import { ConnectError } from "@connectrpc/connect"
import { useEffect, useRef } from "react"
import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import { AlertCircle, ChevronLeft, GitBranch, FileText } from 'lucide-react'
import { useAtlas } from '../context'

export function Back({ cancel }: { cancel?: () => void }) {
  const { go } = useAtlas()
  return <button type="button" className="rv-back" onClick={cancel ?? (() => go({ panel: 'proposals' }))}>
    <ChevronLeft size={16}/>{cancel ? 'Back' : 'All proposals'}
  </button>
}

export function EntryLabel({ path }: { path: string }) {
  const [, kind] = path.split('/')
  const graph = path.startsWith('atlas/')
  const label = graph
    ? kind === 'decision' ? 'Design decision' : kind === 'connection' ? 'Provider mapping' : 'Plan change'
    : path.split('/').pop()
  return <span className="rv-entry-label">
    {graph ? <GitBranch size={16}/> : <FileText size={16}/>}
    <span><strong>{label}</strong><small>{graph ? path.slice(6) : path}</small></span>
  </span>
}

export function Problem({ error, retry }: { error: unknown, retry?: () => void }) {
  const alert = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (error) alert.current?.scrollIntoView({block:'nearest'})
  }, [error])
  if (!error) return null
  const text = error instanceof ConnectError ? error.rawMessage : error instanceof Error ? error.message : 'The operation could not finish.'
  return <div ref={alert} className="rv-problem" role="alert"><AlertCircle size={17}/><span>{text}</span>
    {retry && <button className="btn" type="button" onClick={retry}>{i18n.t(strings.atlas.review.retry)}</button>}
  </div>
}
