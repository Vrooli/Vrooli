import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { denialReason, formatPoolAmount, formatWhen, poolShortLabel, tierLabel, toNumber, type HostClock } from '../capacityFormat';
import type { AdmissionUsage } from '../types';
import './capacityMeaning.css';
import './AdmissionsPanel.css';

interface AdmissionsPanelProps {
  admissions: AdmissionUsage[];
  /** Start of the counted history (RFC3339). */
  since: string;
  /** The machine's clock the usage record was read on. */
  clock?: HostClock;
  /** Families shown before the rest fold away. */
  topFamilies?: number;
}

interface Family {
  owner: string;
  rows: AdmissionUsage[];
}

/** Group the engine's rows by owner family, keeping its busiest-first order. */
function families(admissions: AdmissionUsage[]): Family[] {
  const byOwner = new Map<string, Family>();
  for (const row of admissions) {
    const family = byOwner.get(row.owner) ?? { owner: row.owner, rows: [] };
    family.rows.push(row);
    byOwner.set(row.owner, family);
  }
  return [...byOwner.values()];
}

/**
 * "How were requests answered?" For each owner family, every pool and tier it
 * asked: granted, queued and denied, with denials named in words. The busiest
 * families show; the rest fold away.
 */
export const AdmissionsPanel = ({ admissions, since, clock, topFamilies = 5 }: AdmissionsPanelProps) => {
  const sinceText = formatWhen(since, clock);
  if (admissions.length === 0) {
    return (
      <SurfaceCard className="admissions cap-meaning record-card">
        <h2>Requests answered</h2>
        <p className="admissions__empty">
          No requests counted{sinceText ? ` since ${sinceText}` : ''}. Every claim and deferred start the broker answers is counted here.
        </p>
      </SurfaceCard>
    );
  }
  const all = families(admissions);
  const shown = all.slice(0, topFamilies);
  const folded = all.slice(topFamilies);
  return (
    <SurfaceCard className="admissions cap-meaning record-card">
      <h2>Requests answered</h2>
      {sinceText && <p className="admissions__since">Counted since {sinceText}.</p>}
      <ul className="admissions__families">
        {shown.map(family => <FamilyRow key={family.owner} family={family} />)}
      </ul>
      {folded.length > 0 && (
        <details className="admissions__more">
          <summary>Show {folded.length} more {folded.length === 1 ? 'family' : 'families'}</summary>
          <ul className="admissions__families">
            {folded.map(family => <FamilyRow key={family.owner} family={family} />)}
          </ul>
        </details>
      )}
      <p className="admissions__key" aria-hidden="true">
        <span><span className="cap-swatch" data-meaning="granted" /> Granted</span>
        <span><span className="cap-swatch" data-meaning="yields" /> Queued to wait</span>
        <span><span className="cap-swatch" data-meaning="attention" /> Denied</span>
      </p>
    </SurfaceCard>
  );
};

const FamilyRow = ({ family }: { family: Family }) => (
  <li className="admissions__family">
    <h4 className="admissions__owner" title={family.owner}>{family.owner || 'unknown owner'}</h4>
    <ul className="admissions__rows">
      {family.rows.map(row => <AnswerRow key={`${row.pool}/${row.tier}`} row={row} />)}
    </ul>
  </li>
);

const AnswerRow = ({ row }: { row: AdmissionUsage }) => {
  const granted = toNumber(row.granted);
  const queued = toNumber(row.queued);
  const denied = toNumber(row.denied);
  const total = granted + queued + denied;
  const share = (n: number) => (total > 0 ? (n / total) * 100 : 0);
  const reasons = Object.entries(row.deniedBy)
    .map(([reason, count]) => [reason, toNumber(count)] as const)
    .filter(([, count]) => count > 0)
    .sort((a, b) => b[1] - a[1]);
  const counts = `${String(granted)} granted · ${String(queued)} queued · ${String(denied)} denied`;
  return (
    <li className="admissions__row">
      <div className="admissions__row-head">
        <span className="admissions__pool">{poolShortLabel(row.pool)} · {tierLabel(row.tier)}</span>
        <span className="admissions__counts cap-number">{counts}</span>
      </div>
      <div className="cap-bar admissions__bar" role="img" aria-label={`${poolShortLabel(row.pool)}, ${tierLabel(row.tier)}: ${counts}`}>
        <span data-meaning="granted" style={{ width: `${String(share(granted))}%` }} />
        <span data-meaning="yields" style={{ width: `${String(share(queued))}%` }} />
        <span data-meaning="attention" style={{ width: `${String(share(denied))}%` }} />
      </div>
      {reasons.length > 0 && (
        <p className="admissions__reasons">
          Denied {reasons.map(([reason, count], index) => (
            <span key={reason}>
              {index > 0 ? '; ' : ''}
              <span className="cap-number">{count}</span>× because {denialReason(reason)}
            </span>
          ))}
          .
        </p>
      )}
      <p className="admissions__asked">Asked for {formatPoolAmount(row.pool, row.amountSum)} in total.</p>
    </li>
  );
};
