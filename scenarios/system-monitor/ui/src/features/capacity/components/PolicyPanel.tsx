import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { Alert } from '@vrooli/react-component-library/Alert/1';
import { Select } from '@vrooli/react-component-library/Select/2';
import { Input } from '@vrooli/react-component-library/Input/1';
import { useEffect, useState } from 'react';
import type { PolicyLever } from '../types';
import { ActionButton } from '../../../shared/components/ActionButton';
import { useRemoteReadOnly } from '../../machines/subjectContext';
import './PolicyPanel.css';


interface PolicyPanelProps {
  levers: PolicyLever[];
  isSaving: boolean;
  error: string | null;
  outcomeUnknown: { key: string; requestedValue: string; currentValue: string | null; readbackError: string | null } | null;
  onSave: (key: string, value: string) => void;
  onRefresh: () => void;
  onAcknowledgeReadback: () => void;
}

const ENFORCE_OPTIONS = ['off', 'advisory', 'on'];

const POLICY_LABELS: Record<string, string> = {
  tracking_threshold: 'Minimum tracked GPU memory',
  idle_grace: 'Idle claim grace period',
  reconcile_warn_threshold: 'Over-claim warning threshold',
  enforce: 'Admission enforcement mode',
  sweep_interval: 'Claim sweep interval',
  degrade_debounce: 'Minimum time between degradation actions',
  upshift_headroom: 'Free GPU memory before restoring a workload',
  idle_yield_floor: 'Minimum priority allowed to reclaim an idle claim',
  terminal_retention: 'Keep completed claim records for',
  observed_peak_halflife: 'Observed peak memory decay time',
  default_idle_unload_ttl: 'Default idle-unload delay',
  sizing_headroom: 'Margin above a measured peak',
  sizing_settle_samples: 'Samples before a measurement settles',
  swap_pressure_threshold: 'Swap-pressure fallback threshold',
  accel_reprobe: 'Action when accelerator readiness changes',
  agent_tasks: 'Tasks from agents',
  disk_floor: 'Minimum free disk after a disk job',
};

const LEVER_HELP: Record<string, string> = {
  tracking_threshold: 'Minimum observed GPU memory in bytes before reconciliation tracks a consumer; whole number, 0 or more.',
  idle_grace: 'How long a claim must remain idle before it can be reclaimed; duration such as 30s, 0 or more.',
  reconcile_warn_threshold: 'Extra GPU memory in bytes above a claim before reconciliation reports over-claim; whole number, 0 or more.',
  enforce: 'Admission behavior: off disables checks, advisory reports without blocking, on enforces admission.',
  sweep_interval: 'Minimum interval between opportunistic claim sweeps; duration such as 30s, greater than 0.',
  degrade_debounce: 'Minimum time between two degradation actions for one target; duration such as 30s, 0 or more.',
  upshift_headroom: 'Free GPU memory in bytes required before a degraded idle claim may return to its preferred mode; whole number, 0 or more.',
  idle_yield_floor: 'Priority threshold for reclaiming an idle claim that opted into yielding: interactive, service, or batch.',
  terminal_retention: 'How long released or expired claim records remain before cleanup; duration, 0 or more.',
  observed_peak_halflife: 'Time for a stored peak-memory observation to lose half its weight; duration greater than 0.',
  default_idle_unload_ttl: 'Fallback idle time before an eligible resource may unload. 0 disables this behavior; nonzero values enable it.',
  sizing_headroom: 'Percent added above a resource\'s measured peak when its reservation is sized from that measurement; whole number, 0 or more.',
  sizing_settle_samples: 'Measured samples a footprint needs before it may lower a reservation below the declared amount; fewer samples can only raise it. Whole number, 1 or more.',
  swap_pressure_threshold: 'Swap-occupancy fallback for memory admission when fresh pressure data is unavailable; 0–100 percent, 0 disables the fallback.',
  accel_reprobe: 'When an accelerator appears: off does nothing, report records drift, restart restarts idle affected resources.',
  agent_tasks: 'Whether this computer runs queued work an agent asked for: off or on. Off also holds agents\' tasks that already wait. Tasks a person planned are not affected.',
  disk_floor: 'Free space in bytes every ordinary disk job must leave after its peak and all other active reservations; above the 8 GiB metadata floor.',
};

const POLICY_OPTIONS: Record<string, string[]> = {
  agent_tasks: ['off', 'on'],
  enforce: ENFORCE_OPTIONS,
  idle_yield_floor: ['interactive', 'service', 'batch'],
  accel_reprobe: ['off', 'report', 'restart'],
};

