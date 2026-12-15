import { useState, type ReactNode } from 'react';
import { ChevronRight } from 'lucide-react';
import { Button } from '@vrooli/react-component-library/Button/2';
import { ButtonGroup } from '@vrooli/react-component-library/ButtonGroup/1';
import { DescriptionList } from '@vrooli/react-component-library/DescriptionList/1';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import {
  NOT_READ,
  formatClock,
  consumerLabel,
  describeReserved,
  formatConsumerBytes,
  formatConsumerCores,
  formatConsumerTasks,
  formatPoolAmount,
  sharedConsumerNames,
  toNumber,
} from '../capacityFormat';
import type { CapacityConsumer, CapacityConsumers, ConsumerOrder } from '../types';
import './capacityMeaning.css';
import './ConsumersPanel.css';

interface ConsumersPanelProps {
  consumers: CapacityConsumers;
  /** The order the reader chose; the engine returns the units in it. */
  order: ConsumerOrder;
  onOrderChange: (order: ConsumerOrder) => void;
  /** Whether a read in the chosen order is still on its way. */
  isLoading: boolean;
  /** Units shown before the rest fold away. */
  topUnits?: number;
  refresh?: ReactNode;
}

const ORDERS: Array<{ order: ConsumerOrder; label: string }> = [
  { order: 'memory', label: 'Memory' },
  { order: 'cpu', label: 'CPU' },
  { order: 'tasks', label: 'Tasks' },
];

const count = (n: number, one: string, many: string) => `${String(n)} ${n === 1 ? one : many}`;

const filters = ['All', 'With claims', 'No claims'] as const;

function measure(unit: CapacityConsumer, order: ConsumerOrder) {
  return order === 'cpu' ? unit.cpuMillis : order === 'tasks' ? unit.tasks : unit.memoryBytes;
}

function reserved(unit: CapacityConsumer, order: ConsumerOrder) {
  return order === 'tasks' ? 0n : unit.claimed[order === 'memory' ? 'ram' : 'cpu'] ?? 0n;
}

