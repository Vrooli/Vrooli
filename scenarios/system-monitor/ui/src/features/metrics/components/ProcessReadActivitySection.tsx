import { useCallback, useEffect, useRef, useState } from 'react';
import { ActionButton } from '../../../shared/components/ActionButton';
import { DetailSection } from './MetricDetailViews';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { formatTimeLabel } from '../../../shared/utils/formatters';
import { fetchDiskReadActivity } from '../diskReadActivity';
import type { DiskReadActivity } from '../diskReadActivity';
import { requestWithDeadline } from '../../../shared/asyncRequest';

/** On-demand host-wide process sampling, kept separate from volume-attributed disk evidence. */
export function ProcessReadActivitySection({ mount, disabledReason }: { mount: string; disabledReason?: string }) {
  const [sample, setSample] = useState<DiskReadActivity | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  const requestRef = useRef<AbortController | null>(null);

  useEffect(() => () => {
    requestRef.current?.abort();
    requestRef.current = null;
  }, []);

  const runSample = useCallback(async () => {
    requestRef.current?.abort();
    const controller = new AbortController();
    requestRef.current = controller;
    setLoading(true);
    setError(null);
    try {
      const result = await requestWithDeadline(controller, fetchDiskReadActivity);
      if (requestRef.current !== controller || result.kind === 'aborted') return;
      if (result.kind === 'timeout') {
        setError('Process read sampling timed out. The system state was not changed.');
        return;
      }
      setSample(result.value);
    } catch (cause) {
      if (requestRef.current !== controller || controller.signal.aborted) return;
      setError(cause instanceof Error ? cause.message : String(cause));
    } finally {
      if (requestRef.current === controller) {
        requestRef.current = null;
        setLoading(false);
      }
    }
  }, []);

  return (
    <DetailSection id="disk-hot-writers" title="Process read activity">
      <SurfaceCard className="flex-col-gap-md">
        <div className="card-subtitle">On-demand host-wide comparison · not attributed to {mount}</div>
        <div className="flex-row-baseline">
          <ActionButton type="button" onClick={() => { void runSample(); }} disabled={loading || Boolean(disabledReason)} title={disabledReason} variant="primary">
            {loading ? 'Sampling process reads…' : error ? 'Retry process-read sample' : 'Sample process reads (2-second sample)'}
          </ActionButton>
          {loading && <span role="status" aria-live="polite" className="text-dim-xs">Sampling up to 4,096 processes. This does not change system state.</span>}
          {disabledReason && !loading && <span role="status" className="text-dim-xs">{disabledReason}</span>}
        </div>
        {error && <div role="alert" className="card-subtitle">Read activity could not be refreshed: {error}. {sample ? 'The previous dated sample remains visible.' : 'No process sample is available yet.'}</div>}
        {sample && (
          <div className="flex-col-gap-sm" aria-label="Process read activity results">
            <div className="card-subtitle">
              {sample.status.replaceAll('_', ' ')} · {sample.windowSeconds?.toFixed(1) ?? '—'}s · {sample.matched ?? 0} matched
              {sample.lastObservedAt ? ` · ${formatTimeLabel(sample.lastObservedAt)}` : ''}
            </div>
            {(sample.reason || sample.truncated || sample.rowsTruncated) && (
              <div className="card-subtitle" role="status">
                {sample.reason ?? 'The process list or result rows reached their observation bound.'}
                {sample.truncated ? ' Process inventory was truncated.' : ''}
                {sample.rowsTruncated ? ' Only the highest-rate rows are shown.' : ''}
              </div>
            )}
            {sample.storageRows.length > 0 ? (
              <div className="overflow-x-auto">
                <table className="data-table">
                  <thead><tr><th>Process</th><th>Owner</th><th>Storage read MB/s</th><th>Read return MB/s</th></tr></thead>
                  <tbody>{sample.storageRows.map(row => (
                    <tr key={`${String(row.pid)}-${String(row.intervalSeconds)}`}>
                      <td className="text-bright">{row.name} <span className="text-dim-xs">PID {row.pid}</span></td>
                      <td>{row.owner || 'Unattributed'}</td>
                      <td>{(row.storageBytesPerSecond / 1_000_000).toFixed(2)}</td>
                      <td>{(row.returnedBytesPerSecond / 1_000_000).toFixed(2)}</td>
                    </tr>
                  ))}</tbody>
                </table>
              </div>
            ) : (
              <div className="text-muted">{sample.status === 'measured' ? 'No matched process read rates were detected in this sample.' : 'No process rows were available; the sample is not a confirmed zero.'}</div>
            )}
            <details>
              <summary>Sample coverage and method</summary>
              <p className="text-dim-xs">{sample.permissionDenied ?? 0} permission-limited · {sample.unreadable ?? 0} unreadable · {sample.disappeared ?? 0} disappeared · {sample.unmatched ?? 0} unmatched</p>
              <p className="text-dim-xs">{sample.semantics}</p>
            </details>
          </div>
        )}
      </SurfaceCard>
    </DetailSection>
  );
}
