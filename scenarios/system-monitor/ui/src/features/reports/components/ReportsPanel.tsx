import { revealInMain } from '../../../shared/dom/appShellScroll';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { useState, useEffect, useRef, useMemo } from 'react';
import { BarChart, TrendingUp, RefreshCw, Loader } from 'lucide-react';
import { Button } from '@vrooli/react-component-library/Button/2';
import type { EnhancedSystemReport } from '../../../types';
import { LoadingSkeleton } from '../../../shared/components/LoadingSkeleton';
import { SearchInput } from '@vrooli/react-component-library/SearchInput/1';
import { Stat } from '@vrooli/react-component-library/Stat/1';
import { StatCard } from '@vrooli/react-component-library/StatCard/1';
import { extractErrorMessage, protoFetch } from '../../../shared/api/apiFetch';
import { SignInFirst } from '../../../shared/signIn/SignInFirst';
import { isAbortError } from '../../../shared/utils/errors';
import { parseListReportsResponse, parseGenerateReportResponse, parseGetReportResponse } from '../../../shared/api/proto-contracts/reports';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import { ReportInline } from '../../../shared/report/ReportBody';
import { ActionButton } from '../../../shared/components/ActionButton';
import { useMountedRef } from '../../../shared/hooks/useMountedRef';
import { requestValueWithDeadline } from '../../../shared/asyncRequest';
import { useRemoteReadOnly } from '../../machines/subjectContext';
import './ReportsPanel.css';


type ReportsLoadState =
  | { kind: 'loading' }
  | { kind: 'ready' }
  | { kind: 'refreshing' }
  | { kind: 'failed'; message: string };

type ReportGenerationState =
  | { kind: 'idle' }
  | { kind: 'generating'; reportType: 'daily' | 'weekly' }
  | { kind: 'unknown'; reportType: 'daily' | 'weekly' };

type ReportDetailState =
  | { kind: 'closed' }
  | { kind: 'loading'; reportId: string }
  | { kind: 'ready'; reportId: string; report: EnhancedSystemReport }
  | { kind: 'failed'; reportId: string; message: string };

