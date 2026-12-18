import { useState } from 'react';
import { Alert } from '@vrooli/react-component-library/Alert/1';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { LoadingSkeleton } from '../../../shared/components/LoadingSkeleton';
import { DeferredQueuePanel } from './DeferredQueuePanel';
import { ClaimsTable } from './ClaimsTable';
import { FootprintEvidence } from './FootprintEvidence';
import { FindingsPanel } from './FindingsPanel';
import { PolicyPanel } from './PolicyPanel';
import { RunHistoryPanel } from './RunHistoryPanel';
import type { HostClock } from '../capacityFormat';
import type {
  CapacityFootprint,
  CapacityOverview,
  CapacityQueue,
  CapacityReconciliation,
  PolicyLever,
} from '../types';
import './capacityMeaning.css';
import './CapacityOperations.css';

type OpsTab = 'queue' | 'reservations' | 'policy' | 'history';

interface PolicyOutcomeUnknown {
  key: string;
  requestedValue: string;
  currentValue: string | null;
  readbackError: string | null;
}

interface CapacityOperationsProps {
  overview: CapacityOverview | null;
  reconciliation: CapacityReconciliation | null;
  reconciliationError: string | null;
  sensingAvailable: boolean;
  queue: CapacityQueue | null;
  queueError: string | null;
  footprints: CapacityFootprint[] | null;
  footprintsError: string | null;
  policy: PolicyLever[] | null;
  isPolicyLoading: boolean;
  policyError: string | null;
  policyOutcomeUnknown: PolicyOutcomeUnknown | null;
  isSavingPolicy: boolean;
  isLoading: boolean;
  clock?: HostClock;
  onRefreshFindings: () => void;
  onRefreshPolicy: () => void;
  onRefreshInsights: () => void;
  onShowHistoryWindow: () => void;
  onSavePolicy: (key: string, value: string) => void;
  onAcknowledgePolicyReadback: () => void;
}

/**
 * One working surface for the Capacity tab's operational detail: waiting work,
 * active claims and evidence, and policy levers switch in place instead of
 * stacking folds beneath the overview.
 */
export const CapacityOperations = ({
  overview, reconciliation, reconciliationError, sensingAvailable,
  queue, queueError, footprints, footprintsError,
  policy, isPolicyLoading, policyError, policyOutcomeUnknown, isSavingPolicy,
  isLoading, clock, onRefreshFindings, onRefreshPolicy, onRefreshInsights, onShowHistoryWindow,
  onSavePolicy, onAcknowledgePolicyReadback,
}: CapacityOperationsProps) => {
  const [tab, setTab] = useState<OpsTab>('reservations');
  const queueCount = queue ? queue.waiting.length + queue.running.length : null;
  const claimsCount = overview ? overview.claims.length : null;
  const tabs: Array<{ id: OpsTab; label: string; count: number | null }> = [
    { id: 'reservations', label: 'Reservations', count: claimsCount },
    { id: 'queue', label: 'Queue', count: queueCount },
    { id: 'policy', label: 'Policy', count: null },
    { id: 'history', label: 'Run history', count: null },
  ];

  return (
    <SurfaceCard className="capacity-ops cap-meaning">
      <div className="capacity-ops__head">
        <div className="capacity-ops__title">
          <h3>Details</h3>
        </div>
        <div className="capacity-ops__tabs" role="group" aria-label="Capacity details">
          {tabs.map(item => (
            <button
              key={item.id}
              type="button"
              className="capacity-ops__tab"
              aria-pressed={tab === item.id}
              onClick={() => { setTab(item.id); }}
            >
              {item.label}
              {item.count !== null && <b aria-hidden="true">{item.count}</b>}
              {item.count !== null && <span className="cap-visually-hidden"> {item.count} active</span>}
            </button>
          ))}
        </div>
      </div>

      <div className="capacity-ops__body">
        {tab === 'queue' && (
          <>
            {queueError && (
              <Alert
                tone="danger"
                title="Queue unavailable"
                description={`${queueError} ${queue ? 'The last successful read remains visible.' : 'This page cannot say what is waiting.'}`}
              />
            )}
            {queue && (
              <>
                <div className="capacity-ops__summary">
                  <span className="capacity-ops__pill capacity-ops__pill--good">{String(queue.running.length)} running</span>
                  <span className="capacity-ops__pill">{String(queue.waiting.length)} waiting</span>
                </div>
                <DeferredQueuePanel queue={queue} clock={clock} />
              </>
            )}
            {!queue && isLoading && <LoadingSkeleton variant="list" count={1} label="Loading waiting work" />}
          </>
        )}

        {tab === 'reservations' && (
          <>
            {!overview && isLoading && (
              <LoadingSkeleton variant="list" count={2} label="Loading reservations" />
            )}
            {overview && (
              <>
                <ClaimsTable claims={overview.claims} />
                {footprintsError && (
                  <Alert
                    tone="danger"
                    title="Sizing evidence unavailable"
                    description={`${footprintsError} ${footprints ? 'The last successful read remains visible.' : 'The reservations above still show how each was sized.'}`}
                  />
                )}
                {footprints && <FootprintEvidence footprints={footprints} clock={clock} />}
              </>
            )}
            <section className="capacity-ops__subsection" aria-label="GPU use vs reservations">
              <h4 className="capacity-ops__subhead">GPU use vs reservations</h4>
              <FindingsPanel
                findings={reconciliation?.findings ?? []}
                available={sensingAvailable}
                error={reconciliationError}
                hasPreviousRead={reconciliation !== null}
                onRetry={onRefreshFindings}
              />
            </section>
          </>
        )}

        {tab === 'policy' && (
          <>
            {!policy && isPolicyLoading && (
              <LoadingSkeleton variant="list" count={1} label="Loading capacity policy" />
            )}
            {policy && (
              <PolicyPanel
                levers={policy}
                isSaving={isSavingPolicy || isPolicyLoading}
                error={policyError}
                outcomeUnknown={policyOutcomeUnknown}
                onSave={onSavePolicy}
                onRefresh={onRefreshPolicy}
                onAcknowledgeReadback={onAcknowledgePolicyReadback}
              />
            )}
          </>
        )}

        {tab === 'history' && (
          <RunHistoryPanel
            queue={queue ?? undefined}
            error={queueError}
            clock={clock}
            loading={isLoading && !queue}
            onRetry={onRefreshInsights}
            onShowWindow={onShowHistoryWindow}
          />
        )}
      </div>
    </SurfaceCard>
  );
};
