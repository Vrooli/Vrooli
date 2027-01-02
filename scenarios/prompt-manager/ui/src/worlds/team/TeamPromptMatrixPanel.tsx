import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { AlertTriangle, Check, RefreshCw, XCircle } from 'lucide-react'
import { getTeamPromptMatrix } from '@/services/agentService'
import { MarkdownRenderer } from '@/components/markdown'
import type { PromptSection } from '@/lib/schemas'

const sizeRanges = [
  { label: 'Missing', range: '0 chars', tone: 'warn', icon: AlertTriangle },
  { label: 'Healthy', range: '1–12,000 chars', tone: 'good', icon: Check },
  { label: 'Large', range: '12,001–18,000 chars', tone: 'warn', icon: AlertTriangle },
  { label: 'Too large', range: '>18,000 chars', tone: 'bad', icon: XCircle },
] as const

function promptSizeStatus(chars: number, count: number) {
  if (count === 0) return 'missing'
  if (chars > 18000) return 'too-large'
  if (chars > 12000) return 'large'
  return 'healthy'
}

function sectionLabel(section: PromptSection) {
  return section.label || section.kind
}

export function TeamPromptMatrixPanel({ teamId, onNavigateToMember }: {
  teamId: string
  onNavigateToMember?: (agentId: string) => void
}) {
  const [expanded, setExpanded] = useState<{ agentId: string; kind: string } | null>(null)
  const matrix = useQuery({
    queryKey: ['teams', 'prompt-matrix', teamId],
    queryFn: () => getTeamPromptMatrix(teamId),
    staleTime: 30_000,
    retry: false,
    refetchOnWindowFocus: false,
  })
  const entries = useMemo(() => matrix.data?.entries ?? [], [matrix.data])
  const activeKinds = useMemo(() => {
    const seen = new Set<string>()
    const kinds: string[] = []
    for (const entry of entries) {
      for (const section of entry.sections) {
        if (seen.has(section.kind)) continue
        seen.add(section.kind)
        kinds.push(section.kind)
      }
    }
    return kinds
  }, [entries])
  const labels = useMemo(() => {
    const result = new Map<string, string>()
    for (const entry of entries) {
      for (const section of entry.sections) {
        if (!result.has(section.kind)) result.set(section.kind, sectionLabel(section))
      }
    }
    return result
  }, [entries])
  const totalChars = useMemo(
    () => entries.reduce((sum, entry) => sum + entry.sections.reduce((total, section) => total + section.content.length, 0), 0),
    [entries],
  )

  if (matrix.isPending) return <p className="pm-library-status" role="status">Building prompt matrix…</p>
  if (matrix.isError) {
    return (
      <div className="pm-worlds-empty">
        <strong>Prompt matrix unavailable</strong>
        <p>Couldn’t load the prompt matrix right now. The team and its saved files are unchanged.</p>
        <button type="button" className="pm-worlds-button" data-variant="quiet" onClick={() => void matrix.refetch()}>
          <RefreshCw size={15} />Try again
        </button>
      </div>
    )
  }
  if (!entries.length) {
    return <div className="pm-worlds-empty"><strong>No team members to display</strong><p>Add members to see what each agent receives when this team launches.</p></div>
  }

  return (
    <div className="pm-team-matrix">
      <div className="pm-team-matrix-toolbar">
        <div>
          <strong>{entries.length} {entries.length === 1 ? 'member' : 'members'}</strong>
          <div className="pm-team-matrix-legend">
            {sizeRanges.map(item => {
              const Icon = item.icon
              return <span key={item.label} data-tone={item.tone}><Icon size={13} aria-hidden="true" />{item.label}: {item.range}</span>
            })}
          </div>
        </div>
        <div className="pm-team-matrix-summary">
          {totalChars > 0 && <small>{totalChars.toLocaleString()} total characters</small>}
          <button type="button" className="pm-worlds-button" data-variant="quiet" disabled={matrix.isFetching}
            onClick={() => void matrix.refetch()}>
            <RefreshCw size={15} />{matrix.isFetching ? 'Refreshing…' : 'Refresh'}
          </button>
        </div>
      </div>
      <div className="pm-team-matrix-scroll">
        <table className="pm-team-matrix-table">
          <thead>
            <tr>
              <th scope="col">Member</th>
              {activeKinds.map(kind => <th key={kind} scope="col">{labels.get(kind) ?? kind}</th>)}
            </tr>
          </thead>
          <tbody>
            {entries.map(entry => {
              const byKind = new Map<string, PromptSection[]>()
              for (const section of entry.sections) {
                const list = byKind.get(section.kind) ?? []
                list.push(section)
                byKind.set(section.kind, list)
              }
              const expandedSections = expanded?.agentId === entry.agentId ? byKind.get(expanded.kind) ?? [] : []
              return (
                <FragmentRow key={entry.agentId}
                  entry={entry}
                  activeKinds={activeKinds}
                  byKind={byKind}
                  expanded={expanded?.agentId === entry.agentId ? expanded.kind : null}
                  expandedSections={expandedSections}
                  onToggle={kind => setExpanded(current => current?.agentId === entry.agentId && current.kind === kind ? null : { agentId: entry.agentId, kind })}
                  onNavigateToMember={onNavigateToMember}
                />
              )
            })}
          </tbody>
        </table>
      </div>
    </div>
  )
}

