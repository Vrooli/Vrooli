import { Button } from '@vrooli/react-component-library/Button/2';
import { ButtonGroup } from '@vrooli/react-component-library/ButtonGroup/1';
import { DescriptionList } from '@vrooli/react-component-library/DescriptionList/1';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import {
  NOT_READ,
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
}

const ORDERS: Array<{ order: ConsumerOrder; label: string }> = [
  { order: 'memory', label: 'Memory' },
  { order: 'cpu', label: 'CPU' },
  { order: 'tasks', label: 'Tasks' },
];

const count = (n: number, one: string, many: string) => `${String(n)} ${n === 1 ? one : many}`;

/**
 * "Who is using the machine?" One sentence of totals, the units leading on
 * CPU and on tasks (a runaway hides from a memory-ordered list), then the
 * heaviest units with what each uses and what its claims reserve. Every
 * figure is the engine's; one the host did not expose reads "not read".
 */
export const ConsumersPanel = ({ consumers, order, onOrderChange, isLoading, topUnits = 8 }: ConsumersPanelProps) => {
  const units = consumers.consumers;
  const shared = sharedConsumerNames(units);
  const shown = units.slice(0, topUnits);
  const folded = units.slice(topUnits);
  const unlisted = Math.max(consumers.units - units.length, 0);
  const claiming = consumers.claiming;

  return (
    <SurfaceCard className="consumers cap-meaning">
      <p className="consumers__totals">
        {consumers.units === 0 ? 'No units were found on this host.' : (
          <>
            <span className="cap-number">{count(consumers.units, 'unit holds', 'units hold')}</span>{' '}
            <span className="cap-number">{formatPoolAmount('ram', consumers.totalMemoryBytes)}</span> of memory that cannot be dropped,
            use <span className="cap-number">{formatPoolAmount('cpu', consumers.totalCpuMillis)}</span> and
            run <span className="cap-number">{count(toNumber(consumers.totalTasks), 'task', 'tasks')}</span>;{' '}
            {claiming === 0 ? 'none holds a claim' : `${String(claiming)} ${claiming === 1 ? 'holds a claim' : 'hold claims'}`}.
          </>
        )}
      </p>
      <p className="consumers__leaders">
        <Leader label="Most CPU" unit={consumers.mostCpu} figure={unit => formatConsumerCores(unit.cpuMillis)} shared={shared} />
        <Leader label="Most tasks" unit={consumers.mostTasks} figure={unit => formatConsumerTasks(unit.tasks)} shared={shared} />
      </p>

      <ButtonGroup label="Order units by" variant="segmented" collapse="never" className="consumers__orders">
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

      <div aria-busy={isLoading}>
        <ul className="consumers__units">
          {shown.map(unit => <UnitRow key={unit.scope} unit={unit} shared={shared} />)}
        </ul>
        {folded.length > 0 && (
          <details className="consumers__more capacity-disclosure">
            <summary>Show {count(folded.length, 'more unit', 'more units')}</summary>
            <ul className="consumers__units">
              {folded.map(unit => <UnitRow key={unit.scope} unit={unit} shared={shared} />)}
            </ul>
          </details>
        )}
      </div>
      {unlisted > 0 && (
        <p className="consumers__note">{count(unlisted, 'more unit ranks', 'more units rank')} lower and {unlisted === 1 ? 'is' : 'are'} not listed.</p>
      )}
      <p className="consumers__note">
        CPU is averaged over {consumers.windowSeconds.toFixed(1)} s. Memory is what cannot be dropped without swapping; cache gives way under pressure.
      </p>
    </SurfaceCard>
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

const UnitRow = ({ unit, shared }: { unit: CapacityConsumer; shared: Set<string> }) => (
  <li className="consumers__unit">
    <p className="consumers__name" title={unit.scope}>{consumerLabel(unit, shared)}</p>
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
  </li>
);
