// DOC: docs/concepts/ARCHITECTURE.md#machine-selection-and-remote-presence
//
// The strip is a safety feature, not decoration: the failure it prevents is
// reading one machine's 94% disk and acting on a different machine. It is not
// a modal, not a dismissible banner and not a toast, because the condition it
// describes is a persistent property of the window.
//
// Identity, reading freshness, and recovery live together here so a remote
// subject has one persistent, unambiguous context on every route.
import { ArrowLeft, RefreshCw, ShieldCheck } from 'lucide-react';
import { useState } from 'react';
import { ActionButton } from '../../../shared/components/ActionButton';
import { isApiError, toApiError } from '../../../shared/api/apiFetch';
import { LOADING_INDICATOR_DELAY_MS } from '../../../shared/asyncPresentation';
import { usePendingIndicator } from '../../../shared/hooks/usePendingIndicator';
import { useSingleFlightAction } from '../../../shared/hooks/useSingleFlightAction';
import { StatusBadge } from '@vrooli/react-component-library/StatusBadge/1';
import { formatDurationSeconds } from '../../../shared/utils/formatters';
import { describeMachine, machinePresenceTone } from '../presence';
import type { Machine } from '../../../types';
import './machine-presence.css';

interface MachineIdentityStripProps {
  machine: Machine;
  /** The polling loop has failed enough consecutive times to distrust the view. */
  isStale: boolean;
  paused?: boolean;
  lastSuccessfulFetch?: Date | null;
  retryIntervalSeconds?: number;
  firstSamplePending?: boolean;
  refreshing?: boolean;
  refreshError?: string;
  onRetry: () => void | Promise<void>;
  onGrantAccess?: () => void | Promise<void>;
  onBackToLocal: () => void;
}

export const MachineIdentityStrip = ({
  machine,
  isStale,
  paused = false,
  lastSuccessfulFetch = null,
  retryIntervalSeconds = 0,
  firstSamplePending = false,
  refreshing = false,
  refreshError,
  onRetry,
  onGrantAccess,
  onBackToLocal
}: MachineIdentityStripProps) => {
  const presence = describeMachine(machine);
  const { access } = presence;
  const unreachable = access.kind === 'offline' || access.kind === 'revoked';
  const canRead = access.kind === 'ready';
  const needsRetry = !canRead || isStale || firstSamplePending || Boolean(refreshError);
  const { pending: retryPending, run: retry } = useSingleFlightAction(onRetry);
  const [granting, setGranting] = useState(false);
  const [grantError, setGrantError] = useState<string | null>(null);
  const retrying = refreshing || retryPending;
  const showRetrying = usePendingIndicator(retrying, LOADING_INDICATOR_DELAY_MS);
  const grant = async () => {
    if (!onGrantAccess) return;
    setGranting(true);
    setGrantError(null);
    try {
      await onGrantAccess();
    } catch (error) {
      setGrantError(isApiError(error) ? toApiError(error).error : error instanceof Error ? error.message : 'Could not grant access.');
    } finally {
      setGranting(false);
    }
  };
  const tone = machinePresenceTone(presence, isStale);
  const readiness = machine.readiness ?? [];
  const badgeTone = !canRead || isStale || refreshError ? 'warning' : 'neutral';
  const retryHint = paused ? 'monitoring paused' : retryIntervalSeconds > 0 ? 'retrying every ' + formatDurationSeconds(retryIntervalSeconds) : '';
  const lastReading = lastSuccessfulFetch
    ? 'Last reading ' + lastSuccessfulFetch.toLocaleTimeString(undefined, { hour12: false })
    : 'No reading yet';

  // The channel and the reading can fail independently. Show the actionable
  // reason inline, and never offer a new grant to repair a failed read.
  const reading = () => {
    if (unreachable) return {
      label: access.kind === 'revoked' ? 'Revoked' : 'Unavailable',
      detail: `No readings · ${presence.age ? `last seen ${presence.age} ago` : 'never seen'}`,
    };
    if (access.kind === 'grant') return { label: access.label, detail: 'Grant Vega read access to this machine.' };
    if (access.kind === 'unverified') return { label: access.label, detail: 'Retry to verify this machine before reading.' };
    if (refreshError || isStale) return {
      label: paused ? 'Paused' : lastSuccessfulFetch ? 'Updates delayed' : 'Readings unavailable',
      detail: [lastReading, retryHint].filter(Boolean).join(' · '),
    };
    if (paused) return { label: 'Paused' };
    if (firstSamplePending) return { label: 'Remote', detail: 'Waiting for the first reading' };
    return { label: 'Remote' };
  };
  const { label, detail } = reading();

  return (
    <div className="machine-strip" data-tone={tone} data-testid="machine-identity-strip" role="status" aria-live="polite">
      <div className="machine-strip__bar">
        <div className="machine-strip__content">
          <div className="machine-strip__identity">
            <span><b>{machine.name}</b> · {presence.platform}</span>
            <StatusBadge tone={badgeTone}>{label}</StatusBadge>
          </div>
          {detail && <p className="machine-strip__freshness">{detail}</p>}
          {canRead && refreshError && <p className="machine-strip__error">{refreshError}</p>}
          {unreachable && readiness.length > 0 && (
            <details className="machine-strip__details">
              <summary>Connection checks · {readiness.filter(fact => fact.passed).length}/{readiness.length} ready</summary>
              <p>{presence.unreachableReason ? `Unavailable: ${presence.unreachableReason}. ` : ''}Check the connection in vrooli-bridge and relink if needed.</p>
              <ul className="machine-strip__readiness">
                {readiness.map(fact => (
                  <li key={fact.identity} data-passed={fact.passed}>
                    <span aria-hidden="true">{fact.passed ? '✓' : '✕'}</span>
                    <span className="rcl-visually-hidden">{fact.passed ? 'passing' : 'failing'}</span>
                    {fact.identity.replace(/_/g, ' ')}
                  </li>
                ))}
              </ul>
            </details>
          )}
          {grantError && <p role="alert" className="machine-strip__error">{grantError}</p>}
        </div>

        <div className="machine-strip__actions">
          {presence.grantLabel && !unreachable ? (
            <StatusBadge title={presence.grantDetail}>{presence.grantLabel}</StatusBadge>
          ) : null}
          {access.kind === 'grant' && onGrantAccess ? (
            <ActionButton type="button" variant="primary" disabled={granting} pending={granting} pendingLabel="Granting…" onClick={() => { void grant(); }}>
              <ShieldCheck size={13} aria-hidden="true" />
              Grant read access
            </ActionButton>
          ) : null}
          {needsRetry ? (
            <ActionButton type="button" data-testid="machine-strip-retry" disabled={retrying} pending={showRetrying} pendingLabel={refreshing && firstSamplePending ? 'Reading…' : 'Retrying…'} onClick={() => { void retry().catch(() => undefined); }}>
              <RefreshCw size={13} aria-hidden="true" />
              {firstSamplePending ? 'Read now' : 'Retry now'}
            </ActionButton>
          ) : null}
          <ActionButton type="button" data-testid="back-to-local" onClick={onBackToLocal}>
            <ArrowLeft size={13} aria-hidden="true" />
            Back to this computer
          </ActionButton>
        </div>
      </div>
    </div>
  );
};
