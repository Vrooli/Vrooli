import { useEffect, useMemo, useState } from 'react';
import { Alert } from '@vrooli/react-component-library/Alert/1';
import {
  DialogBody,
  DialogContent,
  DialogHeader,
  DialogRoot,
  DialogTitle,
} from '@vrooli/react-component-library/Dialog/1';
import {
  formatAmountBytes,
  formatPoolAmount,
  heatLevel,
  percentOf,
  poolGpuIndex,
  poolKind,
  poolSublabel,
  poolTitle,
  toNumber,
} from '../capacityFormat';
import type { GpuCapacity, PoolUsage } from '../types';
import './capacityMeaning.css';
import './PoolAtlas.css';

type FamilyKind = 'memory' | 'cpu' | 'gpu' | 'other';

interface FamilyMeta {
  kind: FamilyKind;
  label: string;
  rank: number;
}

const FAMILY_META: Record<FamilyKind, FamilyMeta> = {
  memory: { kind: 'memory', label: 'Memory', rank: 0 },
  cpu: { kind: 'cpu', label: 'CPU', rank: 1 },
  gpu: { kind: 'gpu', label: 'GPU memory', rank: 2 },
  other: { kind: 'other', label: 'Other pools', rank: 3 },
};

interface AtlasEntry {
  key: string;
  poolName: string;
  family: FamilyKind;
  title: string;
  short: string;
  total: number;
  now: PoolUsage['now'] | null;
  gpu?: GpuCapacity;
  pool?: PoolUsage;
  order: number;
}

interface FamilyStats {
  unknown: boolean;
  partialUnknown: boolean;
  unknownCount: number;
  knownCount: number;
  total: number;
  used: number;
  firm: number;
  held: number;
  free: number;
  yields: number;
  pct: number | null;
}

interface FamilyGroup {
  kind: FamilyKind;
  label: string;
  entries: AtlasEntry[];
  stats: FamilyStats;
}

type SelectedDetail =
  | { kind: 'pool'; key: string }
  | { kind: 'family'; family: FamilyKind }
  | null;

interface PoolAtlasProps {
  /** Pools from the usage record in reading order. */
  pools: PoolUsage[];
  /** Inventory GPUs, including any the usage record does not cover. */
  gpus: GpuCapacity[];
  sensingAvailable: boolean;
  overviewLoaded: boolean;
  usageAvailable: boolean;
  usageLoading: boolean;
  usageError?: string | null;
  warnings?: string[];
}

function familyKindOf(pool: PoolUsage): FamilyKind {
  const kind = poolKind(pool.resourceKind || pool.pool);
  if (kind === 'ram') return 'memory';
  if (kind === 'cpu') return 'cpu';
  if (kind === 'vram') return 'gpu';
  return 'other';
}

function buildEntries(pools: PoolUsage[], gpus: GpuCapacity[]): AtlasEntry[] {
  const gpuByIndex = new Map(gpus.map(gpu => [gpu.index, gpu]));
  const entries: AtlasEntry[] = [];
  const seenGpuIndices = new Set<number>();
  pools.forEach((pool, index) => {
    const family = familyKindOf(pool);
    const gpuIndex = family === 'gpu' ? pool.gpuIndex ?? poolGpuIndex(pool.pool) : pool.gpuIndex;
    if (family === 'gpu' && gpuIndex !== undefined) seenGpuIndices.add(gpuIndex);
    entries.push({
      key: `pool:${pool.pool}`,
      poolName: pool.pool,
      family,
      title: poolTitle(pool),
      short: poolSublabel(pool),
      total: toNumber(pool.total),
      now: pool.now ?? null,
      gpu: gpuIndex === undefined ? undefined : gpuByIndex.get(gpuIndex),
      pool,
      order: index,
    });
  });
  gpus.forEach((gpu, index) => {
    if (seenGpuIndices.has(gpu.index)) return;
    entries.push({
      key: `gpu:${String(gpu.index)}`,
      poolName: `vram:index-${String(gpu.index)}`,
      family: 'gpu',
      title: `GPU ${String(gpu.index)} memory`,
      short: `GPU ${String(gpu.index)}`,
      total: toNumber(gpu.totalBytes),
      now: null,
      gpu,
      order: 1000 + index,
    });
  });
  return entries;
}

