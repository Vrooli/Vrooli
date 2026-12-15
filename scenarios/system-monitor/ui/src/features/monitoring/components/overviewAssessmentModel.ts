import type { MetricsResponse } from '../../../types';
import type { Alert } from '../../../types';
import { measuredUnitEvidenceIssue, measuredValueInUnit } from '../../metrics/metricEvidence';
import type { AlertFeed } from '../serverAlerts';
import { alertEvaluationFreshnessIssue, rankActiveAlerts } from '../../../shared/utils/alertRouting';
import { formatCompactAge } from '../../../shared/utils/formatters';

export type OverviewAssessmentState = 'clear' | 'attention' | 'unknown' | 'snapshot' | 'remote' | 'loading';

export interface OverviewAssessmentResult {
  state: OverviewAssessmentState;
  severity?: Alert['severity'];
  title: string;
  summary: string;
  detail: string;
  action?: OverviewAssessmentAction;
}

export type OverviewAssessmentAction =
  | { kind: 'refresh'; label: 'Retry readings' };

const refreshReadingsAction: OverviewAssessmentAction = { kind: 'refresh', label: 'Retry readings' };

const readingsNeedRefresh = (input: OverviewAssessmentInput) => Boolean(input.metricsError || input.currentReadingsStale);

// Allow two missed passes for scheduling jitter before withdrawing a verified
// no-alert assessment. The cadence comes from the evaluator's live settings.
export interface OverviewAssessmentInput {
  metrics: MetricsResponse | null;
  alerts: readonly Alert[];
  feed: AlertFeed;
  processorActive?: boolean;
  processorStatusStale?: boolean;
  processorStatusLoading?: boolean;
  currentReadingsLoading?: boolean;
  currentReadingsStale?: boolean;
  metricsError?: string;
  remoteSubject: boolean;
  viewPaused: boolean;
}

function evaluationAge(feed: AlertFeed, nowMs: number): string {
  const evaluatedAt = Date.parse(feed.evaluatedAt ?? '');
  return `${formatCompactAge((nowMs - evaluatedAt) / 1000)} ago`;
}

function issueDetails(issues: readonly string[]): string {
  const visible = issues.slice(0, 2);
  if (issues.length > visible.length) visible.push(`+${String(issues.length - visible.length)} more`);
  return visible.join('; ');
}

const coreSignalIssue = (metric: MetricsResponse['cpu'] | undefined, label: string, nowMs: number): string | undefined => {
  if (!metric) return `${label} has not been measured`;
  if (metric.state.case !== 'measured') {
    const reason = metric.state.value;
    return typeof reason === 'string' && reason.trim() ? `${label}: ${reason}` : `${label} is not measured`;
  }
  const value = measuredValueInUnit(metric, 'percent', nowMs);
  if (value === undefined) return `${label}: ${measuredUnitEvidenceIssue(metric, 'percent', nowMs) ?? 'measurement evidence is incomplete'}`;
  if (value < 0 || value > 100) return `${label} is outside the valid 0–100% range`;
  return undefined;
};

function coreReadingIssues(input: OverviewAssessmentInput, nowMs: number): string[] {
  const issues = [
    coreSignalIssue(input.metrics?.cpu, 'CPU', nowMs),
    coreSignalIssue(input.metrics?.memory, 'Memory', nowMs),
  ];
  return issues.filter((issue): issue is string => issue !== undefined);
}

function assessmentIssues(input: OverviewAssessmentInput, nowMs: number): string[] {
  const issues: string[] = [];
  if (input.metricsError) issues.push(`readings could not be refreshed: ${input.metricsError}`);
  if (input.currentReadingsStale) issues.push('current readings are stale');
  if (input.feed.status !== 'ready') {
    const stateDescription: Record<AlertFeed['status'], string> = {
      loading: 'alert evaluation is still loading',
      ready: 'alert evaluation is ready',
      unevaluated: 'alert rules have not completed an evaluation',
      paused: 'alert evaluation is paused',
      error: input.feed.error ? `alert state could not be refreshed: ${input.feed.error}` : 'alert state could not be refreshed',
    };
    issues.push(stateDescription[input.feed.status]);
  }
  if (input.feed.ruleIssues.length > 0) {
    const names = input.feed.ruleIssues.slice(0, 2).map(issue => issue.ruleId).join(', ');
    const remainder = input.feed.ruleIssues.length > 2 ? ` and ${String(input.feed.ruleIssues.length - 2)} more` : '';
    issues.push(`${String(input.feed.ruleIssues.length)} alert ${input.feed.ruleIssues.length === 1 ? 'check did' : 'checks did'} not evaluate${names ? ` (${names}${remainder})` : ''}`);
  }
  if (input.processorStatusStale) {
    issues.push('monitoring processor status is stale');
  } else if (input.processorActive !== true) {
    issues.push(input.processorActive === false ? 'the monitoring processor is inactive' : 'monitoring processor status is unavailable');
  }
  if (input.feed.status === 'ready') {
    const freshnessIssue = alertEvaluationFreshnessIssue(input.feed, nowMs);
    if (freshnessIssue) issues.push(freshnessIssue);
  }
  if (!input.metricsError || input.metrics) {
    issues.push(...coreReadingIssues(input, nowMs));
  }
  return issues;
}

