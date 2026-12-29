import { FileText } from 'lucide-react';
import { newKey } from '@vrooli/compute-ui/press';
import { EmptyState } from '@vrooli/react-component-library/EmptyState/1';
import { Progress } from '@vrooli/react-component-library/Progress/1';
import { StatusBadge, type StatusTone } from '@vrooli/react-component-library/StatusBadge/1';
import type { Investigation } from '../../../types';
import { InvestigationStatus } from '../../../types';
import { apiFetch } from '../../../shared/api/apiFetch';
import { useApiErrorNotification } from '../../../shared/notifications/useApiErrorNotification';
import { useRef, useState } from 'react';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import { str, bool } from '../../../shared/utils/typeGuards';
import { ReportBody } from '../../../shared/report/ReportBody';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { ActionButton } from '../../../shared/components/ActionButton';
import { requestValueWithDeadline } from '../../../shared/asyncRequest';
import { isAbortError } from '../../../shared/utils/errors';
import './InvestigationsPanel.css';


interface InvestigationsPanelProps {
  investigations: Investigation[];
  embedded?: boolean;
  isFiltered?: boolean;
  onClearFilter?: () => void;
}

const investigationStatusLabel = (status: InvestigationStatus): string => {
  switch (status) {
    case InvestigationStatus.QUEUED: return 'queued';
    case InvestigationStatus.IN_PROGRESS: return 'in progress';
    case InvestigationStatus.COMPLETED: return 'completed';
    case InvestigationStatus.FAILED: return 'failed';
    case InvestigationStatus.STOPPED: return 'stopped';
    case InvestigationStatus.CANCELLED: return 'cancelled';
    default: return 'unknown';
  }
};