export const ReportsPanel = () => {
  const [reports, setReports] = useState<EnhancedSystemReport[] | null>(null);
  const [loadState, setLoadState] = useState<ReportsLoadState>({ kind: 'loading' });
  const [generationState, setGenerationState] = useState<ReportGenerationState>({ kind: 'idle' });
  const [search, setSearch] = useState('');
  const [detail, setDetail] = useState<ReportDetailState>({ kind: 'closed' });
  const isRefreshing = loadState.kind === 'refreshing';
  const isReportsBusy = loadState.kind === 'loading' || isRefreshing;
  const generatingType = generationState.kind === 'generating' ? generationState.reportType : null;
  const isGenerating = generatingType !== null;
  const hasUnknownGeneration = generationState.kind === 'unknown';
  const filteredReports = useMemo(() => {
    if (reports === null) return [];
    const query = search.trim().toLocaleLowerCase();
    if (!query) return reports;
    return reports.filter(report => {
      const searchable = [
        report.reportId, report.reportType, report.dateRangeDisplay, report.actualDuration,
        report.executiveSummary?.overallHealth, report.executiveSummary?.timeDescription,
        ...(report.executiveSummary?.keyFindings ?? []), ...report.recommendations, ...report.highlights,
        ...report.trends.map(trend => `${trend.name} ${trend.direction} ${trend.changePercent}%`),
        ...report.signalCoverage.map(signal => `${signal.signal} ${signal.units} ${signal.sources.join(' ')} ${Object.keys(signal.stateCounts).join(' ')}`),
        ...report.alerts.map(alert => `${alert.severity} ${alert.metricName} ${alert.message} ${alert.observationSource} ${alert.observationCycleId}`),
      ];
      return searchable.some(value => String(value ?? '').toLocaleLowerCase().includes(query));
    });
  }, [reports, search]);
  const readOnly = useRemoteReadOnly();
  const mountedRef = useMountedRef();
  const reportListRequestRef = useRef(0);
  const detailRequestRef = useRef(0);
  const reportListControllerRef = useRef<AbortController | null>(null);
  const detailControllerRef = useRef<AbortController | null>(null);
  const generationControllerRef = useRef<AbortController | null>(null);
  const detailHeadingRef = useRef<HTMLHeadingElement>(null);
  const detailTriggerRef = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    if (detail.kind === 'closed') return;
    const frame = window.requestAnimationFrame(() => {
      revealInMain(detailHeadingRef.current);
      detailHeadingRef.current?.focus({ preventScroll: true });
    });
    return () => { window.cancelAnimationFrame(frame); };
  }, [detail.kind, detail.kind === 'closed' ? '' : detail.reportId]);

  const loadReports = async (isRefresh = false) => {
    reportListControllerRef.current?.abort();
    const controller = new AbortController();
    reportListControllerRef.current = controller;
    const requestId = ++reportListRequestRef.current;
    setLoadState({ kind: isRefresh ? 'refreshing' : 'loading' });
    try {
      const resp = await requestValueWithDeadline(controller, signal => protoFetch('/reports', parseListReportsResponse, { signal }));
      if (!mountedRef.current || requestId !== reportListRequestRef.current) return;
      setReports(resp.reports ?? []);
      setLoadState({ kind: 'ready' });
    } catch (err) {
      if (!isAbortError(err) && mountedRef.current && requestId === reportListRequestRef.current) {
        setLoadState({ kind: 'failed', message: extractErrorMessage(err, 'Failed to load reports') });
      }
    }
  };

  useEffect(() => {
    void loadReports();
    return () => {
      reportListControllerRef.current?.abort();
      detailControllerRef.current?.abort();
      generationControllerRef.current?.abort();
    };
  }, []);

  const generateReport = async (type: 'daily' | 'weekly') => {
    if (isGenerating || isReportsBusy || hasUnknownGeneration) return;
    let outcomeUnknown = false;
    generationControllerRef.current?.abort();
    const controller = new AbortController();
    generationControllerRef.current = controller;
    setGenerationState({ kind: 'generating', reportType: type });

    try {
      const response = await requestValueWithDeadline(controller, signal => protoFetch('/reports/generate', parseGenerateReportResponse, {
        method: 'POST',
        body: JSON.stringify({ type }),
        signal,
      }));

      if (!mountedRef.current) return;
      if (response.report) {
        const generated = response.report;
        setReports(previous => [generated, ...(previous ?? []).filter(report => report.reportId !== generated.reportId)]);
        setGenerationState({ kind: 'idle' });
      } else {
        outcomeUnknown = true;
        setGenerationState({ kind: 'unknown', reportType: type });
        await loadReports(true);
        return;
      }
      // Reload the full list to get consistent data
      await loadReports(true);
    } catch (error) {
      if (error instanceof SignInFirst) return;
      if (!isAbortError(error) && mountedRef.current) {
        outcomeUnknown = true;
        setGenerationState({ kind: 'unknown', reportType: type });
        await loadReports(true);
      }
    } finally {
      if (mountedRef.current && !outcomeUnknown) {
        setGenerationState({ kind: 'idle' });
      }
      if (generationControllerRef.current === controller) generationControllerRef.current = null;
    }
  };

  const openReport = async (reportId: string, trigger?: HTMLButtonElement) => {
    if (trigger) detailTriggerRef.current = trigger;
    detailControllerRef.current?.abort();
    const controller = new AbortController();
    detailControllerRef.current = controller;
    const requestId = ++detailRequestRef.current;
    setDetail({ kind: 'loading', reportId });
    try {
      const response = await requestValueWithDeadline(controller, signal => protoFetch(
        `/reports/${encodeURIComponent(reportId)}`,
        parseGetReportResponse,
        { signal },
      ));
      if (!mountedRef.current || requestId !== detailRequestRef.current) return;
      if (!response.report) throw new Error('The report service returned no report for this identity.');
      setDetail({ kind: 'ready', reportId, report: response.report });
    } catch (err) {
      if (!isAbortError(err) && mountedRef.current && requestId === detailRequestRef.current) setDetail({ kind: 'failed', reportId, message: extractErrorMessage(err, 'Unable to load report details') });
    }
  };

  return (
    <SurfaceCard className="reports-panel" role="region" aria-labelledby="reports-panel-title">
      <div className="flex-row-between mb-md">
        <h2 id="reports-panel-title" className="section-heading">Reports</h2>

        <div className="flex-row-center gap-sm">
          <Button
            variant="primary"
            size="sm"
            shape="square"
            className="reports-action"
            icon={generatingType === 'daily' ? <Loader size={16} className="spinning-loader" /> : <BarChart size={16} />}
            onClick={() => { void generateReport('daily'); }}
            disabled={readOnly || isGenerating || isReportsBusy || hasUnknownGeneration}
            title={readOnly ? 'Read-only access: report generation is disabled for this machine' : undefined}
          >
            {generatingType === 'daily' ? 'Generating…' : 'Generate daily'}
          </Button>
          <Button
            variant="secondary"
            size="sm"
            shape="square"
            className="reports-action"
            icon={generatingType === 'weekly' ? <Loader size={16} className="spinning-loader" /> : <TrendingUp size={16} />}
            onClick={() => { void generateReport('weekly'); }}
            disabled={readOnly || isGenerating || isReportsBusy || hasUnknownGeneration}
            title={readOnly ? 'Read-only access: report generation is disabled for this machine' : undefined}
          >
            {generatingType === 'weekly' ? 'Generating…' : 'Generate weekly'}
          </Button>
          <Button
            variant="ghost"
            size="sm"
            shape="square"
            className="reports-action"
            icon={isRefreshing ? <Loader size={16} className="spinning-loader" /> : <RefreshCw size={16} />}
            onClick={() => { void loadReports(true); }}
            disabled={isGenerating || isReportsBusy}
          >
            {isRefreshing ? 'Refreshing…' : reports === null && loadState.kind === 'failed' ? 'Retry' : 'Refresh'}
          </Button>
        </div>
      </div>
      {generationState.kind === 'unknown' && (
        <div className="error-banner text-sm report-generation-unknown" role="status">
          <p>We couldn't confirm whether the report was created. Review the saved list before trying again.</p>
          <ActionButton
            type="button"
            disabled={isRefreshing || loadState.kind !== 'ready'}
            onClick={() => { setGenerationState({ kind: 'idle' }); }}
          >
            I checked; allow retry
          </ActionButton>
        </div>
      )}

      <div className="reports-list" aria-busy={isReportsBusy || undefined}>
        {reports === null && loadState.kind === 'failed' ? (
          <div className="error-banner reports-load-error" role="alert">
            Couldn't load reports
            <br />
            <span className="text-dim-xs">{loadState.message}</span>
          </div>
        ) : reports === null ? (
          <LoadingSkeleton variant="card" count={2} />
        ) : (
          <>
        {loadState.kind === 'failed' && (
          <div className="error-banner reports-load-error" role="status">
            Couldn't refresh reports. Showing the last saved list. <span className="text-dim-xs">{loadState.message}</span>
          </div>
        )}
        {reports.length === 0 ? (
          <div className="text-center text-muted p-lg text-lg">
            No reports available
          </div>
        ) : (
          <>
            <p className="reports-count" role="status">{filteredReports.length} of {reports.length} saved {reports.length === 1 ? 'report' : 'reports'}</p>
            <SearchInput id="report-search" data-testid="reports-search-input" className="report-search" label="Search reports" value={search} onValueChange={setSearch} placeholder="Find a report" />
            {filteredReports.length === 0 ? <div className="text-center text-muted p-lg" role="status">No reports match “{search.trim()}”. <ActionButton type="button" onClick={() => { setSearch(''); }}>Clear search</ActionButton></div> : filteredReports.map(report => (
            <article key={report.reportId} className="report-item">
              <div className="report-item__header">
                <div>
                  <h3 className="section-heading report-item__title">
                    {report.reportType === 'daily' ? 'Daily report' : 'Weekly report'}
                  </h3>
                  <ReportDate timestamp={report.generatedAt} />
                </div>
              </div>

              <ReportSummary report={report} />

              {report.recommendations.length > 0 && (
                <div className="recommendations">
                  <h5 className="text-accent text-sm report-recommendations-heading">
                    Key Recommendations:
                  </h5>
                  <ul className="text-sm report-recommendations-list">
                    {report.recommendations.slice(0, 2).map((rec, index) => (
                      <li key={index} className="mb-sm">
                        <ReportInline text={rec} />
                      </li>
                    ))}
                  </ul>
                </div>
              )}
              <ActionButton type="button" className="report-view-details" onClick={event => { void openReport(report.reportId, event.currentTarget); }} aria-label={`View details for ${report.reportType} report from ${report.dateRangeDisplay || 'unknown date'}`}>
                View report details
              </ActionButton>
            </article>
            ))}
          </>
        )}
          </>
        )}
      </div>
      {detail.kind !== 'closed' && <section className="report-detail-inline" role="region" aria-labelledby="report-detail-title">
          <div className="flex-row-between mb-md">
            <h3 id="report-detail-title" ref={detailHeadingRef} tabIndex={-1} className="section-heading">{detail.kind === 'ready' ? `${detail.report.reportType} report details` : 'Report details'}</h3>
            <ActionButton type="button"  onClick={() => {
              detailRequestRef.current += 1;
              detailControllerRef.current?.abort();
              setDetail({ kind: 'closed' });
              requestAnimationFrame(() => {
                if (detailTriggerRef.current?.isConnected) detailTriggerRef.current.focus();
                else document.getElementById('report-search')?.focus();
              });
            }}>Close report</ActionButton>
          </div>
          {detail.kind === 'loading' ? <p role="status">Loading the saved report…</p> : detail.kind === 'failed' ? <div role="alert" className="error-banner"><p>Report details could not be loaded: {detail.message}</p><ActionButton type="button"  onClick={() => { void openReport(detail.reportId); }}>Retry details</ActionButton></div> : <ReportDetail report={detail.report} />}
      </section>}
    </SurfaceCard>
  );
};

