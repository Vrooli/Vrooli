import { Button, Note, cx } from '@vrooli/compute-ui';
import type { Task } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import { useState } from 'react';
import { CapacityOperations } from '../capacity/components/CapacityOperations';
import { PoolAtlas } from '../capacity/components/PoolAtlas';
import { UsageHeatmap } from '../capacity/components/UsageHeatmap';
import { hostClockNote, hostClockOf, orderPools, parseInstant, poolKind, poolName } from '../capacity/capacityFormat';
import { useCapacity } from '../capacity/hooks/useCapacity';
import { useCapacityInsights } from '../capacity/hooks/useCapacityInsights';
import type { PoolUsage } from '../capacity/types';
import { Forecast } from './Forecast';
import { KeptForApps } from './KeptForApps';

const kindOf = (pool: PoolUsage) => poolKind(pool.resourceKind || pool.pool);

/** Processor, memory, then each graphics card. */
const inReadingOrder = (pools: PoolUsage[]): PoolUsage[] => {
  const ordered = orderPools(pools);
  return (['cpu', 'ram', 'vram'] as const).flatMap(kind => ordered.filter(pool => kindOf(pool) === kind));
};

/**
 * What System Monitor knows about one computer: what is free, the day ahead,
 * its usual week and what is held for apps. It reads whichever computer the
 * app is on, so draw it only once that one may be read.
 */
export function OneComputer({ tasks }: { tasks: readonly Task[] }) {
  const capacity = useCapacity();
  const insights = useCapacityInsights();
  const [part, setPart] = useState<string>();
  const [detailsOpen, setDetailsOpen] = useState(false);
  const { overview } = capacity;
  const { usage } = insights;
  const pools = usage ? inReadingOrder(usage.pools) : [];
  // Graphics memory is the part most often short, so it shows first where there is any.
  const chosen = pools.find(pool => pool.pool === part) ?? pools.find(pool => kindOf(pool) === 'vram') ?? pools.at(-1);
  const clock = hostClockOf(usage);
  const clockNote = usage ? hostClockNote(clock, parseInstant(usage.observedAt) ?? new Date()) : '';
  const problem = insights.usageError ?? capacity.error;
  const known = usage !== null || overview !== null;
  const refresh = () => {
    void capacity.refresh();
    void capacity.refreshPolicy();
    void insights.refresh();
  };

  return (
    <div className="plan-one">
      {problem && (
        <div className="plan-stale" role="alert">
          <Note hot>{known ? 'Some of this may be old.' : 'This computer’s readings couldn’t be read.'} {problem}</Note>
          <Button busy={capacity.isLoading || insights.isLoading} onClick={refresh}>Try now</Button>
        </div>
      )}
      {overview && overview.sensingAvailable && overview.warnings.map(warning => <Note key={warning} hot>{warning}</Note>)}
      {!known && !problem && <p className="plan-none" role="status">Reading this computer…</p>}
      <PoolAtlas
        pools={pools}
        gpus={overview?.gpus ?? []}
        sensingAvailable={overview?.sensingAvailable ?? false}
        overviewLoaded={overview !== null}
        warnings={overview?.warnings ?? []}
      />
      {chosen && <Forecast pools={pools} chosen={chosen} onChoose={setPart} tasks={tasks} />}
      <div className={cx(usage !== null && chosen !== undefined && 'plan-cols')}>
        {usage && chosen && clock && (
          <UsageHeatmap pool={chosen} name={poolName(chosen, pools)} quietHours={usage.quietHours} observedAt={usage.observedAt} clock={clock} />
        )}
        <KeptForApps overview={overview} failed={capacity.error !== null} detailsOpen={detailsOpen} onDetails={() => { setDetailsOpen(open => !open); }} />
      </div>
      {detailsOpen && (
        <CapacityOperations
          overview={overview}
          reconciliation={capacity.reconciliation}
          reconciliationError={capacity.reconciliationError}
          sensingAvailable={overview?.sensingAvailable ?? false}
          queue={insights.queue}
          queueError={insights.queueError}
          footprints={insights.footprints}
          footprintsError={insights.footprintsError}
          policy={capacity.policy}
          isPolicyLoading={capacity.isPolicyLoading}
          policyError={capacity.policyError ?? capacity.policyLoadError}
          policyOutcomeUnknown={capacity.policyOutcomeUnknown}
          isSavingPolicy={capacity.isSavingPolicy}
          isLoading={insights.isLoading}
          clock={clock}
          onRefreshFindings={() => { void capacity.refresh(); }}
          onRefreshPolicy={() => { void capacity.refreshPolicy(); }}
          onRefreshInsights={() => { void insights.refresh(); }}
          onSavePolicy={(key, value) => { void capacity.savePolicy(key, value); }}
          onAcknowledgePolicyReadback={capacity.acknowledgePolicyReadback}
        />
      )}
      {clockNote && <p className="plan-none">{clockNote.replace("the machine's", 'this computer’s')}</p>}
    </div>
  );
}
