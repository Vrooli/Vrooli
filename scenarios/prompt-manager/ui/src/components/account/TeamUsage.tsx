import { SupportReport } from './SupportReport'
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { api } from '@/lib/api'
import { getTeamRunAccounting } from '@/services/heartbeatService'
import { RunEstimate } from './RunEstimate'

const date = new Intl.DateTimeFormat(undefined,{ month:'short',day:'numeric',hour:'numeric',minute:'2-digit' })

const options = { gcTime:0, retry:false, refetchOnWindowFocus:false, refetchOnReconnect:false }

export default function TeamUsage({ scope }: { scope:string }) {
  const [team, select] = useState('')
  const teams = useQuery({ ...options, queryKey:['usage-teams',scope], queryFn:() => api.getTeams() })
  const selected = teams.data?.find(item => item.id === team)
  const report = useQuery({
    ...options, queryKey:['team-usage',scope,team], enabled:Boolean(selected),
    queryFn:() => getTeamRunAccounting(team),
  })
  if (teams.isError) return <><p role="alert">Teams unavailable. <button onClick={() => void teams.refetch()}>Try again</button></p>
    <SupportReport area="usage" status="team_list_unavailable" /></>
  if (!teams.data) return <p role="status">Checking teams…</p>
  if (!teams.data.length) return <p>No teams available for usage reports.</p>
  const names = new Set<string>()
  const duplicates = new Set<string>()
  for (const {displayName} of teams.data) {
    if (names.has(displayName)) duplicates.add(displayName)
    names.add(displayName)
  }
  const data = report.data
  return <div className="space-y-2">
    <label className="block">Team
      <select className="mt-1 block min-h-11 w-full rounded-lg border border-border bg-card px-2" value={selected?.id ?? ''} onChange={event => select(event.target.value)}>
        <option value="">Choose a team</option>
        {teams.data.map(item => <option key={item.id} value={item.id}>{item.displayName || item.id}{item.displayName && duplicates.has(item.displayName) && ' · ' + item.id}</option>)}
      </select>
    </label>
    {selected && (report.isError ? <><p role="alert">Couldn’t verify usage. <button className="min-h-11 underline" onClick={() => void report.refetch()}>Try again</button></p>
        <SupportReport area="usage" status="usage_unverified" /></>
      : report.isFetching || !data ? <p role="status">Checking reported usage…</p>
      : <>
        <div className="flex flex-wrap items-center justify-between gap-1">
          <span className="text-sm">{date.format(new Date(data.windowStart))} – {date.format(new Date(data.windowEnd))}</span>
          <button type="button" className="min-h-11 font-semibold underline" onClick={() => void report.refetch()}>Refresh usage</button>
        </div>
        <RunEstimate data={data}/>
        <details>
          <summary className="cursor-pointer py-3 font-medium">What this estimate covers</summary>
          <p>Recorded runs started in this window. Their current state was checked separately, so this is not a snapshot of all team activity.</p>
          <dl className="my-2 space-y-1">
            <div className="flex justify-between gap-2"><dt>Runs checked</dt><dd>{data.observedRuns}</dd></div>
            <div className="flex justify-between gap-2"><dt>Runs unavailable</dt><dd>{data.unavailableRuns}</dd></div>
            <div className="flex justify-between gap-2"><dt>Runs not checked</dt><dd>{data.unqueriedRuns}</dd></div>
            <div className="flex justify-between gap-2"><dt>Runs reporting a cost estimate</dt><dd>{data.usage.reportedCostRuns}</dd></div>
          </dl>
          <p>History is a bounded sample and may omit runs. Repeated records can be included in the reporting count, but are counted once in the estimate when identified.</p>
          <p>Token totals and actual charges cannot be verified from these run summaries.</p>
        </details>
        <details>
          <summary className="cursor-pointer py-3 font-medium">Models used</summary>
          <dl className="space-y-1 break-words">
            {Object.entries(data.actualModels).map(([model,count]) => <div key={model} className="flex justify-between gap-2"><dt className="min-w-0">{model}</dt><dd>{count}</dd></div>)}
            {!!data.unknownModelExecutions && <div className="flex justify-between"><dt>Unknown model</dt><dd>{data.unknownModelExecutions}</dd></div>}
          </dl>
          {!data.observedExecutions && <p>No executions could be verified.</p>}
        </details>
      </>)}
  </div>
}