function ReportDate({ timestamp }: { timestamp: EnhancedSystemReport['generatedAt'] }) {
  if (!timestamp) return <span className="report-item__date">Date unavailable</span>;
  const date = timestampDate(timestamp);
  return <time className="report-item__date" dateTime={date.toISOString()} title={date.toLocaleString()}>
    {date.toLocaleDateString(undefined, { month: 'short', day: 'numeric' })}
  </time>;
}

function ReportDetail({ report }: { report: EnhancedSystemReport }) {
  return <div className="report-detail-content">
    {(report.warnings?.length ?? 0) > 0 && <section className="error-banner" role="note" aria-label="Report limitations">
      <h4 className="section-heading">Coverage and limitations</h4>
      <ul>{report.warnings?.map((warning, index) => <li key={`${index}-${warning}`}>{warning}</li>)}</ul>
    </section>}
    <dl className="detail-grid detail-grid-md">
      <div><dt>Report identity</dt><dd><code>{report.reportId}</code></dd></div>
      <div><dt>Generated</dt><dd>{report.generatedAt ? timestampDate(report.generatedAt).toLocaleString() : 'Time not reported'}</dd></div>
      <div><dt>Coverage</dt><dd>{report.dateRangeDisplay || report.actualDuration || 'Range not reported'}</dd></div>
      <div><dt>Health</dt><dd>{report.executiveSummary?.overallHealth || 'Not reported'}</dd></div>
      <div><dt>Alerts in period</dt><dd>{report.alertsCount}</dd></div>
      <div><dt>Active alert conditions now</dt><dd>{report.activeAlertsCount}</dd></div>
      <div><dt>Recommendations</dt><dd>{report.recommendations.length}</dd></div>
      <div><dt>Investigations</dt><dd>{report.investigationsCount}</dd></div>
      <div><dt>Metrics analyzed</dt><dd>{report.metricsCount}</dd></div>
    </dl>
    {report.performance && <section><h4 className="section-heading">Performance summary</h4><p className="text-muted">{report.performance.timeRange || report.actualDuration || 'Report period'}</p><div className="detail-grid detail-grid-md">
      {report.performance.cpu && <MetricStatsSummary label="CPU" stats={report.performance.cpu} />}
      {report.performance.memory && <MetricStatsSummary label="Memory" stats={report.performance.memory} />}
    </div></section>}
    {(report.signalCoverage.length > 0 || report.alerts.length > 0) && <details className="report-evidence-disclosure">
      <summary>{evidenceSummary(report.signalCoverage.length, report.alerts.length)}</summary>
      <div className="report-evidence-disclosure__content">
    {report.signalCoverage.length > 0 && <section><h4 className="section-heading">Signal coverage and sources</h4><ul className="report-evidence-list">
      {report.signalCoverage.map((signal, index) => <li key={`${signal.signal}-${index}`} className="report-evidence-item">
        {!signalCoverageValid(signal) ? <><strong>{signal.signal || 'Signal'}</strong><p role="note">Coverage evidence unavailable · stored counts, states, or observation span are inconsistent</p></> : <>
        <strong>{signal.signal}</strong> · {signal.measuredSamples}/{signal.totalSamples} {signal.units} samples measured
        <span className="text-muted"> · {signal.unavailableSamples} unavailable · {signal.invalidMeasuredSamples} invalid</span>
        <div className="text-sm">Sources: {signal.sources.length ? signal.sources.join(', ') : 'No measured source'}</div>
        <div className="text-sm">States: {Object.entries(signal.stateCounts).map(([state, count]) => `${state} ${count}`).join(' · ') || 'No samples'}</div>
        <div className="text-muted text-sm">Observed: {signal.firstObservedAt ? timestampDate(signal.firstObservedAt).toLocaleString() : 'no valid observation time'}{signal.lastObservedAt && signal.lastObservedAt !== signal.firstObservedAt ? ` – ${timestampDate(signal.lastObservedAt).toLocaleString()}` : ''}{signal.timestampFallbackSamples ? ` · ${signal.timestampFallbackSamples} cycle-time fallback(s)` : ''}</div>
        </>}
      </li>)}
    </ul></section>}
    {report.alerts.length > 0 && <section><h4 className="section-heading">Alerts in this window</h4><ul className="report-evidence-list">
      {report.alerts.map(alert => {
        const signals = parsePressureSignalEvidence(alert.detailsJson);
        return <li key={alert.id} className="report-evidence-item">
        <strong>{alert.severity.toUpperCase()}</strong> · {alert.metricName || 'System condition'} · {alert.timestamp ? timestampDate(alert.timestamp).toLocaleString() : 'Alert time unavailable'}
        <p>{alert.message}</p>
        {alertObservationValid(alert) ? <div className="text-sm">Observed {alert.metricValue} {alert.observationUnits} · {alert.observationSource} · sample {timestampDate(alert.observationAt).toLocaleString()}{alert.observationCycleId ? ` · cycle ${alert.observationCycleId}` : ''}</div> : <p className="text-muted text-sm" role="status">Observation unavailable · value, source, unit, or sample time is missing or invalid</p>}
        {signals.length > 0 && <details className="mt-2"><summary className="text-sm cursor-pointer">Underlying signals ({signals.length})</summary><ul className="report-evidence-list mt-2">
          {signals.map(signal => <li key={signal.name} className="report-evidence-item">
            <strong>{signal.name.replaceAll('_', ' ')}</strong> · {signal.status}
            {signal.value !== undefined && ` · ${signal.value}${signal.units ? ` ${signal.units}` : ''}`}
            {signal.provenance && <div className="text-sm">Source: {signal.provenance}</div>}
            {signal.observedAt && <div className="text-sm">Sample: {signal.observedAt}</div>}
            {signal.reason && <div className="text-sm">Reason: {signal.reason}</div>}
          </li>)}
        </ul></details>}
        <div className="text-muted text-sm">{alert.resolvedAt ? `Resolved ${timestampDate(alert.resolvedAt).toLocaleString()}` : 'Still active'}{alert.ackedAt ? ` · acknowledged ${timestampDate(alert.ackedAt).toLocaleString()}` : ''}</div>
        </li>;
      })}
    </ul></section>}
      </div>
    </details>}
    {report.executiveSummary?.keyFindings?.length ? <section><h4 className="section-heading">Key findings</h4><ul>{report.executiveSummary.keyFindings.map((finding, index) => <li key={`${index}-${finding}`}><ReportInline text={finding} /></li>)}</ul></section> : null}
    {report.highlights.length > 0 && <section><h4 className="section-heading">Highlights</h4><ul>{report.highlights.map((item, index) => <li key={`${index}-${item}`}><ReportInline text={item} /></li>)}</ul></section>}
    {report.trends.length > 0 && <section><h4 className="section-heading">Metric trends</h4><ul>{report.trends.map((trend, index) => <li key={`${index}-${trend.name}`}>
      {trendEvidenceValid(trend) ? <><strong>{trend.name}</strong>: {trend.direction}, {trend.changePercent.toFixed(1)}% change ({trend.change.toFixed(1)})</> : <span role="status">{trend.name || 'Metric'} trend unavailable · stored direction or change is invalid</span>}
    </li>)}</ul></section>}
    {report.recommendations.length > 0 && <section><h4 className="section-heading">Recommendations</h4><ul>{report.recommendations.map((item, index) => <li key={`${index}-${item}`}><ReportInline text={item} /></li>)}</ul></section>}
    <p className="text-muted text-sm">Read-only saved report. Opening details does not generate or replay a report.</p>
  </div>;
}

