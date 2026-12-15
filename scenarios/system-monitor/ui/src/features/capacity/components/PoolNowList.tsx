import { DescriptionList } from '@vrooli/react-component-library/DescriptionList/1';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { formatAmountBytes, formatPoolAmount, percentOf, poolShortLabel, toNumber } from '../capacityFormat';
import type { GpuCapacity, PoolUsage } from '../types';
import './capacityMeaning.css';
import './PoolNowList.css';

interface PoolNowListProps {
  /** Pools in reading order (GPUs, memory, CPU). */
  pools: PoolUsage[];
  /** The device's own GPU readings, for names and what the device reports. */
  gpus: GpuCapacity[];
}

const poolTitle = (pool: PoolUsage) => {
  const short = poolShortLabel(pool.pool, pool.gpuIndex);
  if (pool.resourceKind === 'vram' || pool.pool.startsWith('vram')) return `${short} memory`;
  return short;
};

/**
 * "How full is the machine right now?" One compact bar per pool: firm use
 * (will not give way), use that gives way (idle models, deferred work), and
 * free, each with its real amount. Every figure is the broker's own reading.
 */
export const PoolNowList = ({ pools, gpus }: PoolNowListProps) => {
  const gpuByIndex = new Map(gpus.map(gpu => [gpu.index, gpu]));
  const pooledGpus = new Set(pools.filter(pool => pool.gpuIndex !== undefined).map(pool => pool.gpuIndex));
  const unpooledGpus = gpus.filter(gpu => !pooledGpus.has(gpu.index));

  return (
    <SurfaceCard className="pool-now cap-meaning">
      <ul className="pool-now__list">
        {pools.map(pool => {
          const gpu = pool.gpuIndex === undefined ? undefined : gpuByIndex.get(pool.gpuIndex);
          return <PoolNowRow key={pool.pool} pool={pool} title={poolTitle(pool)} gpu={gpu} />;
        })}
        {unpooledGpus.map(gpu => (
          <li key={`gpu-${String(gpu.index)}`} className="pool-now__row">
            <div className="pool-now__head">
              <h4 className="pool-now__title">GPU {gpu.index} memory</h4>
              <span className="pool-now__device" title={gpu.name}>{gpu.name || 'unknown device'}</span>
            </div>
            <p className="pool-now__note">
              The broker has no reading for this GPU yet. The device reports{' '}
              <span className="cap-number">{formatAmountBytes(gpu.usedBytes)}</span> in use of{' '}
              <span className="cap-number">{formatAmountBytes(gpu.totalBytes)}</span>.
            </p>
          </li>
        ))}
      </ul>
      <p className="pool-now__key" aria-hidden="true">
        <span><span className="cap-swatch" data-meaning="firm" /> In use, will not give way</span>
        <span><span className="cap-swatch" data-meaning="yields" /> In use, gives way (idle models, deferred work)</span>
        <span><span className="cap-swatch" data-meaning="free" /> Free</span>
      </p>
    </SurfaceCard>
  );
};

interface PoolNowRowProps {
  pool: PoolUsage;
  title: string;
  gpu?: GpuCapacity;
}

const PoolNowRow = ({ pool, title, gpu }: PoolNowRowProps) => {
  const total = toNumber(pool.total);
  const now = pool.now;
  const amount = (value: bigint | number) => formatPoolAmount(pool.pool, value);

  if (!now) {
    return (
      <li className="pool-now__row">
        <div className="pool-now__head">
          <h4 className="pool-now__title">{title}</h4>
          {gpu?.name && <span className="pool-now__device" title={gpu.name}>{gpu.name}</span>}
        </div>
        <p className="pool-now__note">
          Not readable right now: the broker could not sense this pool, so no present reading is shown.
          {total > 0 && <> The pool holds <span className="cap-number">{amount(total)}</span>.</>}
          {gpu && <> The device reports <span className="cap-number">{formatAmountBytes(gpu.usedBytes)}</span> in use.</>}
        </p>
      </li>
    );
  }

  const used = toNumber(now.used);
  const firm = Math.min(toNumber(now.firm), used);
  const yields = Math.max(used - firm, 0);
  const free = toNumber(now.free);
  const firmPct = percentOf(firm, total);
  const yieldsPct = Math.min(percentOf(yields, total), 100 - firmPct);
  const usedPct = Math.round(percentOf(used, total));
  const summary = `${title}: ${amount(firm)} in use that will not give way, ${amount(yields)} in use that gives way, ${amount(free)} free, of ${amount(total)}.`;

  return (
    <li className="pool-now__row">
      <div className="pool-now__head">
        <h4 className="pool-now__title">{title}</h4>
        {gpu?.name && <span className="pool-now__device" title={gpu.name}>{gpu.name}</span>}
        <span className="pool-now__headline cap-number">{usedPct}% in use</span>
      </div>
      <div className="cap-bar" role="img" aria-label={summary}>
        <span data-meaning="firm" style={{ width: `${String(firmPct)}%` }} />
        <span data-meaning="yields" style={{ width: `${String(yieldsPct)}%` }} />
      </div>
      <DescriptionList appearance="plain" density="compact" entries={[
        { term: 'Firm', description: amount(firm) },
        { term: 'Gives way', description: amount(yields) },
        { term: 'Free', description: amount(free) },
        { term: 'Total', description: amount(total) },
      ].map(entry => ({ ...entry, description: <span className="cap-number">{entry.description}</span> }))} />
      <p className="pool-now__note">
        Claims hold <span className="cap-number">{amount(now.held)}</span>
        {gpu && <> · the device reports <span className="cap-number">{formatAmountBytes(gpu.usedBytes)}</span> in use</>}
      </p>
    </li>
  );
};