function statsFor(entries: AtlasEntry[]): FamilyStats {
  const total = entries.reduce((sum, entry) => sum + entry.total, 0);
  const known = entries.filter(entry => entry.now !== null);
  const unknownCount = entries.length - known.length;
  if (known.length === 0) {
    return {
      unknown: true, partialUnknown: false, unknownCount, knownCount: 0,
      total, used: 0, firm: 0, held: 0, free: 0, yields: 0, pct: null,
    };
  }
  let used = 0;
  let firm = 0;
  let held = 0;
  let free = 0;
  let yields = 0;
  for (const entry of known) {
    const now = entry.now;
    if (!now) continue;
    const entryUsed = toNumber(now.used);
    const entryFirm = Math.min(toNumber(now.firm), entryUsed);
    used += entryUsed;
    firm += entryFirm;
    yields += Math.max(entryUsed - entryFirm, 0);
    held += toNumber(now.held);
    free += toNumber(now.free);
  }
  return {
    unknown: false,
    partialUnknown: unknownCount > 0,
    unknownCount,
    knownCount: known.length,
    total, used, firm, held, free, yields,
    pct: total > 0 ? percentOf(used, total) : null,
  };
}

function groupFamilies(entries: AtlasEntry[]): FamilyGroup[] {
  const groups = new Map<FamilyKind, AtlasEntry[]>();
  for (const entry of entries) {
    const list = groups.get(entry.family) ?? [];
    list.push(entry);
    groups.set(entry.family, list);
  }
  return [...groups.entries()]
    .map(([kind, list]) => ({
      kind,
      label: FAMILY_META[kind].label,
      entries: [...list].sort((a, b) => a.order - b.order),
      stats: statsFor(list),
    }))
    .sort((a, b) => FAMILY_META[a.kind].rank - FAMILY_META[b.kind].rank);
}

const unavailableText = (entry: AtlasEntry): string => {
  if (entry.gpu?.usedBytes !== undefined) {
    return `Measured on device ${formatAmountBytes(entry.gpu.usedBytes)}. Available capacity is unknown.`;
  }
  if (entry.gpu) return 'GPU memory usage is unavailable. Check the device sensor before planning a job.';
  return 'Current usage and available capacity are unknown.';
};

const amountFor = (entry: AtlasEntry, value: bigint | number | undefined): string => formatPoolAmount(entry.poolName, value);

function segBarValues(entry: AtlasEntry): { firm: number; yields: number } | null {
  if (!entry.now) return null;
  const used = toNumber(entry.now.used);
  const firm = Math.min(toNumber(entry.now.firm), used);
  const yields = Math.max(used - firm, 0);
  const firmPct = percentOf(firm, entry.total);
  const yieldsPct = Math.min(percentOf(yields, entry.total), 100 - firmPct);
  return { firm: firmPct, yields: yieldsPct };
}

const entryBar = (entry: AtlasEntry, label: string) => {
  const values = segBarValues(entry);
  if (!values) return <div className="pool-atlas__unknown-track" aria-hidden="true" />;
  const used = toNumber(entry.now?.used);
  const firm = Math.min(toNumber(entry.now?.firm), used);
  const yields = Math.max(used - firm, 0);
  const summary = `${label}: ${amountFor(entry, firm)} cannot yield, ${amountFor(entry, yields)} can yield, ${amountFor(entry, entry.now?.free)} free, of ${amountFor(entry, entry.total)}.`;
  return (
    <div className="cap-bar" role="img" aria-label={summary}>
      <span data-meaning="firm" style={{ width: `${String(values.firm)}%` }} />
      <span data-meaning="yields" style={{ width: `${String(values.yields)}%` }} />
    </div>
  );
};

