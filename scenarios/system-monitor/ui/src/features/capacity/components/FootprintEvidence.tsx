import { DescriptionList } from '@vrooli/react-component-library/DescriptionList/1';
import { StatusBadge, type StatusTone } from '@vrooli/react-component-library/StatusBadge/1';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { formatAmountBytes, formatWhen, toNumber, type HostClock } from '../capacityFormat';
import type { CapacityFootprint } from '../types';
import './capacityMeaning.css';
import './FootprintEvidence.css';

interface FootprintEvidenceProps {
  footprints: CapacityFootprint[];
  /** The machine's clock, so "last seen" matches the rest of the page. */
  clock?: HostClock;
  /** Injectable observation time so weekday relative-time rendering is testable. */
  now?: Date;
}

type Marker = 'measured' | 'partial' | 'seed';

/** The engine's markers in plain words; a seed outranks partial because it is no measurement at all. */
const MARKER: Record<Marker, { badge: string; tone: StatusTone; detail: string }> = {
  measured: { badge: 'Measured', tone: 'success', detail: '' },
  partial: {
    badge: 'Measured in part: raises only',
    tone: 'success',
    detail: "Read from the operation's own processes, so it can raise the declared amount but never lower it.",
  },
  seed: {
    badge: 'Seed: not a measurement',
    tone: 'neutral',
    detail: 'Its peak is exactly the declared amount, written by an earlier version. Sizing does not count it.',
  },
};

const markerOf = (footprint: CapacityFootprint): Marker =>
  footprint.seedEqual ? 'seed' : footprint.partial ? 'partial' : 'measured';

const RUNG_LABEL: Record<string, string> = {
  preferred: 'preferred amount',
  floor: 'floor amount',
  operation: 'the whole operation',
  dynamic: 'an owner-set amount',
};

/**
 * GPU residents are measured by process attribution on their GPU; operations
 * by their own process tree in system memory (the engine's "operation" rung).
 */
const poolText = (footprint: CapacityFootprint) =>
  footprint.rung === 'operation' ? 'Memory' : `GPU ${String(footprint.gpuIndex)} memory`;

const readings = (samples: bigint | number) => {
  const count = toNumber(samples);
  return `${String(count)} ${count === 1 ? 'reading' : 'readings'}`;
};

/**
 * "What evidence sized these claims?" The claims table says whether a size was
 * measured; this list shows the measurements themselves, folded by default:
 * resource, rung, highest use seen, how many readings, and whether the row
 * counts as a measurement at all.
 */
export const FootprintEvidence = ({ footprints, clock, now }: FootprintEvidenceProps) => {
  if (footprints.length === 0) {
    return (
      <p className="footprint-evidence__empty">
        No measurements recorded yet. Reservations are sized from their declarations until the broker measures them.
      </p>
    );
  }
  const counts = footprints.reduce<Record<Marker, number>>((acc, footprint) => {
    acc[markerOf(footprint)] += 1;
    return acc;
  }, { measured: 0, partial: 0, seed: 0 });
  const extras = [
    counts.partial > 0 ? `${String(counts.partial)} in part` : '',
    counts.seed > 0 ? `${String(counts.seed)} ${counts.seed === 1 ? 'seed' : 'seeds'}` : '',
  ].filter(Boolean);

  return (
    <details className="footprint-evidence capacity-disclosure cap-meaning">
      <summary>
        Evidence: {String(footprints.length)} {footprints.length === 1 ? 'measurement' : 'measurements'}
        {extras.length > 0 && ` (${extras.join(', ')})`}
      </summary>
      <ul className="footprint-evidence__list">
        {footprints.map(footprint => {
          const marker = MARKER[markerOf(footprint)];
          const lastSeen = formatWhen(footprint.lastSeenAt, clock, now);
          const entries = [
            { term: 'Pool', description: poolText(footprint) },
            { term: 'Rung', description: RUNG_LABEL[footprint.rung] ?? (footprint.rung || 'unnamed rung') },
            { term: 'Highest seen', description: formatAmountBytes(footprint.peakBytes) },
            { term: 'Readings', description: readings(footprint.samples) },
          ];
          if (lastSeen) entries.push({ term: 'Last seen', description: lastSeen });
          if (footprint.tunablesKey) entries.push({ term: 'Settings', description: footprint.tunablesKey });
          const key = `${footprint.resource}|${footprint.rung}|${footprint.tunablesKey}|${String(footprint.gpuIndex)}`;
          return (
            <li key={key}>
              <SurfaceCard className="footprint-evidence__item" padding="compact" data-marker={markerOf(footprint)}>
                <div className="footprint-evidence__head">
                  <span className="footprint-evidence__resource">{footprint.resource || 'unnamed resource'}</span>
                  <StatusBadge tone={marker.tone}>{marker.badge}</StatusBadge>
                </div>
                {marker.detail && <p className="footprint-evidence__detail">{marker.detail}</p>}
                <DescriptionList appearance="plain" density="compact" entries={entries} />
              </SurfaceCard>
            </li>
          );
        })}
      </ul>
    </details>
  );
};
