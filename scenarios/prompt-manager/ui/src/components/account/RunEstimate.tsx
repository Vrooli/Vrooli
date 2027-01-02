import type { TeamRunAccounting } from '@/services/heartbeatService'

import { formatEstimate } from '@/services/formatEstimate'

export function RunEstimate({ data }: { data:TeamRunAccounting }) {
  const { knownRuns, observedRuns, observedExecutions, duplicateExecutions, usage } = data
  return <div className="pm-run-estimate my-3 space-y-2 rounded-xl border border-current/20 p-3 text-sm">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <strong>Estimated cost</strong>
      <strong className="text-lg tabular-nums">{formatEstimate(data.estimatedCostUSD)}</strong>
    </div>
    <p>{observedRuns} of {knownRuns} recorded {knownRuns === 1 ? 'run' : 'runs'} checked · {observedExecutions} distinct {observedExecutions === 1 ? 'execution' : 'executions'}</p>
    <p>{usage.reportedCostRuns === 1 ? '1 run reported an estimate.' : String(usage.reportedCostRuns) + ' runs reported estimates.'} {duplicateExecutions > 0 && 'Repeated records counted once.'}</p>
    <p className="opacity-80">{(data.coverage.partial || usage.partial) && 'Partial history. '}Check your provider for actual charges. Vrooli credits are separate.</p>
  </div>
}
