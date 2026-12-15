import { DataTable, type DataTableColumn } from '@vrooli/react-component-library/DataTable/1';
import { StatusBadge, type StatusTone } from '@vrooli/react-component-library/StatusBadge/1';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { basisLabel, claimConcern, formatAmountBytes, poolShortLabel, tierLabel, toNumber } from '../capacityFormat';
import type { CapacityClaim } from '../types';
import './capacityMeaning.css';
import './ClaimsTable.css';

interface ClaimsTableProps {
  claims: CapacityClaim[];
}

const BASIS_TONE: Record<string, StatusTone> = { measured: 'success' };

const IDLE_WORDS: Record<string, string> = {
  active: 'active',
  warm_idle: 'idle, inside its grace period',
  cold_idle: 'idle past its grace period',
};

function sizingText(claim: CapacityClaim): string {
  const declared = claim.declaredBytes;
  const sized = claim.sizedBytes;
  if (declared === undefined || sized === undefined) return 'Not sized by the broker; the owner sets the amount.';
  const d = toNumber(declared);
  const s = toNumber(sized);
  if (s < d) return `Sized at ${formatAmountBytes(sized)}, below the ${formatAmountBytes(declared)} declared.`;
  if (s === d) return `Matches the declared ${formatAmountBytes(declared)}.`;
  return `Declared ${formatAmountBytes(declared)}, sized ${formatAmountBytes(sized)}.`;
}

const ownerLabel = (claim: CapacityClaim) => `${claim.ownerKind ? `${claim.ownerKind}/` : ''}${claim.ownerId}`;
const poolLabel = (claim: CapacityClaim) =>
  claim.resourceKind === 'vram' ? poolShortLabel('vram', claim.gpuIndex) : poolShortLabel(claim.resourceKind);

const columns: DataTableColumn<CapacityClaim>[] = [
  {
    id: 'owner',
    header: 'Owner',
    accessor: claim => <>
      <span>{ownerLabel(claim)}</span>
      <div className="text-dim-sm">
        {tierLabel(claim.priorityTier)}
        {claim.protected && <> · <strong>protected while active</strong></>}
        {claim.yieldWhenIdle && <> · gives way when idle</>}
      </div>
    </>,
    searchValue: ownerLabel,
  },
  { id: 'pool', header: 'Pool', accessor: poolLabel },
  {
    id: 'state',
    header: 'State',
    accessor: claim => <>
      {claim.status || 'unknown'}
      <div className="text-dim-sm">{IDLE_WORDS[claim.idleReclaimState] ?? (claim.activityState || 'no activity reported')}</div>
    </>,
  },
  {
    id: 'claimed',
    header: 'Claimed',
    accessor: claim => <>
      <span className="cap-number">{formatAmountBytes(claim.amountBytes)}</span>
      {toNumber(claim.observedPeakBytes) > 0 && <div className="text-dim-sm cap-number">peak seen {formatAmountBytes(claim.observedPeakBytes)}</div>}
    </>,
  },
  {
    id: 'sizing',
    header: 'How it was sized',
    accessor: claim => {
      const concern = claimConcern(claim);
      return <>
        <StatusBadge tone={BASIS_TONE[claim.basis] ?? 'neutral'}>{basisLabel(claim.basis, claim.basisPartial)}</StatusBadge>
        <div className="text-dim-sm">{sizingText(claim)}</div>
        {claim.basisPartial && <div className="text-dim-sm">Measured from its own processes only, so the measurement can raise the declared amount but never lower it.</div>}
        {concern && <StatusBadge tone="warning">{concern}</StatusBadge>}
        {claim.sizingNote && <div className="text-dim-sm">{claim.sizingNote}</div>}
      </>;
    },
  },
];

/**
 * "Are the claims right?" The active claim ledger with how each amount was
 * decided: measured against declared, the declared amount beside the sized
 * one, and what was seen in use, so an under-declared model stands out. A
 * table on wide screens; one card per claim on a phone.
 */
export const ClaimsTable = ({ claims }: ClaimsTableProps) => {
  if (claims.length === 0) {
    return (
      <SurfaceCard className="p-md">
        No active capacity claims.
      </SurfaceCard>
    );
  }

  const concerns = claims.filter(claim => claimConcern(claim) !== null).length;

  return (
      <SurfaceCard className="claims-table">
      <p className="claims-table__summary" data-attention={concerns > 0 || undefined}>
        {concerns > 0 && <span className="cap-swatch" data-meaning="attention" aria-hidden="true" />}
        {concerns > 0
          ? `${String(concerns)} of ${String(claims.length)} claims look too small for what their owners use.`
          : `${String(claims.length)} active ${claims.length === 1 ? 'claim' : 'claims'}; none looks too small for what it uses.`}
      </p>
      <DataTable
        rows={claims}
        columns={columns}
        getRowKey={claim => claim.claimId}
        caption="Active capacity claims"
        hideQueryControls
        hideDensityControl
      />
    </SurfaceCard>
  );
};