function ReportSummary({ report }: { report: EnhancedSystemReport }) {
  const rows = [
    { label: 'Avg CPU Usage:', value: formatReportAverage(report.performance?.cpu), className: 'text-bright' },
    { label: 'Avg Memory Usage:', value: formatReportAverage(report.performance?.memory), className: 'text-bright' },
    { label: 'Alerts in period:', value: report.alertsCount, className: 'report-alert-count', hasAlerts: report.alertsCount > 0 },
    { label: 'Overall Health:', value: report.executiveSummary?.overallHealth || 'Unknown', className: 'text-success' },
  ];
  return <div className="report-summary detail-grid detail-grid-md">
    {rows.map(({ label, value, className, hasAlerts }) => <div className="summary-stat" key={label}>
      <span className="summary-stat-label">{label}</span>
      <span className={`summary-stat-value ${className}`} data-has-alerts={hasAlerts}>{value}</span>
    </div>)}
  </div>;
}

function evidenceSummary(signalCount: number, alertCount: number): string {
  const signals = `${String(signalCount)} signal${signalCount === 1 ? '' : 's'}`;
  const alerts = `${String(alertCount)} alert${alertCount === 1 ? '' : 's'}`;
  return `Evidence · ${signals} · ${alerts}`;
}

type PressureSignalEvidence = { name: string; status: string; value?: number; reason?: string; provenance?: string; units?: string; observedAt?: string };