/**
 * Editable policy levers. Each row holds local draft state; Save persists one
 * lever and the parent re-fetches the full validated policy. The enforce lever
 * is a constrained select since it is an enum.
 */
export const PolicyPanel = ({ levers, isSaving, error, outcomeUnknown, onSave, onRefresh, onAcknowledgeReadback }: PolicyPanelProps) => {
  const readOnly = useRemoteReadOnly();
  const [drafts, setDrafts] = useState<Record<string, string>>({});
  const [reviewKey, setReviewKey] = useState<string | null>(null);

  useEffect(() => {
    const next: Record<string, string> = {};
    for (const lever of levers) {
      next[lever.key] = lever.value;
    }
    setDrafts(next);
  }, [levers]);

  const updateDraft = (key: string, value: string) => {
    setDrafts((prev) => ({ ...prev, [key]: value }));
  };

  return (
    <SurfaceCard className="p-md">
      {error && !outcomeUnknown && (
        <Alert tone="danger" title="Policy update failed" description={error} />
      )}
      {outcomeUnknown && (
        <Alert
          tone="danger"
          title="Policy update needs review"
          descriptionAs="div"
          description={(
            <>
              <p><code>{outcomeUnknown.key}</code> was not confirmed.</p>
              {error && <p>{error}</p>}
              <p>Requested <code>{outcomeUnknown.requestedValue}</code>.</p>
              {outcomeUnknown.readbackError
                ? <p>Readback failed: {outcomeUnknown.readbackError}</p>
                : outcomeUnknown.currentValue === null
                  ? <p>No current value was returned.</p>
                  : <p>Current <code>{outcomeUnknown.currentValue}</code>. Review before another change.</p>}
            </>
          )}
          actions={(
            <>
              <ActionButton type="button" onClick={onRefresh} disabled={isSaving}>
                Refresh
              </ActionButton>
              <ActionButton type="button" onClick={onAcknowledgeReadback} disabled={isSaving || Boolean(outcomeUnknown.readbackError) || outcomeUnknown.currentValue === null}>
                Acknowledge readback
              </ActionButton>
            </>
          )}
        />
      )}
      <p className="text-dim-xs">Values reflect the last successful read. Saves apply one key.</p>
      <div className="flex-col-gap-sm">
        {levers.map((lever) => {
          const draft = drafts[lever.key] ?? lever.value;
          const dirty = draft !== lever.value;
          const inputId = `policy-${lever.key}`;
          const options = POLICY_OPTIONS[lever.key];
          return (
            <div key={lever.key} className="policy-lever-field">
              <label htmlFor={inputId} className="input-label policy-lever-key">
                {POLICY_LABELS[lever.key] ?? lever.key}
              </label>
              {LEVER_HELP[lever.key] && (
                <details className="policy-lever-help">
                  <summary>Rules &amp; units</summary>
                  <p>{LEVER_HELP[lever.key]}</p>
                </details>
              )}
              <div className="policy-lever-row">
                {options ? (
                  <Select
                    id={inputId}
                    value={draft}
                    onValueChange={(value) => { updateDraft(lever.key, value); }}
                    options={options.map((option) => ({ value: option, label: option }))}
                  />
                ) : (
                  <Input
                    data-testid={`capacity-policy-${lever.key}`}
                    id={inputId}
                    className="policy-lever-value"
                    type="text"
                    value={draft}
                    onChange={(e) => { updateDraft(lever.key, e.target.value); }}
                  />
                )}
                <ActionButton
                  type="button"
                  disabled={readOnly || !dirty || isSaving || Boolean(outcomeUnknown)}
                  onClick={() => { setReviewKey(reviewKey === lever.key ? null : lever.key); }}
                  variant="secondary"
                >
                  Review
                </ActionButton>
              </div>
              {reviewKey === lever.key && dirty && (
                <SurfaceCard
                  variant="inset"
                  padding="compact"
                  className="policy-panel__review"
                  role="group"
                  aria-label={`Review ${POLICY_LABELS[lever.key] ?? lever.key}`}
                >
                  <p><span>Current</span> <code>{lever.value}</code></p>
                  <p><span>New</span> <code>{draft}</code></p>
                  <div className="flex-row-center gap-sm">
                    <ActionButton type="button" variant="primary" disabled={readOnly || isSaving || Boolean(outcomeUnknown)} onClick={() => { onSave(lever.key, draft); setReviewKey(null); }}>Save</ActionButton>
                    <ActionButton type="button" onClick={() => { setReviewKey(null); }} variant="secondary">Edit</ActionButton>
                  </div>
                </SurfaceCard>
              )}
            </div>
          );
        })}
      </div>
    </SurfaceCard>
  );
};