const familyBar = (group: FamilyGroup) => {
  if (group.stats.unknown) return <div className="pool-atlas__unknown-track" aria-hidden="true" />;
  const unitEntry = group.entries[0];
  if (!unitEntry) return null;
  const firmPct = percentOf(group.stats.firm, group.stats.total);
  const yieldsPct = Math.min(percentOf(group.stats.yields, group.stats.total), 100 - firmPct);
  const label = group.entries.length === 1 ? unitEntry.title : group.label;
  const summary = `${label}: ${amountFor(unitEntry, group.stats.firm)} cannot yield, ${amountFor(unitEntry, group.stats.yields)} can yield, ${amountFor(unitEntry, group.stats.free)} free, of ${amountFor(unitEntry, group.stats.total)}.`;
  return (
    <div className="cap-bar" role="img" aria-label={summary}>
      <span data-meaning="firm" style={{ width: `${String(firmPct)}%` }} />
      <span data-meaning="yields" style={{ width: `${String(yieldsPct)}%` }} />
    </div>
  );
};

function familyCountLabel(group: FamilyGroup): string {
  if (group.entries.length > 1) return `${String(group.entries.length)} ${group.kind === 'gpu' ? 'devices' : 'pools'}`;
  const only = group.entries[0];
  if (only && group.kind === 'gpu') {
    const index = only.gpu?.index ?? poolGpuIndex(only.poolName);
    return index === undefined ? '' : `GPU ${String(index)}`;
  }
  return '';
}

function deviceName(entry: AtlasEntry): string {
  return (entry.gpu?.name ?? '').trim();
}

function detailSubtitle(entry: AtlasEntry): string {
  const device = deviceName(entry);
  if (device) return device;
  if (entry.family === 'memory') return entry.poolName === 'ram' ? 'System memory' : `Memory pool · ${entry.poolName}`;
  if (entry.family === 'cpu') return entry.poolName === 'cpu' ? 'Logical CPU cores' : `CPU pool · ${entry.poolName}`;
  return entry.poolName;
}

const DAYS = [
  { weekday: 1, short: 'Mon', long: 'Monday' },
  { weekday: 2, short: 'Tue', long: 'Tuesday' },
  { weekday: 3, short: 'Wed', long: 'Wednesday' },
  { weekday: 4, short: 'Thu', long: 'Thursday' },
  { weekday: 5, short: 'Fri', long: 'Friday' },
  { weekday: 6, short: 'Sat', long: 'Saturday' },
  { weekday: 0, short: 'Sun', long: 'Sunday' },
] as const;
const HOURS = Array.from({ length: 24 }, (_, hour) => hour);
const pad = (hour: number) => String(hour).padStart(2, '0');

