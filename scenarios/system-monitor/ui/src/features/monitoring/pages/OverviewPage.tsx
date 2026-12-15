import { MonitoringWelcome } from '../components/MonitoringWelcome';
import { ProcessSnapshot } from '../components/ProcessSnapshot';
import { ResourceFocus } from '../components/ResourceFocus';
import { AgentHandoff } from '../../agents/AgentHandoff';
import { lazy, Suspense, useEffect, type MouseEvent, type ReactNode } from 'react';
import { OverviewComposition } from '../components/OverviewComposition';
import { MetricsGrid } from '../../metrics/components/MetricsGrid';
import { OverviewTools } from '../../metrics/components/OverviewTools';
import { DeviceGraphPanel } from '../../metrics/components/DeviceGraphPanel';
import { AlertPanel } from '../../../shared/components/AlertPanel';
import { SystemMonitorErrorBoundary } from '../../../shared/components/SystemMonitorErrorBoundary';
import { RouteBoundary, RouteFailure } from '../../../shared/components/RouteBoundary';
import { AsyncProgress } from '../../../shared/components/AsyncProgress';
import { LocalOnlyPanels } from '../../machines/components/LocalOnlyPanels';
import { IncidentTimeline, type TimelineEntry } from '../components/IncidentTimeline';
import { OverviewAssessment } from '../components/OverviewAssessment';
import { Alert as RclAlert } from '@vrooli/react-component-library/Alert/1';
import { deviceGraphSummary } from '../deviceGraphPresentation';
import type {
  Alert, CardType, DeviceGraph, DetailedMetrics, InfrastructureMonitorData,
  Investigation, InvestigationAgentState, InvestigationScript, Machine,
  MetricHistory, MetricsResponse, PanelType,
} from '../../../types';
import type { AlertFeed } from '../serverAlerts';
import type { UnknownSpawnOutcome } from '../../investigations/model';
import type { DeferredWorkspaceState, WorkspaceId } from '../model/deferredWorkspace';

const InfrastructureMonitor = lazy(() => import('../components/InfrastructureMonitor').then(module => ({ default: module.InfrastructureMonitor })));
const InvestigationsSection = lazy(() => import('../../investigations/components/InvestigationsSection').then(module => ({ default: module.InvestigationsSection })));

interface OverviewReadings {
  metrics: MetricsResponse | null;
  deviceGraph: DeviceGraph | null;
  deviceGraphLoading: boolean;
  detailedMetrics: DetailedMetrics | null;
  infrastructureData: InfrastructureMonitorData | null;
  investigations: Investigation[];
  metricHistory: MetricHistory | null;
  historyLoading: boolean;
  loading: boolean;
  stale: boolean;
  processorActive?: boolean;
  processorStale: boolean;
  processorLoading: boolean;
  errors: {
    metrics?: string;
    history?: string;
    deviceGraph?: string;
    infrastructure?: string;
  };
}

export interface OverviewPageData {
  readings: OverviewReadings;
  alerts: { alerts: Alert[]; feed: AlertFeed };
  machine?: Machine;
  subject: { id: string; remote: boolean; noReadingsPossible: boolean; readingsFrozen: boolean };
  view: {
    paused: boolean;
    expandedInfrastructure: boolean;
    workspaceAnnouncement: string;
    deferredWorkspace: DeferredWorkspaceState;
    agents: InvestigationAgentState[];
    isSpawningAgent: boolean;
    spawnAgentError: string | null;
    unknownSpawnOutcome: UnknownSpawnOutcome | null;
    incidentNote: string | null;
  };
}

export interface OverviewPageActions {
  startMonitoring?: () => Promise<void>;
  refresh: () => Promise<void>;
  refreshDeviceGraph: () => Promise<void>;
  refreshInfrastructure: () => Promise<void>;
  refreshMetrics: () => Promise<void>;
  preloadMetricDetails: (card: CardType) => void;
  refreshAlerts?: () => Promise<void>;
  openDetail: (card: CardType, condition?: { alert: Alert; revalidated: boolean }) => void;
  toggleInfrastructure: (panel: PanelType) => void;
  openWorkspace: (id: WorkspaceId) => void;
  revealWorkspace: (id: WorkspaceId, event: MouseEvent<HTMLAnchorElement>) => void;
  openIncidentSource: (source: 'logs' | 'forensics', entry: TimelineEntry) => void;
  investigateIncident: (entry: TimelineEntry) => void;
  workspaceMounted: (id: string) => void;
  workspaceFailed: (id: WorkspaceId) => void;
  openScriptEditor: (script?: InvestigationScript, content?: string, mode?: 'create' | 'edit' | 'view') => void;
  spawnAgent: (request: { autoFix: boolean; note?: string }) => Promise<InvestigationAgentState | undefined>;
  refreshSpawnStatus: () => Promise<void>;
  retryUnknownSpawn: () => Promise<InvestigationAgentState | undefined>;
}

