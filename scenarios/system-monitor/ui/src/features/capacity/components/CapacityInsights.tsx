import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import {
  bestForecastRoom,
  claimConcern,
  claimPurposeLabel,
  claimStateLabel,
  formatAmountBytes,
  formatClock,
  formatPoolAmount,
  lowestForecastRoom,
  poolKind,
  poolNowPct,
  poolShortLabel,
  poolSublabel,
  poolWeekWindows,
  type HostClock,
} from '../capacityFormat';
import type { CapacityClaim, CapacityFinding, CapacityOverview, CapacityReconciliation, GpuCapacity, PoolUsage } from '../types';
import './capacityMeaning.css';
import './CapacityInsights.css';

interface CapacityInsightsProps {
  overview: CapacityOverview | null;
  reconciliation: CapacityReconciliation | null;
  reconciliationError: string | null;
  sensingAvailable: boolean;
  pools: PoolUsage[];
  gpus: GpuCapacity[];
  clock?: HostClock;
}

function focusPools(pools: PoolUsage[]): { tightest: PoolUsage | null; timing: PoolUsage | null } {
  const known = pools.filter(pool => pool.now);
  const ranked = [...(known.length > 0 ? known : pools)].sort((a, b) => (poolNowPct(b) ?? -1) - (poolNowPct(a) ?? -1));
  const tightest = ranked[0] ?? null;
  const timing = ranked.find(pool =>
    poolWeekWindows(pool) !== null || pool.ahead.some(hour => hour.known),
  ) ?? tightest;
  return { tightest, timing };
}

const findingName = (finding: CapacityFinding): string =>
  finding.processName || finding.ownerId || 'Unknown process';

const findingPlace = (finding: CapacityFinding): string =>
  finding.gpuIndex === undefined ? 'GPU' : `GPU ${String(finding.gpuIndex)}`;

const findingBytes = (finding: CapacityFinding): string => formatAmountBytes(finding.observedBytes);

function ReservationRow({ claim }: { claim: CapacityClaim }) {
  const concern = claimConcern(claim);
  const pool = claim.resourceKind === 'vram'
    ? poolShortLabel('vram', claim.gpuIndex)
    : poolShortLabel(claim.resourceKind);
  return (
    <li className="capacity-insight__row" data-attention={concern ? 'true' : undefined}>
      <div className="capacity-insight__main">
        <strong title={claim.ownerKind ? `${claim.ownerKind}/${claim.ownerId}` : claim.ownerId}>
          {claim.ownerId || 'unnamed app'}
        </strong>
        <span className="capacity-insight__meta">
          {claimPurposeLabel(claim)} · {claimStateLabel(claim)}
        </span>
      </div>
      <div className="capacity-insight__amount">
        <span className="cap-number">{formatAmountBytes(claim.amountBytes)}</span>
        <small>{pool}</small>
        {concern && <em>Check size</em>}
      </div>
    </li>
  );
}

/**
 * Plain-language capacity insights: what apps and jobs reserved, what is
 * running on the GPU without a reservation, and when heavy work fits best.
 * Written for people who do not know Vega's reservation model.
 */