function assessmentWithoutPause(input: OverviewAssessmentInput, nowMs: number): OverviewAssessmentResult {
  if (input.remoteSubject) {
    return {
      state: 'remote',
      title: "Remote alerts aren't evaluated",
      summary: '',
      detail: '',
    };
  }

  const rankedActive = rankActiveAlerts(input.alerts);
  const active = rankedActive.length;
  const issues = assessmentIssues(input, nowMs);
  if (active > 0) {
    const qualified = issues.length > 0;
    return {
      state: 'attention',
      severity: rankedActive[0]?.severity,
      title: 'System needs attention',
      summary: qualified
        ? input.currentReadingsStale ? '' : 'Some checks are incomplete'
        : `Checked ${evaluationAge(input.feed, nowMs)}`,
      detail: qualified
        ? issueDetails(issues)
        : '',
      ...(readingsNeedRefresh(input) ? { action: refreshReadingsAction } : {}),
    };
  }

  // Startup is a real state, not a particular combination of diagnostic copy.
  // Keep it explicit so copy edits cannot silently change the health verdict.
  if (input.currentReadingsLoading
    && !input.metrics
    && !input.metricsError
    && (input.feed.status === 'loading' || input.feed.status === 'ready')
    && input.feed.ruleIssues.length === 0
    && (input.feed.status === 'loading' || !alertEvaluationFreshnessIssue(input.feed, nowMs))
    && !input.processorStatusStale
    && (input.processorActive === true
      || (input.processorActive === undefined && input.processorStatusLoading === true))) {
    return { state: 'loading', title: 'Collecting readings', summary: '', detail: '' };
  }

  if (input.feed.status === 'loading'
    && input.metrics
    && !input.metricsError
    && input.processorActive === true
    && !input.processorStatusStale
    && input.feed.ruleIssues.length === 0
    && coreReadingIssues(input, nowMs).length === 0) {
    return { state: 'loading', title: 'Checking alerts', summary: '', detail: '' };
  }

  if (issues.length > 0) {
    return {
      state: 'unknown',
      title: 'Checks incomplete',
      summary: input.currentReadingsStale
        ? ''
        : input.feed.status === 'loading' ? 'Alert checks are still loading' : '',
      detail: issueDetails(issues),
      ...(readingsNeedRefresh(input) ? { action: refreshReadingsAction } : {}),
    };
  }

  return {
    state: 'clear',
    title: 'No active alerts',
    summary: `Checked ${evaluationAge(input.feed, nowMs)}`,
    detail: '',
  };
}

export function deriveOverviewAssessment(input: OverviewAssessmentInput, nowMs = Date.now()): OverviewAssessmentResult {
  const assessment = assessmentWithoutPause(input, nowMs);
  if (!input.viewPaused || input.remoteSubject) return assessment;

  const hasActiveConditions = input.alerts.some(alert => !alert.resolved);
  const snapshotTitle = assessment.state === 'clear'
    ? 'Paused view · no active alerts'
    : hasActiveConditions || assessment.state === 'attention'
      ? 'Paused view · active alerts'
      : 'Paused view · checks incomplete';

  return {
    state: 'snapshot',
    title: snapshotTitle,
    summary: 'Collection continues; readings may be stale.',
    detail: assessment.state === 'loading' ? assessment.title : assessment.detail,
    ...(assessment.action?.kind !== 'refresh' && assessment.action ? { action: assessment.action } : {}),
  };
}