interface OverviewPageProps {
  data: OverviewPageData;
  actions: OverviewPageActions;
}

function WorkspaceMounted({ id, onMounted }: { id: string; onMounted: (id: string) => void }) {
  useEffect(() => { onMounted(id); }, [id, onMounted]);
  return null;
}

function DeferredWorkspaceSection({
  id, label, message, state, actions, children,
}: {
  id: WorkspaceId;
  label: string;
  message: string;
  state: DeferredWorkspaceState;
  actions: OverviewPageActions;
  children: ReactNode;
}) {
  const failed = state.kind === 'failed' && state.id === id;
  const retry = () => { actions.openWorkspace(id); };
  const failure = <RouteFailure message={message} onRetry={retry} />;
  return (
    <section id={id} className="overview-deferred-workspace mb-lg" tabIndex={-1} aria-label={label}>
      {failed ? failure : (
        <SystemMonitorErrorBoundary key={id} onError={() => { actions.workspaceFailed(id); }} fallback={failure}>
          <Suspense fallback={<div className="async-content-region async-content-region--compact"><AsyncProgress label={`Loading ${label.toLowerCase()}`} /></div>}>
            {children}
            <WorkspaceMounted id={id} onMounted={actions.workspaceMounted} />
          </Suspense>
        </SystemMonitorErrorBoundary>
      )}
    </section>
  );
}