function FragmentRow({ entry, activeKinds, byKind, expanded, expandedSections, onToggle, onNavigateToMember }: {
  entry: { agentId: string; displayName: string; error?: string; sections: PromptSection[] }
  activeKinds: string[]
  byKind: Map<string, PromptSection[]>
  expanded: string | null
  expandedSections: PromptSection[]
  onToggle: (kind: string) => void
  onNavigateToMember?: (agentId: string) => void
}) {
  return (
    <>
      <tr>
        <th scope="row">
          {onNavigateToMember ? (
            <button type="button" className="pm-team-matrix-member" onClick={() => onNavigateToMember(entry.agentId)}>
              {entry.displayName}
            </button>
          ) : <span className="pm-team-matrix-member">{entry.displayName}</span>}
          {entry.error && <small className="pm-team-matrix-error"><XCircle size={13} aria-hidden="true" />{entry.error}</small>}
        </th>
        {activeKinds.map(kind => {
          const sections = byKind.get(kind) ?? []
          const chars = sections.reduce((sum, section) => sum + section.content.length, 0)
          const count = sections.length
          const status = promptSizeStatus(chars, count)
          const open = expanded === kind
          return (
            <td key={kind}>
              {entry.error ? <span className="pm-team-matrix-missing" title="Member prompt unavailable">—</span>
                : count > 0 ? (
                  <button type="button" className="pm-team-matrix-cell" data-status={status} aria-pressed={open}
                    title={`${count} section${count > 1 ? 's' : ''}, ${chars.toLocaleString()} chars`}
                    onClick={() => onToggle(kind)}>
                    {status === 'healthy' ? <Check size={14} aria-hidden="true" /> : status === 'too-large' ? <XCircle size={14} aria-hidden="true" /> : <AlertTriangle size={14} aria-hidden="true" />}
                    {chars.toLocaleString()}
                  </button>
                ) : <span className="pm-team-matrix-missing" title="Missing"><AlertTriangle size={14} aria-hidden="true" /><span className="sr-only">Missing</span></span>}
            </td>
          )
        })}
      </tr>
      {expanded && expandedSections.length > 0 && (
        <tr className="pm-team-matrix-expanded">
          <td colSpan={activeKinds.length + 1}>
            <div className="pm-team-matrix-sections">
              {expandedSections.map((section, index) => (
                <details key={`${section.kind}-${section.label}-${index}`} open={index === 0}>
                  <summary>
                    <span><strong>{sectionLabel(section)}</strong><small>{section.kind}{section.sourcePath ? ` · ${section.sourcePath.split(/[\\/]/).pop()}` : ''}</small></span>
                    <small>{section.content.length.toLocaleString()} chars</small>
                  </summary>
                  <div className="pm-team-matrix-content"><MarkdownRenderer content={section.content} /></div>
                </details>
              ))}
            </div>
          </td>
        </tr>
      )}
    </>
  )
}
