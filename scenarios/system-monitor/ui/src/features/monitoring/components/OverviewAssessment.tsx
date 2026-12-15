import { useState, type ReactNode } from 'react';
import { deriveOverviewAssessment } from './overviewAssessmentModel';
import type { OverviewAssessmentInput } from './overviewAssessmentModel';
import { Button } from '@vrooli/react-component-library/Button/2';
import { PageHeader } from '@vrooli/react-component-library/PageHeader/2';
import { RotateCw } from 'lucide-react';
import { LOADING_INDICATOR_DELAY_MS } from '../../../shared/asyncPresentation';
import { usePendingIndicator } from '../../../shared/hooks/usePendingIndicator';
import './OverviewAssessment.css';

interface OverviewAssessmentProps extends OverviewAssessmentInput {
  onRefresh?: () => void | Promise<void>;
  children?: ReactNode;
  nowMs?: number;
}
export function OverviewAssessment({ onRefresh, children, nowMs = Date.now(), ...props }: OverviewAssessmentProps) {
  const [refreshing, setRefreshing] = useState(false);
  const showRefreshing = usePendingIndicator(refreshing, LOADING_INDICATOR_DELAY_MS);
  const assessment = deriveOverviewAssessment(props, nowMs);
  const action = assessment.action;
  const refreshReadings = async () => {
    if (refreshing || !onRefresh) return;
    setRefreshing(true);
    try {
      await onRefresh();
    } catch {
      // The monitoring hook owns and presents the request failure.
    } finally {
      setRefreshing(false);
    }
  };
  return (
    <section className="overview-assessment" data-state={assessment.state} data-severity={assessment.severity} aria-label="Current system assessment" role="region">
      <PageHeader
        className="overview-assessment__header"
        level={1}
        density="compact"
        title={<span aria-live="polite">{assessment.title}</span>}
        titleTestId="system-monitor-dashboard"
        headingId="system-monitor-dashboard"
        description={(
          <span className="overview-assessment__summary" aria-hidden={!assessment.summary || undefined}>
            {assessment.summary}
          </span>
        )}
        actions={action && onRefresh ? (
          <Button type="button" variant="secondary" size="sm" icon={<RotateCw size={15} />} onClick={() => { void refreshReadings(); }} disabled={refreshing} pending={showRefreshing} pendingLabel="Retrying…">
            {action.label}
          </Button>
        ) : undefined}
      />
      {children}
      {assessment.detail && assessment.detail !== assessment.summary && (
        <details className="overview-assessment__details">
          <summary>Why?</summary>
          <p>{assessment.detail}</p>
        </details>
      )}
    </section>
  );
}