export const ConsumersPanel = ({ consumers, order, onOrderChange, isLoading, topUnits = 8, refresh }: ConsumersPanelProps) => {
  const ranking = consumers.rankings.find(rank => rank.sort === order) ?? consumers;
  const units = ranking.consumers;
  const memoryUnits = consumers.rankings.find(rank => rank.sort === 'memory')?.consumers ?? consumers.consumers;
  const shared = sharedConsumerNames(units);
  const [expanded, setExpanded] = useState(false);
  const [filter, setFilter] = useState<typeof filters[number]>('All');
  const matches = units.filter(unit => filter === 'All' || (filter === 'With claims') === (unit.claims > 0));
  const unlisted = Math.max(consumers.units - units.length, 0);
  const claiming = consumers.claiming;
  // Only ranked units have individual readings. Keep the remainder separate,
  // even if every listed unit is unclaimed. It is still occupied memory.
  const measured = (unit: CapacityConsumer) => unit.memoryBytes > 0n ? unit.memoryBytes : 0n;
  const segments = memoryUnits.slice(0, topUnits).map(unit => ({ key: unit.scope, claimed: unit.claims > 0, bytes: measured(unit) }));
  // Preserve the first rows as separate segments. Group the long tail by
  // claim status so subpixel dividers don't swallow small readings on phones.
  const tail = memoryUnits.slice(topUnits);
  for (const claimed of [true, false]) {
    const bytes = tail.reduce((sum, unit) => (unit.claims > 0) === claimed ? sum + measured(unit) : sum, 0n);
    segments.push({ key: claimed ? 'claimed' : 'unclaimed', claimed, bytes });
  }
  const withClaims = memoryUnits.reduce((sum, unit) => unit.claims ? sum + measured(unit) : sum, 0n);
  const withoutClaims = memoryUnits.reduce((sum, unit) => unit.claims ? sum : sum + measured(unit), 0n);
  const remainder = consumers.totalMemoryBytes - withClaims - withoutClaims;
  const metric = ranking.sort === 'cpu' || ranking.sort === 'tasks' || ranking.sort === 'memory' ? ranking.sort : order;
  const scale = Math.max(1, ...units.flatMap(unit => [Number(measure(unit, metric)), Number(reserved(unit, metric))]));
  const rows = (list: CapacityConsumer[]) => (
    <ul className="consumers__units">
      {list.map(unit => <UnitRow key={unit.scope} unit={unit} shared={shared} metric={metric} scale={scale} />)}
    </ul>
  );
  return (
    <div className="consumers">
      <div className="record-heading">
        <ButtonGroup label="Filter listed units" variant="segmented" collapse="never" className="record-tabs">
          {filters.map(choice => <Button key={choice} size="sm" variant="ghost" aria-pressed={choice === filter}
            onClick={() => { setFilter(choice); }}>{choice}</Button>)}
        </ButtonGroup>
        {refresh}
      </div>
      <SurfaceCard className="record-card record-card--lead">
        <div className="record-heading">
          <h2>Memory by workload</h2>
          {formatClock(consumers.observedAt) && <time dateTime={consumers.observedAt}>{formatClock(consumers.observedAt)} · Local</time>}
        </div>
        {consumers.units > 0 && <p>
          {formatPoolAmount('ram', consumers.totalMemoryBytes)} measured across {count(consumers.units, 'unit', 'units')}.
          {' '}{count(claiming, 'unit has', 'units have')} active claims.
        </p>}
        {consumers.totalMemoryBytes > 0n && <>
          <div className="consumers__stack" aria-hidden="true">
            {segments.filter(segment => segment.bytes > 0n).map(segment =>
              <span key={segment.key} data-claim={segment.claimed} style={{ flexGrow: Number(segment.bytes) }} />)}
            {remainder > 0n && <span style={{ flexGrow: Number(remainder) }} />}
          </div>
          <div className="record-key">
            <span data-claim="true">With claims <b>{formatPoolAmount('ram', withClaims)}</b></span>
            <span data-claim="false">No claims <b>{formatPoolAmount('ram', withoutClaims)}</b></span>
            {remainder > 0n && <span>Unlisted <b>{formatPoolAmount('ram', remainder)}</b></span>}
          </div>
        </>}
        {!consumers.units && <p>No units were found on this host.</p>}
      </SurfaceCard>
      <SurfaceCard className="record-card">
        <div className="record-heading">
          <h2>Units</h2>
          <ButtonGroup label="Order units by" variant="segmented" collapse="never" className="record-tabs">
            {ORDERS.map(choice => (
              <Button
                key={choice.order}
                type="button"
                size="sm"
                variant="ghost"
                aria-pressed={choice.order === order}
                onClick={() => { onOrderChange(choice.order); }}
              >
                {choice.label}
              </Button>
            ))}
          </ButtonGroup>
        </div>
        <div aria-busy={isLoading}>
          {metric !== order && <p role="status">Showing the last reading by {metric === 'cpu' ? 'CPU' : metric}.</p>}
          {rows(matches.slice(0, topUnits))}
          {!matches.length && consumers.units > 0 && <p role="status">No matching units in the top {units.length}.</p>}
          {matches.length > topUnits && (
            <details className="consumers__more" onToggle={event => { setExpanded(event.currentTarget.open); }}>
              <summary>Show {count(matches.length - topUnits, 'more unit', 'more units')}</summary>
              {expanded && rows(matches.slice(topUnits))}
            </details>
          )}
        </div>
        {unlisted > 0 && <p>{count(unlisted, 'more unit ranks', 'more units rank')} lower and {unlisted === 1 ? 'is' : 'are'} not listed.</p>}
        <details className="consumers__more">
          <summary>How usage and claims are counted</summary>
          <p className="consumers__totals">
            {consumers.units > 0 && (
              <>
                <span className="cap-number">{count(consumers.units, 'unit holds', 'units hold')}</span>{' '}
                <span className="cap-number">{formatPoolAmount('ram', consumers.totalMemoryBytes)}</span> of memory that cannot be dropped,
                use <span className="cap-number">{formatConsumerCores(consumers.totalCpuMillis)}</span> and
                run <span className="cap-number">{count(toNumber(consumers.totalTasks), 'task', 'tasks')}</span>;{' '}
                {claiming === 0 ? 'none holds a claim' : `${String(claiming)} ${claiming === 1 ? 'holds a claim' : 'hold claims'}`}.
              </>
            )}
          </p>
          <p className="consumers__leaders">
            <Leader label="Most CPU" unit={consumers.mostCpu} figure={unit => formatConsumerCores(unit.cpuMillis)} shared={shared} />
            <Leader label="Most tasks" unit={consumers.mostTasks} figure={unit => formatConsumerTasks(unit.tasks)} shared={shared} />
          </p>

          <p>Claims may cover any resource. Purple marks show reservations for the resource shown in the bars.
            CPU is averaged over {consumers.windowSeconds.toFixed(1)} s. Totals exclude unread values.</p>
        </details>
      </SurfaceCard>
    </div>
  );
};