/** Owns all Overview presentation. App supplies current evidence and navigation actions. */
export function OverviewPage({ data, actions }: OverviewPageProps) {
  const { readings, alerts, machine, subject, view } = data;
  const {
    metrics, deviceGraph, deviceGraphLoading, detailedMetrics, infrastructureData, investigations,
    metricHistory, historyLoading, loading, stale: isStale,
    processorActive, processorStale, processorLoading, errors,
  } = readings;
  const { id, remote, noReadingsPossible, readingsFrozen } = subject;
  const { paused, expandedInfrastructure,
    workspaceAnnouncement, deferredWorkspace, agents, isSpawningAgent,
    spawnAgentError, unknownSpawnOutcome, incidentNote } = view;
  const activeWorkspace = !id && deferredWorkspace.kind !== 'closed' ? deferredWorkspace : null;
  const serverAlerts = alerts.alerts;
  const nowMs = Date.now();
  // Keep the attention region only when it carries an incident or a recovery action.
  const showAlertPanel = !remote && (
    serverAlerts.some(alert => !alert.resolved)
    || alerts.feed.ruleIssues.length > 0
    || alerts.feed.status === 'error'
  );
  // An empty, inactive local monitor has no values to plot. Preserve the
  // dashboard on pause, on errors and for links to diagnostic workspaces.
  if (actions.startMonitoring && !id && !remote && !paused && !activeWorkspace && !showAlertPanel
    && processorActive === false && !processorStale && !isStale && !errors.metrics && !errors.history && !errors.deviceGraph && !errors.infrastructure
    && ![metrics?.cpu, metrics?.memory, metrics?.gpu, metrics?.disk, metrics?.networkBandwidthIn].some(value => value?.state?.case === 'measured')
    && ![metricHistory?.cpu, metricHistory?.memory, metricHistory?.gpu, metricHistory?.diskUsage, metricHistory?.networkBandwidthIn].some(series => series?.length)) {
    return <MonitoringWelcome start={actions.startMonitoring} checking={processorLoading} />;
  }
  const infrastructureState = errors.infrastructure
    ? infrastructureData
      ? { kind: 'stale' as const, data: infrastructureData, message: errors.infrastructure }
      : { kind: 'unavailable' as const, message: errors.infrastructure }
    : infrastructureData
      ? { kind: 'current' as const, data: infrastructureData }
      : { kind: 'loading' as const };

  return (
    <>
      <OverviewAssessment
          key={id || 'local'}
          help={!remote && !id ? <AgentHandoff readings={paused || isStale || errors.metrics || processorActive === false ? null : metrics} /> : undefined}
          metrics={metrics}
          metricsError={errors.metrics}
          alerts={serverAlerts}
          feed={alerts.feed}
          processorActive={processorActive}
          processorStatusStale={processorStale}
          processorStatusLoading={processorLoading}
          currentReadingsLoading={loading}
          currentReadingsStale={isStale}
          remoteSubject={remote}
          viewPaused={paused}
          onRefresh={actions.refreshMetrics}
          nowMs={nowMs}
      >
        {!remote && !noReadingsPossible && (
          <ResourceFocus key={id || 'local'} onOpenDetail={actions.openDetail} alerts={serverAlerts} feed={alerts.feed} metrics={metrics} history={metricHistory} frozen={readingsFrozen || paused || isStale}
            loading={historyLoading} failed={Boolean(errors.history)} />
        )}
        <div className="overview-evidence">
          {!remote && !noReadingsPossible && detailedMetrics && (
            <ProcessSnapshot key={id || 'local'} data={detailedMetrics} frozen={readingsFrozen || paused || isStale} />
          )}
          {showAlertPanel ? (
            <div className="overview-assessment__alerts">
              <AlertPanel
                alerts={serverAlerts}
                feed={alerts.feed}
                onInspect={(card, alert, revalidated) => { actions.openDetail(card, { alert, revalidated }); }}
                onRefresh={alerts.feed.status === 'error' && !paused && actions.refreshAlerts ? () => { void actions.refreshAlerts?.(); } : undefined}
                viewPaused={paused}
                nowMs={nowMs}
                onInspectOther={() => { actions.openWorkspace('investigations-workspace'); }}
              />
            </div>
          ) : null}
        </div>
      </OverviewAssessment>

      <OverviewComposition
        readingsFrozen={readingsFrozen}
        signals={!noReadingsPossible ? (
          <>
            {!remote && metricHistory && ((metricHistory.missingTimestampCount ?? 0) + (metricHistory.invalidTimestampCount ?? 0)) > 0 && (
              <RclAlert
                tone="warning"
                title="Data quality"
                descriptionAs="div"
                description={(
                  <details>
                    <summary>{(metricHistory.missingTimestampCount ?? 0) + (metricHistory.invalidTimestampCount ?? 0)} samples omitted</summary>
                    <p>{metricHistory.missingTimestampCount ?? 0} lacked timestamps; {metricHistory.invalidTimestampCount ?? 0} had invalid or future timestamps. Omitted samples are excluded from trends.</p>
                  </details>
                )}
              />
            )}
            <RouteBoundary message="Metrics failed to render.">
              <MetricsGrid
                key={id || 'local'}
                metrics={metrics}
                detailedMetrics={detailedMetrics}
                currentReadingsLoading={loading}
                diagnosticSearch={window.location.search}
                diskReadingLoading={
                  !remote && !infrastructureData && !errors.infrastructure
                  && (loading || Boolean(metrics))
                }
                storageIO={infrastructureData?.storageIo}
                infrastructureUnavailable={Boolean(errors.infrastructure)}
                onOpenDetail={actions.openDetail}
                onPrepareDetails={actions.preloadMetricDetails}
                remoteSubject={remote}
              />
            </RouteBoundary>
          </>
        ) : null}
        workspaces={!noReadingsPossible ? (
          <OverviewTools
            announcement={workspaceAnnouncement}
            showRoutes={!remote}
            deviceGraph={<div className={readingsFrozen ? 'evidence-stale' : undefined}><RouteBoundary message="Device graph failed to render."><DeviceGraphPanel graph={deviceGraph} error={errors.deviceGraph} loading={deviceGraphLoading} onRetry={actions.refreshDeviceGraph} /></RouteBoundary></div>}
            deviceGraphStatus={deviceGraphSummary(deviceGraph, errors.deviceGraph)}
            onInfrastructureClick={event => { actions.revealWorkspace('infrastructure-workspace', event); }}
            onInvestigationsClick={event => { actions.revealWorkspace('investigations-workspace', event); }}
          />
        ) : null}
        chronology={!remote ? (
          <IncidentTimeline
            history={metricHistory}
            historyLoading={historyLoading}
            historyError={errors.history}
            onRetryHistory={actions.refresh}
            investigations={investigations}
            onOpenSource={actions.openIncidentSource}
            onInvestigate={actions.investigateIncident}
          />
        ) : null}
        localOnly={remote && !noReadingsPossible ? (
          <LocalOnlyPanels machineName={machine?.name ?? 'this machine'} />
        ) : null}
      />

      {activeWorkspace?.id === 'infrastructure-workspace' && (
        <DeferredWorkspaceSection id="infrastructure-workspace" label="Infrastructure workspace" message="Infrastructure monitor failed to load." state={activeWorkspace} actions={actions}>
          <InfrastructureMonitor
            state={infrastructureState}
            isExpanded={expandedInfrastructure}
            onToggle={() => { actions.toggleInfrastructure('infrastructure'); }}
            onRetry={actions.refreshInfrastructure}
            systemHealth={detailedMetrics?.systemDetails}
          />
        </DeferredWorkspaceSection>
      )}
      {activeWorkspace?.id === 'investigations-workspace' && (
        <DeferredWorkspaceSection id="investigations-workspace" label="Investigations workspace" message="Investigations section failed to load." state={activeWorkspace} actions={actions}>
          <InvestigationsSection
            investigations={investigations}
            onOpenScriptEditor={actions.openScriptEditor}
            onSpawnAgent={actions.spawnAgent}
            agents={agents}
            isSpawningAgent={isSpawningAgent}
            spawnAgentError={spawnAgentError}
            incidentNote={incidentNote}
            unknownSpawnOutcome={unknownSpawnOutcome}
            onRefreshSpawnStatus={() => { void actions.refreshSpawnStatus(); }}
            onRetryUnknownSpawn={() => { void actions.retryUnknownSpawn(); }}
          />
        </DeferredWorkspaceSection>
      )}
    </>
  );
}