function MiniWeekGrid({ pool, label }: { pool: PoolUsage; label: string }) {
  const weekCell = (weekday: number, hour: number) => pool.week.find(day => day.weekday === weekday)?.firmPct[hour] ?? -1;
  return (
    <div className="usage-heatmap pool-atlas__heat">
      <table className="usage-heatmap__grid usage-heatmap__grid--readonly" aria-label={`Hourly firm use of ${label}, Monday through Sunday`}>
        <caption className="cap-visually-hidden">Highest firm use of {label} in each local hour of the week, as a percent of the pool.</caption>
        <thead>
          <tr>
            <th scope="col"><span className="cap-visually-hidden">Day</span></th>
            {HOURS.map(hour => <th key={hour} scope="col"><span aria-hidden="true">{hour % 6 === 0 ? pad(hour) : ''}</span></th>)}
          </tr>
        </thead>
        <tbody>
          {DAYS.map(day => (
            <tr key={day.weekday}>
              <th scope="row"><abbr title={day.long}>{day.short}</abbr></th>
              {HOURS.map(hour => {
                const pct = weekCell(day.weekday, hour);
                const text = pct < 0 ? 'no history' : `${String(pct)}%`;
                return (
                  <td key={hour} data-level={heatLevel(pct)} title={`${day.short} ${pad(hour)}:00 · ${text}`}>
                    <span className="cap-visually-hidden">{day.short} {pad(hour)}:00: {text}</span>
                  </td>
                );
              })}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function StatsList({ entry }: { entry: AtlasEntry }) {
  const now = entry.now;
  const pins = useMemo(() => {
    if (!now) {
      const rows: Array<[string, string]> = [['Total', amountFor(entry, entry.total)]];
      const measured = entry.gpu?.usedBytes;
      if (measured !== undefined) rows.push(['Measured on device', formatAmountBytes(measured)]);
      return rows;
    }
    const used = toNumber(now.used);
    const firm = Math.min(toNumber(now.firm), used);
    const yields = Math.max(used - firm, 0);
    const rows: Array<[string, string]> = [
      ['Measured', now.measured === undefined ? 'Unavailable' : amountFor(entry, now.measured)],
      ['Accounted for', amountFor(entry, now.used)],
      ['Reserved', amountFor(entry, now.held)],
      ['Cannot yield', amountFor(entry, firm)],
      ['Gives way', amountFor(entry, yields)],
      ['Free', amountFor(entry, now.free)],
      ['Total', amountFor(entry, entry.total)],
    ];
    return rows;
  }, [entry, now]);
  return (
    <dl className="pool-atlas__stats">
      {pins.map(([term, value]) => (
        <div key={term}>
          <dt>{term}</dt>
          <dd className="cap-number">{value}</dd>
        </div>
      ))}
    </dl>
  );
}

function PoolDetail({ entry }: { entry: AtlasEntry }) {
  const subtitle = detailSubtitle(entry);
  const pct = entry.now && entry.total > 0 ? percentOf(toNumber(entry.now.used), entry.total) : null;
  const hasHistory = entry.pool?.week.some(day => day.firmPct.some(value => value >= 0)) ?? false;
  return (
    <div className="pool-atlas__detail">
      <div className={`pool-atlas__detail-hero pool-atlas__accent--${entry.family}`}>
        <div className="pool-atlas__detail-big">
          <div>
            <small title={subtitle}>{subtitle}</small>
          </div>
          <span>{pct === null ? 'Unknown' : `${String(Math.round(pct))}% accounted`}</span>
        </div>
        {entryBar(entry, entry.title)}
        <div className="pool-atlas__detail-free">
          <strong>{entry.now ? `${amountFor(entry, entry.now.free)} free` : 'Unavailable'}</strong>
          <span>of {amountFor(entry, entry.total)} total</span>
        </div>
      </div>
      {!entry.now && <p className="pool-atlas__unavailable">{unavailableText(entry)}</p>}
      <StatsList entry={entry} />
      {entry.pool && (
        hasHistory ? (
          <details className="pool-atlas__week">
            <summary>Week rhythm &amp; full grid for {entry.short}</summary>
            <MiniWeekGrid pool={entry.pool} label={entry.short} />
          </details>
        ) : (
          <p className="pool-atlas__note">No recorded week history for {entry.short} yet.</p>
        )
      )}
      <p className="pool-atlas__note">
        Accounted for counts measured use plus reservations sensors have not seen yet; reserved capacity can overlap measured use. Values are for this reading only.
      </p>
    </div>
  );
}

function FamilyDetail({ group, onPick }: { group: FamilyGroup; onPick: (key: string) => void }) {
  return (
    <div className="pool-atlas__family-stack">
      {group.entries.map(entry => {
        const pct = entry.now && entry.total > 0 ? percentOf(toNumber(entry.now.used), entry.total) : null;
        const device = deviceName(entry);
        return (
          <section key={entry.key} className={`pool-atlas__family-pool pool-atlas__accent--${entry.family}`}>
            <h4><span className="pool-atlas__dot" aria-hidden="true" />{entry.title}{device && <small title={device}>{device}</small>}</h4>
            <div className="pool-atlas__family-row">
              <strong>{entry.now ? `${amountFor(entry, entry.now.free)} free` : 'Unknown'}</strong>
              <span>{pct === null ? 'sensing unavailable' : `${String(Math.round(pct))}% accounted`}</span>
            </div>
            {entryBar(entry, entry.title)}
            {!entry.now && <p className="pool-atlas__unavailable">{unavailableText(entry)}</p>}
            <StatsList entry={entry} />
            <button type="button" className="pool-atlas__inspect" onClick={() => { onPick(entry.key); }}>Inspect {entry.short} <span aria-hidden="true">→</span></button>
          </section>
        );
      })}
    </div>
  );
}

/**
 * The Capacity tab's right-now view: adaptive family tiles for any machine shape
 * (no GPU, several GPUs, several CPU/memory pools, unknown sensing), with a
 * per-pool or whole-family detail drawer.
 */
export const PoolAtlas = ({
  pools, gpus, sensingAvailable, overviewLoaded, usageAvailable, usageLoading, usageError, warnings = [],
}: PoolAtlasProps) => {
  const entries = useMemo(() => buildEntries(pools, gpus), [pools, gpus]);
  const families = useMemo(() => groupFamilies(entries), [entries]);
  const [selected, setSelected] = useState<SelectedDetail>(null);

  useEffect(() => {
    if (!selected) return;
    if (selected.kind === 'pool' && !entries.some(entry => entry.key === selected.key)) setSelected(null);
    if (selected.kind === 'family' && !families.some(family => family.kind === selected.family)) setSelected(null);
  }, [entries, families, selected]);

  const knownFamilies = families.filter(family => family.stats.knownCount > 0);
  const partialFamily = families.find(family => family.stats.unknown || family.stats.partialUnknown);
  const gpuEntries = entries.filter(entry => entry.family === 'gpu');
  const memoryFamily = families.find(family => family.kind === 'memory');
  const cpuFamily = families.find(family => family.kind === 'cpu');

  let verdict = 'Checking current capacity';
  let subtitle = 'Reading the machine’s current pools.';
  let tone: 'good' | 'warn' | 'bad' | 'neutral' = 'neutral';
  let statusLabel = usageLoading ? 'Reading' : 'Live';
  let statusTone: 'good' | 'warn' | 'neutral' = 'neutral';

  if (!usageAvailable) {
    if (usageError) {
      verdict = 'Capacity unavailable';
      subtitle = 'The usage record could not be read; available capacity cannot be confirmed.';
      tone = 'warn';
      statusLabel = 'Unavailable';
      statusTone = 'warn';
    } else if (usageLoading) {
      verdict = 'Checking current capacity';
      subtitle = 'Reading the machine’s current pools.';
      statusLabel = 'Reading';
    }
  } else if (families.length === 0) {
    verdict = 'No pools reported';
    subtitle = 'The broker returned no memory, CPU, or GPU pools for this machine.';
    tone = 'neutral';
  } else if (partialFamily) {
    const allUnknown = families.every(family => family.stats.unknown);
    verdict = allUnknown
      ? 'Capacity is unknown'
      : partialFamily.stats.unknown
        ? `${partialFamily.label} capacity is unknown`
        : `${partialFamily.label} is partly unknown`;
    const knownNames = knownFamilies.map(family => family.label.toLowerCase());
    subtitle = knownNames.length > 0
      ? `${knownNames.join(' and ')} readings are current; ${partialFamily.label.toLowerCase()} free capacity cannot be confirmed.`
      : 'No pool answered with a current reading.';
    tone = 'warn';
    statusLabel = 'Partial reading';
    statusTone = 'warn';
  } else {
    const fullest = knownFamilies.reduce<FamilyGroup | undefined>(
      (best, family) => (!best || (family.stats.pct ?? 0) > (best.stats.pct ?? 0) ? family : best),
      undefined,
    );
    const pct = Math.round(fullest?.stats.pct ?? 0);
    const fullestEntry = fullest?.entries[0];
    let freeText = '0 B';
    if (fullest && fullestEntry) freeText = amountFor(fullestEntry, fullest.stats.free);
    if (pct >= 88) {
      verdict = 'Machine is nearly full';
      tone = 'bad';
      statusTone = 'warn';
    } else if (pct >= 72) {
      verdict = 'Machine is getting full';
      tone = 'warn';
      statusTone = 'warn';
    } else {
      verdict = 'Machine has room';
      tone = 'good';
      statusTone = 'good';
    }
    subtitle = `${fullest?.label ?? 'Capacity'} is ${String(pct)}% accounted for · ${freeText} free`;
    if (!sensingAvailable && overviewLoaded) {
      statusLabel = 'Partial reading';
      statusTone = 'warn';
    } else {
      statusLabel = 'Live';
    }
  }

  if (!usageAvailable && !usageError && !usageLoading) {
    statusLabel = 'Unavailable';
    statusTone = 'warn';
  }
  if (overviewLoaded && !sensingAvailable && usageAvailable && !partialFamily) {
    statusLabel = 'Partial reading';
    statusTone = 'warn';
  }

  const deviceParts: string[] = [];
  if (gpuEntries.length > 0) deviceParts.push(`${String(gpuEntries.length)} GPU${gpuEntries.length === 1 ? '' : 's'}`);
  else if (overviewLoaded && sensingAvailable) deviceParts.push('No GPU');
  if (memoryFamily && memoryFamily.entries[0] && memoryFamily.stats.total > 0) {
    deviceParts.push(`${amountFor(memoryFamily.entries[0], memoryFamily.stats.total)} RAM`);
  }
  if (cpuFamily && cpuFamily.entries[0] && cpuFamily.stats.total > 0) {
    deviceParts.push(amountFor(cpuFamily.entries[0], cpuFamily.stats.total));
  }
  const deviceSummary = deviceParts.join(' · ');

  const selectedEntry = selected?.kind === 'pool' ? entries.find(entry => entry.key === selected.key) : undefined;
  const selectedFamily = selected?.kind === 'family' ? families.find(family => family.kind === selected.family) : undefined;

  return (
    <div className="pool-atlas cap-meaning">
      <div className="pool-atlas__head" data-tone={tone}>
        <div className="pool-atlas__headline">
          <h2 title={subtitle}>{verdict}</h2>
        </div>
        <div className="pool-atlas__head-meta">
          <span className="pool-atlas__status" data-tone={statusTone}>
            <span className="pool-atlas__status-dot" aria-hidden="true" />
            {statusLabel}
          </span>
          {deviceSummary && <span className="pool-atlas__device-chip">{deviceSummary}</span>}
        </div>
      </div>

      {overviewLoaded && gpus.length === 0 && !sensingAvailable && (
        <Alert
          tone="info"
          title="GPU contention unreadable"
          descriptionAs="div"
          description={(
            <>
              <p>
                No GPU probe answered on this host, so this page cannot say whether a
                GPU is present. This is a gap in what can be measured here — not a
                report that the machine has none.
              </p>
              {warnings.length > 0 && (
                <ul className="pool-atlas__warning-list">
                  {warnings.map(warning => <li key={warning}>{warning}</li>)}
                </ul>
              )}
            </>
          )}
        />
      )}

      {families.length > 0 && (
        <div className="pool-atlas__grid">
          {families.map(group => {
            const stats = group.stats;
            const only = group.entries[0];
            const countLabel = familyCountLabel(group);
            const freeLabel = stats.unknown || !only ? 'Unknown' : amountFor(only, stats.free);
            const pctLabel = stats.pct === null ? '—' : `${String(Math.round(stats.pct))}% accounted`;
            const device = only ? deviceName(only) : '';
            const sub = group.entries.length === 1 && only
              ? only.now
                ? `${amountFor(only, only.now.used)} accounted of ${amountFor(only, only.total)}`
                : unavailableText(only)
              : `${only ? amountFor(only, stats.used) : '0 B'} accounted of ${only ? amountFor(only, stats.total) : '0 B'} across ${String(group.entries.length)} ${group.kind === 'gpu' ? 'GPUs' : 'pools'}${stats.partialUnknown ? ` · ${String(stats.unknownCount)} unknown` : ''}`;
            return (
              <article key={group.kind} className={`pool-atlas__tile pool-atlas__accent--${group.kind}`}>
                <div className="pool-atlas__tile-head">
                  <h3 className="pool-atlas__family"><span className="pool-atlas__dot" aria-hidden="true" />{group.label}</h3>
                  {countLabel && <span className="pool-atlas__count">{countLabel}</span>}
                </div>
                <div className="pool-atlas__tile-hero">
                  <strong>{freeLabel}</strong>
                  {!stats.unknown && <span>free</span>}
                  <span className="pool-atlas__pct">{pctLabel}</span>
                </div>
                {familyBar(group)}
                <div className="pool-atlas__tile-sub">
                  {device && group.entries.length === 1 && <span className="pool-atlas__device" title={device}>{device}</span>}
                  <span>{sub}</span>
                </div>
                {group.entries.length > 1 && (
                  <div className="pool-atlas__subrows">
                    {group.entries.map(entry => {
                      const pct = entry.now && entry.total > 0 ? Math.round(percentOf(toNumber(entry.now.used), entry.total)) : null;
                      const name = deviceName(entry);
                      const shortName = name ? name.split('·')[0]?.trim() ?? name : '';
                      return (
                        <button
                          key={entry.key}
                          type="button"
                          className="pool-atlas__subrow"
                          title={`${entry.title}${shortName ? ` · ${shortName}` : ''}`}
                          onClick={() => { setSelected({ kind: 'pool', key: entry.key }); }}
                        >
                          <span className="pool-atlas__subrow-name">
                            {entry.short}{shortName ? ` · ${shortName}` : ''}
                          </span>
                          <span className="pool-atlas__subrow-amt">
                            {entry.now
                              ? `${amountFor(entry, entry.now.free)} free · ${String(pct ?? 0)}%`
                              : entry.gpu?.usedBytes !== undefined
                                ? `Unknown · ${formatAmountBytes(entry.gpu.usedBytes)} measured`
                                : 'Sensing unknown'}
                          </span>
                          {entryBar(entry, entry.title)}
                        </button>
                      );
                    })}
                  </div>
                )}
                {only && (
                  <button
                    type="button"
                    className="pool-atlas__inspect"
                    onClick={() => {
                      if (group.entries.length === 1) setSelected({ kind: 'pool', key: only.key });
                      else setSelected({ kind: 'family', family: group.kind });
                    }}
                  >
                    {group.entries.length === 1 ? `Inspect ${group.kind === 'gpu' ? only.short : group.label.toLowerCase()}` : `Inspect ${group.label.toLowerCase()}`}
                    {' '}<span aria-hidden="true">→</span>
                  </button>
                )}
              </article>
            );
          })}
        </div>
      )}

      {entries.length > 0 && (
        <p className="pool-atlas__key" aria-hidden="true">
          <span><span className="cap-swatch" data-meaning="firm" /> Cannot yield</span>
          <span><span className="cap-swatch" data-meaning="yields" /> Gives way when idle</span>
          <span><span className="cap-swatch" data-meaning="free" /> Free / unknown</span>
        </p>
      )}

      <DialogRoot
        open={selected !== null && Boolean(selectedEntry || selectedFamily)}
        onOpenChange={open => { if (!open) setSelected(null); }}
        fullScreenMobile
        closeLabel="Close pool details"
        className="capacity-detail-overlay"
        contentClassName="system-monitor-modal capacity-detail-modal"
      >
        <DialogContent>
          <DialogHeader onClose={() => { setSelected(null); }}>
            <DialogTitle>{selectedEntry ? selectedEntry.title : selectedFamily ? selectedFamily.label : 'Pool detail'}</DialogTitle>
            {selectedEntry && (
              <p className="pool-atlas__dialog-sub">{detailSubtitle(selectedEntry)}</p>
            )}
            {selectedFamily && (
              <p className="pool-atlas__dialog-sub">
                {String(selectedFamily.entries.length)} {selectedFamily.entries.length === 1 ? 'pool' : 'pools'} on this machine
              </p>
            )}
          </DialogHeader>
          <DialogBody>
            {selectedEntry && <PoolDetail entry={selectedEntry} />}
            {selectedFamily && (
              <FamilyDetail
                group={selectedFamily}
                onPick={key => { setSelected({ kind: 'pool', key }); }}
              />
            )}
          </DialogBody>
        </DialogContent>
      </DialogRoot>
    </div>
  );
};