function parsePressureSignalEvidence(detailsJson?: string): PressureSignalEvidence[] {
  if (!detailsJson) return [];
  try {
    const details: unknown = JSON.parse(detailsJson);
    if (!isRecord(details) || !isRecord(details.signal_evidence)) return [];
    return Object.entries(details.signal_evidence).flatMap(([name, raw]) => {
      if (!isRecord(raw) || typeof raw.status !== 'string') return [];
      return [{
        name,
        status: raw.status,
        ...(typeof raw.value === 'number' && Number.isFinite(raw.value) ? { value: raw.value } : {}),
        ...(typeof raw.reason === 'string' && raw.reason ? { reason: raw.reason } : {}),
        ...(typeof raw.provenance === 'string' && raw.provenance ? { provenance: raw.provenance } : {}),
        ...(typeof raw.units === 'string' && raw.units ? { units: raw.units } : {}),
        ...(typeof raw.observed_at === 'string' && raw.observed_at ? { observedAt: raw.observed_at } : {}),
      }];
    });
  } catch {
    return [];
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function MetricStatsSummary({ label, stats }: { label: string; stats: NonNullable<EnhancedSystemReport['performance']>['cpu'] }) {
  if (!stats) return null;
  if (!metricStatsValid(stats)) return <SurfaceCard className="report-metric-stats">
    <h5 className="section-heading">{label}</h5>
    <p role="status">Unavailable · {stats.samples} of {stats.expectedSamples} valid observations</p>
  </SurfaceCard>;
  return <SurfaceCard className="report-metric-stats">
    <h5 className="section-heading">{label}</h5>
    <p className="text-muted">{stats.status === 'partial' ? `Partial · ${stats.samples} of ${stats.expectedSamples} observations measured` : `${stats.samples} observations measured`}</p>
    <div className="report-metric-stats__values">
      <StatCard label="Average" value={stats.average.toFixed(1)} unit="%" />
      <StatCard label="Minimum" value={stats.min.toFixed(1)} unit="%" />
      <StatCard label="Maximum" value={stats.max.toFixed(1)} unit="%" />
      <Stat label="Standard deviation" value={`${stats.stdDev.toFixed(1)} percentage points`} />
      <Stat label="Peak" value={`${stats.peakValue.toFixed(1)}%`} caption={stats.peakTime ? timestampDate(stats.peakTime).toLocaleString() : undefined} />
    </div>
  </SurfaceCard>;
}

function formatReportAverage(stats: NonNullable<EnhancedSystemReport['performance']>['cpu']): string {
  if (!stats || !metricStatsValid(stats)) return 'Unavailable';
  const fraction = stats.status === 'partial' ? ` · ${stats.samples}/${stats.expectedSamples} samples` : '';
  return `${stats.average.toFixed(1)}%${fraction}`;
}

function metricStatsValid(stats: NonNullable<EnhancedSystemReport['performance']>['cpu']): boolean {
  if (!stats || (stats.status !== 'measured' && stats.status !== 'partial')) return false;
  if (!Number.isInteger(stats.samples) || !Number.isInteger(stats.expectedSamples) || stats.samples <= 0 || stats.expectedSamples <= 0 || stats.samples > stats.expectedSamples) return false;
  if (stats.status === 'measured' && stats.samples !== stats.expectedSamples) return false;
  if (stats.status === 'partial' && stats.samples >= stats.expectedSamples) return false;
  const values = [stats.average, stats.min, stats.max, stats.stdDev, stats.peakValue];
  if (values.some(value => !Number.isFinite(value)) || stats.stdDev < 0) return false;
  if (values.some(value => value < 0 || value > 100)) return false;
  return stats.min <= stats.average && stats.average <= stats.max && stats.peakValue === stats.max;
}

function signalCoverageValid(signal: EnhancedSystemReport['signalCoverage'][number]): boolean {
  const counts = [signal.totalSamples, signal.measuredSamples, signal.unavailableSamples, signal.invalidMeasuredSamples, signal.timestampFallbackSamples];
  if (!signal.signal || !signal.units || counts.some(value => !Number.isInteger(value) || value < 0)) return false;
  if (signal.measuredSamples + signal.unavailableSamples !== signal.totalSamples
    || signal.invalidMeasuredSamples > signal.unavailableSamples
    || signal.timestampFallbackSamples > signal.measuredSamples
    || !isRecord(signal.stateCounts)) return false;
  const stateEntries = Object.entries(signal.stateCounts);
  if (stateEntries.some(([state, count]) => !state || !Number.isInteger(count) || count < 0)
    || stateEntries.reduce((sum, [, count]) => sum + count, 0) !== signal.totalSamples
    || (signal.stateCounts.measured ?? 0) !== signal.measuredSamples
    || (signal.stateCounts.invalid_measured ?? 0) !== signal.invalidMeasuredSamples) return false;
  if (!Array.isArray(signal.sources) || signal.sources.some(source => typeof source !== 'string' || !source.trim())) return false;
  if (signal.measuredSamples === 0) return !signal.firstObservedAt && !signal.lastObservedAt && signal.sources.length === 0;
  if (!signal.firstObservedAt || !signal.lastObservedAt) return false;
  const first = timestampDate(signal.firstObservedAt).getTime();
  const last = timestampDate(signal.lastObservedAt).getTime();
  return Number.isFinite(first) && Number.isFinite(last) && first <= last && signal.sources.length > 0;
}

type ReportAlertWithObservation = EnhancedSystemReport['alerts'][number] & {
  observationAt: NonNullable<EnhancedSystemReport['alerts'][number]['observationAt']>;
};

function alertObservationValid(alert: EnhancedSystemReport['alerts'][number]): alert is ReportAlertWithObservation {
  if (!Number.isFinite(alert.metricValue) || !alert.metricName || !alert.observationUnits?.trim() || !alert.observationSource?.trim() || !alert.observationAt) return false;
  return Number.isFinite(timestampDate(alert.observationAt).getTime());
}

function trendEvidenceValid(trend: EnhancedSystemReport['trends'][number]): boolean {
  return Boolean(trend.name?.trim())
    && ['increasing', 'decreasing', 'stable'].includes(trend.direction)
    && Number.isFinite(trend.change)
    && Number.isFinite(trend.changePercent);
}
