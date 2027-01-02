import { formatEstimate } from '@/services/formatEstimate'
import { RunTask } from './RunTask'
import { isOwnerId } from '@/services/runIdentity'
import { RunDecisions } from './RunDecisions'
import { AgentOutput } from '@/components/chat/AgentOutput'
import { useQuery } from '@tanstack/react-query'
import { ArrowLeft, ArrowUpRight, RefreshCw } from 'lucide-react'
import { Link } from 'react-router-dom'
import { runDetailPath } from '@/app/routes/route-paths'
import { useRunDuration } from '@/hooks/useRunDuration'
import type { ChatOrigin } from '@/app/routes/useWorkEntry'
import { chatDestinations } from '../data/chatDestinations'
import { getRunReport, verifySavedTarget } from '@/services/heartbeatService'
import { RunTimeline } from './RunTimeline'
import type { WorldRoster } from '../data/roster'

function statusLabel(status: string) {
  if (status === 'needs_review') return 'Needs review'
  if (status === 'approval_pending') return 'Awaiting approval'
  return status.replace(/_/g, ' ').replace(/^./, value => value.toUpperCase())
}

function statusTone(status: string) {
  if (status === 'failed') return 'rose'
  if (status === 'needs_review' || status === 'approval_pending') return 'gold'
  if (status === 'completed') return 'mint'
  return undefined
}

export function RunReport({ scope, id, roster, chat, onBack }: {
  chat?: ChatOrigin; scope: string; id: string; roster: WorldRoster; onBack: () => void
}) {
  const member = chat ? chatDestinations(roster).get(chat.key)?.member : undefined
  const query = useQuery({
    queryKey: ['world','report',scope,id,chat],
    enabled: !chat || Boolean(member),
    queryFn: async ({ signal }) => {
      if (chat) {
        if (!member) throw new Error('Unknown conversation')
        await verifySavedTarget(id, { agentId:member.id, teamId:member.teamId, firstRequestId:chat.requestId }, signal)
      }
      return getRunReport(id)
    },
    gcTime: 0, retry: false, refetchOnWindowFocus: false,
  })
  const report = query.isError ? undefined : query.data
  const run = report?.run
  const duration = useRunDuration(run)
  const agent = roster.agents.find(a => a.id === run?.agentId)?.name ?? run?.agentId
  const team = roster.teams.find(t => t.id === run?.teamId)?.name ?? run?.teamId
  const cost = run?.reportedSummary?.costEstimate
  return <>
    <div className="pm-report-nav">
      <button type="button" autoFocus onClick={onBack}><ArrowLeft size={18} />{chat ? 'Back to chat' : 'Activity'}</button>
      <strong>Run report</strong>
      <button type="button" aria-label="Refresh run report" disabled={query.isFetching || Boolean(chat && !member)} onClick={() => void query.refetch()}><RefreshCw size={18} /></button>
    </div>
    {chat && !member ? <p role="status">{roster.ready ? 'This chat is unavailable. Return to Chats to choose another.' : 'Checking the conversation…'}</p>
      : query.isError ? <p role="alert">Couldn’t verify this run. Refresh the report or go back.</p>
      : !report || !run ? <p role="status">Opening run report…</p>
      : <article className="pm-report" aria-label="Run report">
        <span className="pm-worlds-pill pm-report-status" data-tone={statusTone(run.status)}>{statusLabel(run.status)}</span>
        <h2>{agent || run.tag || 'Heartbeat run'}</h2>
        <p>{[team, run.actualModel, run.startedAt && new Date(run.startedAt).toLocaleString()].filter(Boolean).join(' · ')}</p>
        <section>
          <h3>Agent output</h3>
          {report.output ? <div className="pm-report-output"><AgentOutput text={report.output.text} /></div> :
            <p>{report.ambiguous ? 'Agent Manager found more than one possible final reply. Review the execution history.' :
              'Agent Manager hasn’t identified a final reply for this run.'}</p>}
          {run.error && <div className="pm-report-error"><strong>Run error</strong><p>{run.error}</p></div>}
          {run.stopReason && <p>Stop reason · {run.stopReason}</p>}
          {report.files.length > 0 && <details>
            <summary>Reported file changes</summary>
            {report.files.map(group => <div key={group.label}><strong>{group.label}</strong>
              {group.paths?.map((path,index) => <code key={index}><bdi>{path}</bdi></code>)}</div>)}
          </details>}
          <RunDecisions run={run} />
          <Link to={runDetailPath(id)} state={{workScope:scope, fromReport:true}}>Execution history <ArrowUpRight size={18} /></Link>
        </section>
        {isOwnerId(id) && isOwnerId(run.taskId) && <RunTask key={run.taskId} scope={scope} runId={id} taskId={run.taskId} />}
        <RunTimeline id={id} scope={scope} startedAt={run.startedAt} endedAt={run.endedAt} />
        <section>
          <h3>Reported usage</h3>
          <dl>
            <div><dt>Duration</dt><dd>{duration ?? 'Unknown'}</dd></div>
            <div><dt>Model</dt><dd>{run.actualModel || 'Unknown'}</dd></div>
            <div><dt>Tokens</dt><dd>{run.reportedSummary?.tokensUsed?.toLocaleString() ?? 'Unknown'}</dd></div>
            <div><dt>Estimated cost</dt><dd>{formatEstimate(cost)}</dd></div>
          </dl>
          <p>Estimates come from the run record. Check your provider for actual charges.</p>
          <details><summary>Source details</summary>
            <dl>
              <div><dt>Run</dt><dd>{id}</dd></div>
              {report.output?.candidate && <div><dt>Selected reply</dt><dd>{report.output.candidate}</dd></div>}
              {run.harnessKind && <div><dt>Runner</dt><dd>{run.harnessKind}</dd></div>}
              {run.endedAt && <div><dt>Ended</dt><dd>{new Date(run.endedAt).toLocaleString()}</dd></div>}
            </dl>
          </details>
        </section>
      </article>}
  </>
}
