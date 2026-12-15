
import { useState } from 'react';
import { ActionButton } from '../../../shared/components/ActionButton';
import { Alert } from '@vrooli/react-component-library/Alert/1';
import { LOADING_INDICATOR_DELAY_MS } from '../../../shared/asyncPresentation';
import { usePendingIndicator } from '../../../shared/hooks/usePendingIndicator';
export interface MetricSourceFailure {
  source: string;
  message: string;
  hasPreviousData: boolean;
}

export interface MetricSourceFailureNoticeProps {
  failures: MetricSourceFailure[];
  onRetry: () => void | Promise<void>;
}

/** Makes failed metric refreshes visible on detail routes that retain last-good data. */
export function MetricSourceFailureNotice({ failures, onRetry }: MetricSourceFailureNoticeProps) {
  const [isRetrying, setIsRetrying] = useState(false);
  const showRetrying = usePendingIndicator(isRetrying, LOADING_INDICATOR_DELAY_MS);
  if (failures.length === 0) return null;
  const hasUnavailableSource = failures.some(({ hasPreviousData }) => !hasPreviousData);
  const sourceSummary = failures.map(({ source }) => source).join(' · ');
  const retry = async () => {
    if (isRetrying) return;
    setIsRetrying(true);
    try {
      await onRetry();
    } catch {
      // The source notice remains visible; a later refresh can be retried.
    } finally {
      setIsRetrying(false);
    }
  };

  return (
    <Alert
      tone={hasUnavailableSource ? 'danger' : 'warning'}
      title={hasUnavailableSource ? 'Some readings unavailable' : 'Showing last successful readings'}
      descriptionAs="div"
      description={(
        <>
          <div>Could not refresh {sourceSummary.toLowerCase()}.</div>
          <details className="text-dim-xs">
            <summary>Failure details</summary>
            <ul>
              {failures.map(({ source, message, hasPreviousData }) => (
                <li key={source}>
                  <strong>{source}:</strong> {message} {hasPreviousData
                    ? 'Last successful values remain visible.'
                    : 'No successful reading is available yet.'}
                </li>
              ))}
            </ul>
          </details>
        </>
      )}
      actions={<ActionButton
        type="button"
        onClick={() => { void retry(); }}
        disabled={isRetrying}
        pending={showRetrying}
        pendingLabel="Refreshing…"
      >
        Retry
      </ActionButton>}
    />
  );
}
