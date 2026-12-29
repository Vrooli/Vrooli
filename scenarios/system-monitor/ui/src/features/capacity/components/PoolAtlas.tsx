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
  amountIn,
  formatAmountBytes,
  formatPoolAmount,
  percentOf,
  poolGpuIndex,
  poolKind,
  poolSublabel,
  poolTitle,
  toNumber,
} from '../capacityFormat';
import type { GpuCapacity, PoolUsage } from '../types';
import { WeekGrid } from './UsageHeatmap';
import './capacityMeaning.css';
import './PoolAtlas.css';

type FamilyKind = 'memory' | 'cpu' | 'gpu' | 'other';

interface FamilyMeta {
  kind: FamilyKind;
  label: string;
  rank: number;
}

const FAMILY_META: Record<FamilyKind, FamilyMeta> = {
  cpu: { kind: 'cpu', label: 'Processor', rank: 0 },
  memory: { kind: 'memory', label: 'Memory', rank: 1 },
  gpu: { kind: 'gpu', label: 'Graphics memory', rank: 2 },
  other: { kind: 'other', label: 'Other', rank: 3 },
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
            <summary>Its usual week</summary>
            <WeekGrid pool={entry.pool} name={entry.short} />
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

/** One entry's own row, for a computer with several of the same kind. */
function EntryRow({ entry, onOpen }: { entry: AtlasEntry; onOpen: () => void }) {
  const name = deviceName(entry).split('·')[0]?.trim();
  const free = entry.now && amountIn(entry.poolName, entry.now.free);
  const measured = entry.gpu?.usedBytes;
  return (
    <button type="button" className="pool-atlas__subrow" onClick={onOpen}>
      <b>{entry.short}{name ? ` · ${name}` : ''}</b>
      <span>{free ? `${free.text} free` : measured !== undefined ? `No reading, ${formatAmountBytes(measured)} measured on the card` : 'No reading'}</span>
    </button>
  );
}

/**
 * What is free on one computer right now, one tile for each kind of part,
 * whatever it is made of. A tile opens the full breakdown.
 */
export const PoolAtlas = ({ pools, gpus, sensingAvailable, overviewLoaded, warnings = [] }: PoolAtlasProps) => {
  const entries = useMemo(() => buildEntries(pools, gpus), [pools, gpus]);
  const families = useMemo(() => groupFamilies(entries), [entries]);
  const [selected, setSelected] = useState<SelectedDetail>(null);

  useEffect(() => {
    if (!selected) return;
    if (selected.kind === 'pool' && !entries.some(entry => entry.key === selected.key)) setSelected(null);
    if (selected.kind === 'family' && !families.some(family => family.kind === selected.family)) setSelected(null);
  }, [entries, families, selected]);

  const selectedEntry = selected?.kind === 'pool' ? entries.find(entry => entry.key === selected.key) : undefined;
  const selectedFamily = selected?.kind === 'family' ? families.find(family => family.kind === selected.family) : undefined;

  return (
    <div className="pool-atlas cap-meaning">
      {overviewLoaded && gpus.length === 0 && !sensingAvailable && (
        <Alert
          tone="info"
          title="Graphics can’t be read here"
          descriptionAs="div"
          description={(
            <>
              <p>So this page can’t say whether this computer has a graphics card.</p>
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
        <ul className="pool-atlas__grid">
          {families.map(({ kind, label, entries: parts, stats }) => {
            const [only] = parts;
            if (!only) return null;
            const total = amountIn(only.poolName, stats.total);
            const free = amountIn(only.poolName, stats.free);
            const missing = stats.partialUnknown ? `, ${String(stats.unknownCount)} with no reading` : '';
            return (
              <li key={kind} className="pool-atlas__tile">
                <h2>
                  <button
                    type="button"
                    className="pool-atlas__open"
                    onClick={() => { setSelected(parts.length === 1 ? { kind: 'pool', key: only.key } : { kind: 'family', family: kind }); }}
                  >
                    {label}
                  </button>
                </h2>
                <p>
                  <b>{stats.unknown ? '–' : free.number}</b>
                  <span>{stats.unknown ? 'No reading' : `${free.unit} free of ${total.number}${missing}`}</span>
                </p>
                <u aria-hidden="true">{stats.pct !== null && <i style={{ width: `${String(stats.pct)}%` }} />}</u>
                {parts.length > 1 && (
                  <div className="pool-atlas__subrows">
                    {parts.map(entry => <EntryRow key={entry.key} entry={entry} onOpen={() => { setSelected({ kind: 'pool', key: entry.key }); }} />)}
                  </div>
                )}
              </li>
            );
          })}
        </ul>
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