export const InvestigationsPanel = ({ investigations, embedded = false, isFiltered = false, onClearFilter }: InvestigationsPanelProps) => {
  const showApiError = useApiErrorNotification();
  const [triggering, setTriggering] = useState(false);
  const requestKey = useRef<string | null>(null);
  const triggerInFlight = useRef(false);
  const retryingUnknownRequest = requestKey.current !== null;

  const triggerInvestigation = async () => {
    if (triggerInFlight.current) return;
    triggerInFlight.current = true;
    setTriggering(true);
    const key = requestKey.current ?? newKey();
    requestKey.current = key;
    const controller = new AbortController();
    try {
      await requestValueWithDeadline(controller, signal => apiFetch('/investigations/trigger', {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          'Idempotency-Key': key,
        },
        signal,
      }));
      requestKey.current = null;
    } catch (error) {
      if (!isAbortError(error)) showApiError(error);
    } finally {
      triggerInFlight.current = false;
      setTriggering(false);
    }
  };

  const getStatusBadgeTone = (status: InvestigationStatus): StatusTone => {
    if (status === InvestigationStatus.COMPLETED) return 'success';
    if (status === InvestigationStatus.IN_PROGRESS) return 'warning';
    if (status === InvestigationStatus.FAILED) return 'danger';
    return 'neutral';
  };

  const renderInvestigationCard = (investigation: Investigation, options?: { compact?: boolean }) => {
    const compact = options?.compact ?? false;
    const formattedStart = investigation.startTime
      ? timestampDate(investigation.startTime).toLocaleString()
      : 'Unknown';
    const details = investigation.details ?? {};
    const operationMode = str(details['operation_mode']) ?? 'report-only';
    const riskLevel = str(details['risk_level']);
    const agentModel = str(details['agent_model']);
    const agentResource = str(details['agent_resource']);
    const userNote = str(details['user_note']);
    const autoFix = bool(details['auto_fix']) ?? false;
    const runId = str(details['run_id']);
    const agentError = str(details['agent_error']) ?? str(details['error']);
    const progress = typeof investigation.progress === 'number'
      && Number.isFinite(investigation.progress)
      && investigation.progress >= 0
      && investigation.progress <= 100
      ? investigation.progress
      : undefined;
    const confidenceScore = typeof investigation.confidenceScore === 'number' ? investigation.confidenceScore : undefined;
    const confidencePercent = confidenceScore !== undefined && Number.isFinite(confidenceScore)
      ? Math.round(Math.max(0, Math.min(1, confidenceScore)) * 100)
      : undefined;

    return (
      <SurfaceCard
        key={investigation.id}
        variant="inset"
        padding="compact"
      >
        <div className="investigation-header">
          <span className="text-sm font-bold text-bright">
            Investigation {investigation.id}
          </span>
          <div className="investigation-status-badges">
            {autoFix && (
              <StatusBadge tone="info">Auto-Fix</StatusBadge>
            )}
            <StatusBadge tone={getStatusBadgeTone(investigation.status)}>
              {investigationStatusLabel(investigation.status)}
            </StatusBadge>
          </div>
        </div>

        <div className="investigation-meta">
          <span className="text-xs text-muted">Started: {formattedStart}</span>
          <span className="text-xs text-muted">Mode: {operationMode}</span>
          {agentModel && <span className="text-xs text-muted">Model: {agentModel}</span>}
          {agentResource && <span className="text-xs text-muted">Resource: {agentResource}</span>}
          {riskLevel && (
            <span className="text-xs font-semibold investigation-risk" data-risk-level={riskLevel}>
              Risk: {riskLevel}
            </span>
          )}
        </div>

        {typeof progress === 'number' && !compact && (
          <div className="mb-sm">
            <Progress className="investigation-progress" label={`Investigation ${investigation.id} progress`} value={progress} showValue={false} size="sm" />
            <span className="text-xs text-muted">Progress: {Math.round(progress)}%</span>
          </div>
        )}

        {(investigation.findings || investigation.steps?.length || runId || agentError) && (
          <details className="investigation-evidence">
            <summary className="text-sm font-semibold">
              Review findings and activity
            </summary>
            <div className="investigation-evidence__body">
              {investigation.findings ? (
                <ReportBody text={investigation.findings} className="report-body-inset mb-sm" />
              ) : (
                <p className="text-sm text-muted">No findings were returned for this investigation.</p>
              )}

              {investigation.steps && investigation.steps.length > 0 && (
                <ol className="investigation-evidence__steps" aria-label="Investigation steps">
                  {investigation.steps.map((step, index) => (
                    <li key={`${investigation.id}-step-${index}`}>
                      <strong>{step.name || `Step ${index + 1}`}</strong>
                      <span className="text-muted"> — {String(step.status || 'status unavailable').replaceAll('_', ' ')}</span>
                      {step.findings && <ReportBody text={step.findings} className="report-body-inset" />}
                    </li>
                  ))}
                </ol>
              )}

              {runId && <p className="text-xs text-muted">Agent run: <code>{runId}</code></p>}
              {agentError && (
                <p className="text-sm text-error" role="status">
                  {agentError}
                </p>
              )}
              {autoFix && (
                <p className="text-xs text-muted">
                  Automatic repair was enabled for this run. The status above describes the investigation run; check current system evidence before treating a condition as resolved.
                </p>
              )}
            </div>
          </details>
        )}

        {!investigation.findings && investigation.status === InvestigationStatus.FAILED && (
          <p className="text-sm text-error" role="status">
            This investigation failed before returning findings. Review any run error above, then start a new investigation only after checking whether its requested action already took effect.
          </p>
        )}

        {userNote && (
          <div className="text-xs text-muted investigations-panel__caption">
            User Note: {userNote}
          </div>
        )}

        {confidencePercent !== undefined && (
          <div className="investigation-confidence">
            <span className="text-xs text-muted">Confidence:</span>
            <Progress
              className="investigation-confidence-progress"
              label={`Investigation confidence ${String(confidencePercent)}%`}
              value={confidencePercent}
              showValue={false}
              size="sm"
              tone={confidencePercent >= 80 ? 'success' : confidencePercent >= 60 ? 'warning' : 'danger'}
            />
            <span className="text-xs text-accent">{confidencePercent}%</span>
          </div>
        )}
      </SurfaceCard>
    );
  };

  // If embedded, render without header
  if (embedded) {
    return (
      <div className="investigation-list">
        {investigations.length === 0 ? (
          <EmptyState
            density="compact"
            icon={<FileText size={16} />}
            title={isFiltered ? 'No investigations match this search' : 'No investigations yet'}
            description={isFiltered ? 'Try another search term.' : 'Run an anomaly check to generate reports.'}
            action={retryingUnknownRequest && embedded ? (
              <ActionButton disabled={triggering} aria-busy={triggering} onClick={() => { void triggerInvestigation(); }}>
                {triggering ? 'Retrying…' : 'Retry same request'}
              </ActionButton>
            ) : undefined}
            actionLabel={isFiltered ? 'Clear search' : embedded ? 'Run anomaly check' : undefined}
            onAction={isFiltered ? onClearFilter : embedded ? triggerInvestigation : undefined}
          />
        ) : (
          investigations.map(investigation => renderInvestigationCard(investigation, { compact: true }))
        )}
      </div>
    );
  }

  return (
    <SurfaceCard className="investigations-panel" role="region" aria-labelledby="investigations-panel-title">
      <div className="flex-row-between mb-md">
        <h2 id="investigations-panel-title" className="section-heading">
          RECENT INVESTIGATIONS
        </h2>
        <ActionButton
          variant="primary"
          disabled={triggering}
          aria-busy={triggering}
          onClick={() => { void triggerInvestigation(); }}
        >
          {triggering ? 'Starting…' : requestKey.current ? 'Retry same request' : 'Run anomaly check'}
        </ActionButton>
      </div>

      <div className="investigation-list">
        {investigations.length === 0 ? (
          <EmptyState
            density="compact"
            icon={<FileText size={16} />}
            title="No investigations yet"
            description="Run an anomaly check to generate reports."
          />
        ) : (
          investigations.map(investigation => renderInvestigationCard(investigation))
        )}
      </div>
    </SurfaceCard>
  );
};