interface LeaderProps {
  label: string;
  unit: CapacityConsumer | undefined;
  figure: (unit: CapacityConsumer) => string;
  shared: Set<string>;
}

const Leader = ({ label, unit, figure, shared }: LeaderProps) => (
  <span className="consumers__leader">
    {label}: {unit ? <><strong>{consumerLabel(unit, shared)}</strong>, <span className="cap-number">{figure(unit)}</span></> : 'none measured'}.
  </span>
);

interface UnitRowProps {
  unit: CapacityConsumer;
  shared: Set<string>;
  metric: ConsumerOrder;
  scale: number;
}

function UnitRow({ unit, shared, metric, scale }: UnitRowProps) {
  const [open, setOpen] = useState(false);
  const used = measure(unit, metric);
  const grant = reserved(unit, metric);
  const cpuFirst = metric === 'cpu';
  const format = cpuFirst ? formatConsumerCores : formatConsumerBytes;
  const exceeded = grant > 0n && used > grant;
  const status = exceeded ? format(used - grant) + ' over'
    : grant > 0n ? format(grant) + ' reserved'
    : unit.claims > 0 ? 'Has claims' : 'No claim';
  const width = (value: bigint) => `${String(Number(value) / scale * 100)}%`;
  return (
    <li className="consumers__unit">
      <details onToggle={event => { setOpen(event.currentTarget.open); }}>
        <summary className="record-row" data-claim={unit.claims > 0}>
          <span>
            <span className="consumers__name" title={unit.scope}>{consumerLabel(unit, shared)}</span>
            <small>{formatConsumerTasks(unit.tasks)} tasks</small>
          </span>
          <span className="consumers__track" aria-hidden="true">
            {used > 0n && <span style={{ width: width(used) }} />}
            {grant > 0n && <i style={{ left: width(grant) }} />}
          </span>
          <span>{cpuFirst ? formatConsumerCores(unit.cpuMillis) : formatConsumerBytes(unit.memoryBytes)}
            <small className="consumers__status" data-exceeded={exceeded}>{status}</small>
          </span>
          <span>{cpuFirst ? formatConsumerBytes(unit.memoryBytes) : formatConsumerCores(unit.cpuMillis)}
            <small>{cpuFirst ? 'Memory' : 'CPU use'}</small>
          </span>
          <ChevronRight size={16} aria-hidden="true" />
        </summary>
        {open && <div className="consumers__detail">
          <DescriptionList appearance="plain" density="compact" entries={[
            { term: 'Memory', description: formatConsumerBytes(unit.memoryBytes) },
            { term: 'Cache', description: formatConsumerBytes(unit.cacheBytes) },
            { term: 'Swap', description: formatConsumerBytes(unit.swapBytes) },
            { term: 'CPU', description: formatConsumerCores(unit.cpuMillis) },
            { term: 'Tasks', description: formatConsumerTasks(unit.tasks) },
          ].map(entry => ({
            ...entry,
            description: entry.description === NOT_READ
              ? <span className="consumers__unread">{entry.description}</span>
              : <span className="cap-number">{entry.description}</span>,
          }))} />
          <p className="consumers__claims">{describeReserved(unit)}</p>
          <p>{unit.scope}</p>
        </div>}
      </details>
    </li>
  );
}