export const CapacityInsights = ({
  overview, reconciliation, reconciliationError, sensingAvailable, pools, gpus, clock,
}: CapacityInsightsProps) => {
  const claims = overview?.claims ?? [];
  const shownClaims = claims.slice(0, 4);
  const hasGpu = pools.some(pool => poolKind(pool.resourceKind || pool.pool) === 'vram')
    || gpus.length > 0
    || !sensingAvailable;
  const extraFindings = (reconciliation?.findings ?? []).filter(finding =>
    finding.class === 'unclaimed' || finding.class === 'over_claim',
  );
  const { tightest, timing } = focusPools(pools);
  const tightestPct = tightest ? poolNowPct(tightest) : null;
  const windows = timing ? poolWeekWindows(timing) : null;
  const bestRoom = timing ? bestForecastRoom(timing) : null;
  const lowestRoom = timing ? lowestForecastRoom(timing) : null;
  const roomiest = pools.filter(item => item.now).sort((a, b) => (poolNowPct(a) ?? 0) - (poolNowPct(b) ?? 0))[0] ?? null;
  const roomiestPct = roomiest ? poolNowPct(roomiest) : null;

  return (
    <section className="capacity-insights" aria-label="Capacity insights">
      <SurfaceCard className="capacity-insight cap-meaning">
        <div className="capacity-insight__head">
          <h3>Reserved space</h3>
          {claims.length > 0 && <span className="capacity-insight__count">{String(claims.length)}</span>}
        </div>
        {claims.length === 0 ? (
          <p className="capacity-insight__empty">
            Nothing has reserved space yet. Apps and jobs can ask Vega to keep room free so other work avoids it.
          </p>
        ) : (
          <>
            <ul className="capacity-insight__rows">
              {shownClaims.map(claim => <ReservationRow key={claim.claimId} claim={claim} />)}
            </ul>
            {claims.length > shownClaims.length && (
              <p className="capacity-insight__note">+ {String(claims.length - shownClaims.length)} more in Reservations below.</p>
            )}
          </>
        )}
      </SurfaceCard>

      {hasGpu && (
        <SurfaceCard className="capacity-insight cap-meaning">
          <div className="capacity-insight__head">
            <h3>GPU use to review</h3>
            {extraFindings.length > 0 && <span className="capacity-insight__count">{String(extraFindings.length)}</span>}
          </div>
          {reconciliationError && !reconciliation ? (
            <p className="capacity-insight__empty">Couldn’t check GPU activity right now.</p>
          ) : !sensingAvailable ? (
            <p className="capacity-insight__empty">GPU usage can’t be read on this host right now.</p>
          ) : extraFindings.length === 0 ? (
            <p className="capacity-insight__empty">Nothing extra detected on the GPU.</p>
          ) : (
            <ul className="capacity-insight__rows">
              {extraFindings.map((finding, index) => {
                const over = finding.class === 'over_claim';
                return (
                  <li key={`${finding.gpuIndex === undefined ? 'gpu' : String(finding.gpuIndex)}-${String(finding.pid)}-${finding.claimId || finding.processName}-${String(index)}`}
                    className="capacity-insight__row" data-attention={over ? 'true' : undefined}>
                    <div className="capacity-insight__main">
                      <strong title={finding.message}>{findingName(finding)}</strong>
                      <span className="capacity-insight__meta">
                        {findingPlace(finding)}
                        {finding.pid > 0 ? ` · PID ${String(finding.pid)}` : ''}
                        {finding.pids.length > 1 ? ` · ${String(finding.pids.length)} processes` : ''}
                        {' · '}{over ? 'more than reserved' : 'not reserved'}
                      </span>
                    </div>
                    <div className="capacity-insight__amount">
                      <span className="cap-number">{findingBytes(finding)}</span>
                      {over && <small>reserved {formatAmountBytes(finding.claimedBytes)}</small>}
                    </div>
                  </li>
                );
              })}
            </ul>
          )}
        </SurfaceCard>
      )}

      <SurfaceCard className="capacity-insight cap-meaning">
        <div className="capacity-insight__head">
          <h3>Good times for heavy work</h3>
        </div>
        {!tightest ? (
          <p className="capacity-insight__empty">Usage history hasn’t been recorded yet.</p>
        ) : (
          <ul className="capacity-insight__facts">
            <li>
              <span>Tightest now</span>
              <strong>
                {poolSublabel(tightest)}
                {tightestPct === null
                  ? ' · current reading unavailable'
                  : ` · ${String(Math.round(tightestPct))}% used · ${formatPoolAmount(tightest.pool, tightest.now?.free)} free`}
              </strong>
            </li>
            {roomiest && roomiestPct !== null && roomiest.pool !== tightest.pool && (
              <li>
                <span>Most headroom now</span>
                <strong>
                  {poolSublabel(roomiest)} · {String(Math.round(roomiestPct))}% used · {formatPoolAmount(roomiest.pool, roomiest.now?.free)} free
                </strong>
              </li>
            )}
            {timing && windows && (
              <li>
                <span>Quietest weekly window</span>
                <strong>
                  {poolSublabel(timing)} · {windows.quiet.label} · {String(Math.round(windows.quiet.pct))}% used
                </strong>
              </li>
            )}
            {timing && bestRoom && (
              <li>
                <span>Most room next 24 h</span>
                <strong>
                  {poolSublabel(timing)} · {formatClock(bestRoom.hour, clock)} · {formatPoolAmount(timing.pool, bestRoom.room)} free
                </strong>
              </li>
            )}
            {timing && lowestRoom && (
              <li>
                <span>Tightest forecast hour</span>
                <strong>
                  {poolSublabel(timing)} · {formatClock(lowestRoom.hour, clock)} · {formatPoolAmount(timing.pool, lowestRoom.room)} free
                </strong>
              </li>
            )}
            {!windows && (
              <li>
                <span>Weekly pattern</span>
                <strong>Still building — check back as hours accumulate</strong>
              </li>
            )}
          </ul>
        )}
      </SurfaceCard>
    </section>
  );
};
