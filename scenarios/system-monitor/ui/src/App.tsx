// DOC: docs/concepts/ARCHITECTURE.md#ui
import { lazy, startTransition, Suspense, useEffect, useMemo, useRef, useState } from 'react';
import type { MouseEvent as ReactMouseEvent, ReactNode } from 'react';
import { BrowserRouter, Routes, Route, Navigate, useLocation, useNavigate } from 'react-router-dom';
import { getProxyInfo } from '@vrooli/api-base/client/detect';
import { Spinner } from '@vrooli/react-component-library/Spinner/1';
import { VegaShell } from './shared/components/VegaShell';
import { readingBinding } from './features/machines/presence';
import { resetRemoteSubject, setRemoteSubject } from './shared/api/remoteSubject';
import { RemoteReadOnlyContext } from './features/machines/subjectContext';
import { useMachineSelection } from './features/machines/useMachineSelection';
import { Header } from './shared/components/Header';
import type { WorkspaceId } from './features/monitoring/model/deferredWorkspace';
import { useDeferredWorkspace } from './features/monitoring/hooks/useDeferredWorkspace';
import { readMetricNavigationState, wantsPacketHistory } from './features/metrics/navigationState';
import { MetricNavigationContext } from './features/metrics/components/MetricNavigationContext';
import { SystemMonitorErrorBoundary } from './shared/components/SystemMonitorErrorBoundary';
import { RouteBoundary, RouteContentBoundary } from './shared/components/RouteBoundary';
import { ToastManagerProvider } from '@vrooli/react-component-library/ToastManager/1';
import { Toast } from '@vrooli/react-component-library/Toast/1';
import { ConnectionStatusBanner } from './shared/components/ConnectionStatusBanner';
import { ThemeProvider } from './shared/theme/ThemeProvider';
import { useSystemMonitor } from './features/monitoring/hooks/useSystemMonitor';
import { useServerAlerts } from './features/monitoring/hooks/useServerAlerts';
import { useInvestigationAgents } from './features/investigations/hooks/useInvestigationAgents';
import { useScriptExecution } from './features/investigations/hooks/useScriptExecution';
import type { TimelineEntry } from './features/monitoring/components/IncidentTimeline';
import { incidentLogsSearch } from './features/monitoring/incidentSources';
import { TimeRangeProvider, useTimeRange } from './shared/time/TimeRangeContext';
import { MachineIdentityStrip } from './features/machines/components/MachineIdentityStrip';
import type { PanelRequest } from '@vrooli/compute-ui';
import { fetchMachineConnect, fetchScenarioLink, grantMachineMonitorAccess } from './features/machines/api';
import type { Alert, CardType, PanelType } from './types';
import './styles/tokens.css';
import './styles/base.css';
import './styles/app-composition.css';
import './shared/components/Modal.css';
import { ActionButton } from './shared/components/ActionButton';
import { revealWorkspace } from './shared/dom/revealWorkspace';
import { appShellScrollTop, setAppShellScrollTop } from './shared/dom/appShellScroll';
import { LOADING_INDICATOR_DELAY_MS } from './shared/asyncPresentation';
import { usePendingIndicator } from './shared/hooks/usePendingIndicator';
import { gate } from './shared/signIn/gate';
import { SignInNotice } from './shared/signIn/SignInNotice';
import { useSignIn, useSignedInElsewhere } from './shared/signIn/useSignIn';


// ── Lazy-loaded, off-initial-paint subtrees ─────────────────────────────────
//
// Two groups:
//
//  1. Route and modal subtrees, including Overview. React.lazy keeps the route
//     graph out of the shell entry so navigation can paint first; the shared
//     Suspense boundary owns the brief route handoff.
//
//  2. Below-the-fold dashboard sections (InfrastructureMonitor,
//     InvestigationsSection, ReportsPanel) and the hidden Terminal overlay.
//     Those panels mount only when opened or revealed and use a lightweight
//     fallback while their code loads.
const loadReportsPanel = () => import('./features/reports/components/ReportsPanel').then(m => ({ default: m.ReportsPanel }));
const loadOverviewPage = () => import('./features/monitoring/pages/OverviewPage').then(m => ({ default: m.OverviewPage }));
const loadMetricDetailRoutes = () => import('./features/metrics/pages/MetricDetailRoutes');
const loadInvestigationScriptsPage = () => import('./features/investigations/pages/InvestigationScriptsPage').then(m => ({ default: m.InvestigationScriptsPage }));
const loadForensicsPage = () => import('./features/forensics/pages/ForensicsPage').then(m => ({ default: m.ForensicsPage }));
const loadLogsPage = () => import('./features/logs/pages/LogsPage').then(m => ({ default: m.LogsPage }));
const loadCapacityPage = () => import('./features/capacity/pages/CapacityPage');
const loadPlanPage = () => import('./features/plan/PlanPage').then(m => ({ default: m.PlanPage }));
// The shared computer and task panels, with everything they need to ask and rent.
const loadComputeRoot = () => import('./features/plan/ComputeRoot').then(m => ({ default: m.ComputeRoot }));
const loadIncidentsPage = () => import('./features/monitoring/pages/IncidentsPage').then(m => ({ default: m.IncidentsPage }));
const IncidentsPage = lazy(loadIncidentsPage);
const WorkloadsPage = lazy(() => loadCapacityPage().then(m => ({ default: m.WorkloadsPage })));
const HistoryPage = lazy(() => loadCapacityPage().then(m => ({ default: m.HistoryPage })));
const ReportsPanel = lazy(loadReportsPanel);
const OverviewPage = lazy(loadOverviewPage);
const MetricDetailRoutes = lazy(() => loadMetricDetailRoutes().then(module => ({ default: module.MetricDetailRoutes })));
const Terminal = lazy(() => import('./shared/components/Terminal').then(m => ({ default: m.Terminal })));
const InvestigationScriptsPage = lazy(loadInvestigationScriptsPage);
const ForensicsPage = lazy(loadForensicsPage);
const LogsPage = lazy(loadLogsPage);
const FleetPage = lazy(() => import('./features/machines/FleetPage'));
const PlanPage = lazy(loadPlanPage);
const ComputeRoot = lazy(loadComputeRoot);
const ModalsContainer = lazy(() => import('./features/investigations/modals/ModalsContainer').then(m => ({ default: m.ModalsContainer })));
const SystemSettingsModal = lazy(() => import('./features/settings/components/SystemSettingsModal').then(m => ({ default: m.SystemSettingsModal })));

const navigationChunks: Record<string, () => Promise<unknown>> = {
  dashboard: loadOverviewPage,
  metrics: loadMetricDetailRoutes,
  forensics: loadForensicsPage,
  logs: loadLogsPage,
  plan: () => Promise.all([loadComputeRoot(), loadPlanPage()]),
  history: loadCapacityPage,
  workloads: loadCapacityPage,
  incidents: loadIncidentsPage,
  scripts: loadInvestigationScriptsPage,
  reports: loadReportsPanel,
};

function preloadNavigation(id: string) {
  const load = navigationChunks[id];
  if (load) void load().catch(() => undefined);
}

function preloadMetricDetail(type: CardType) {
  void loadMetricDetailRoutes()
    .then<unknown>(module => module.preloadMetricDetail(type))
    .catch(() => undefined);
}

function toggleSetMember<T>(items: ReadonlySet<T>, item: T): Set<T> {
  const next = new Set(items);
  if (next.has(item)) next.delete(item);
  else next.add(item);
  return next;
}

export function LazyActionFallback({ label }: { label: string }) {
  const showIndicator = usePendingIndicator(true, LOADING_INDICATOR_DELAY_MS);
  return (
    <>
      {showIndicator ? <span className="rcl-visually-hidden" role="status" aria-live="polite">Opening {label}…</span> : null}
      {showIndicator ? (
        <div className="lazy-action-fallback" aria-hidden="true">
          <Spinner className="lazy-action-fallback__spinner" role="presentation" />
          <span>Opening {label}…</span>
        </div>
      ) : null}
    </>
  );
}

/**
 * Compute BrowserRouter basename from proxy context.
 *
 * When served through app-monitor at /apps/<name>/proxy/,
 * React Router needs the proxy path as basename so that
 * navigate("/page") resolves to /apps/<name>/proxy/page
 * instead of /page.
 *
 * Returns "" outside proxy context (localhost, tunnel).
 */
function getRouterBasename(): string {
  const proxyInfo = getProxyInfo();
  const proxyPath = proxyInfo?.primary.path ?? proxyInfo?.basePath;
  if (proxyPath) {
    return proxyPath.replace(/\/+$/, '');
  }
  return '';
}

function controlName(control: HTMLElement): string | undefined {
  return control.getAttribute('aria-label')?.trim()
    || control.getAttribute('title')?.trim()
    || control.textContent?.trim()
    || undefined;
}

function AppContent() {
  const navigate = useNavigate();
  const location = useLocation();
  const navigationState = readMetricNavigationState(location.state);
  const inspectionReturn = useRef<{ path: string; subject: string; scrollY: number; focusName?: string; focusAlertId?: string } | null>(null);
  const [incidentInvestigationNote, setIncidentInvestigationNote] = useState<string | null>(null);
  const [expandedPanels, setExpandedPanels] = useState<Set<PanelType>>(() => new Set());
  const [terminalVisible, setTerminalVisible] = useState(false);

  const [systemSettingsModalOpen, setSystemSettingsModalOpen] = useState(false);
  const [computeManagerURL, setComputeManagerURL] = useState('');
  // Asked for on one page and shown there. Leaving the page drops it.
  const [ask, setAsk] = useState<{ id: number; path: string; panel: PanelRequest }>();
  const [pendingJoinCount, setPendingJoinCount] = useState(0);
  const [pendingJoinCheck, setPendingJoinCheck] = useState(0);
  // The machine lives in the URL, not in component state. It is the subject of
  // everything on screen, so it has to survive a reload, be reachable by Back,
  // and be shareable: "look at what minimouse is doing" should be a link.
  const {
    selectedMachineID, selectedMachine, machines, discovery: machineDiscovery,
    retryDiscovery, selectMachine: setSelectedMachineID,
  } = useMachineSelection();
  useEffect(() => {
    let controller: AbortController | null = null;
    const check = () => {
      if (document.visibilityState !== 'visible') return;
      controller?.abort();
      const current = new AbortController();
      controller = current;
      void fetchMachineConnect(current.signal)
        .then(state => { if (!current.signal.aborted) setPendingJoinCount(state.pending_requests.length); })
        .catch(() => { if (!current.signal.aborted) setPendingJoinCount(0); });
    };
    check();
    const timer = window.setInterval(check, 30_000);
    document.addEventListener('visibilitychange', check);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', check);
      controller?.abort();
    };
  }, [pendingJoinCheck]);
  const refreshMachineData = () => {
    retryDiscovery();
    setPendingJoinCheck(value => value + 1);
  };
  const deferredWorkspace = useDeferredWorkspace(location.pathname, location.hash, selectedMachineID);
  const { state: deferredWorkspaceState, announcement: workspaceAnnouncement, open: openDeferredWorkspace,
    mounted: workspaceMounted, failed: workspaceFailed } = deferredWorkspace;
  const path = location.pathname;
  // The Plan page can show every computer at once. The other pages can't, so they stay on the last one looked at.
  const place = `${path === '/plan' ? 'plan' : 'other'}:${selectedMachineID}`;
  const [last, setLast] = useState({ place, machineID: selectedMachineID });
  if (last.place !== place) setLast({ place, machineID: path === '/plan' && !selectedMachineID ? last.machineID : selectedMachineID });
  const subjectSearch = last.machineID ? `?${new URLSearchParams({ machine: last.machineID }).toString()}` : '';
  useEffect(() => () => { resetRemoteSubject(); }, []);
  useEffect(() => {
    const context = inspectionReturn.current;
    const returning = context?.path === location.pathname && context.subject === selectedMachineID;
    if (!location.pathname.startsWith('/metrics/') || context?.subject !== selectedMachineID) inspectionReturn.current = null;
    if (!returning && location.pathname === '/') return;
    const frame = window.requestAnimationFrame(() => {
      setAppShellScrollTop(returning ? context.scrollY : 0);
      if (returning && (context.focusName || context.focusAlertId)) {
        const controls = Array.from(document.querySelectorAll<HTMLElement>('main button, main a'));
        const control = context.focusAlertId ? controls.find(item => item.dataset.alertId === context.focusAlertId) : controls.find(item => controlName(item) === context.focusName);
        control?.focus({ preventScroll: true });
      }
    });
    return () => { window.cancelAnimationFrame(frame); };
  }, [location.pathname, selectedMachineID]);
  useEffect(() => {
    const section = location.hash.slice(1);
    if (!section || !location.pathname.startsWith('/metrics/')) return;
    return revealWorkspace(
      () => Array.from(document.querySelectorAll<HTMLElement>('[data-detail-section]')).find(element => element.dataset.detailSection === section) ?? null,
      true,
    );
  }, [location.hash, location.pathname]);
  const { range, paused } = useTimeRange();
  const viewingRemote = Boolean(selectedMachineID);
  const linkedIds = useMemo(() => new Set(machines.flatMap(machine => (machine.id ? [machine.id] : []))), [machines]);
  const binding = readingBinding(selectedMachine);
  const noReadingsPossible = viewingRemote && !binding;
  const readsAlerts = path === '/' || path === '/incidents';
  const monitoringActive = readsAlerts || location.pathname.startsWith('/metrics/');
  const unknownSubject = viewingRemote && !selectedMachine;
  // Alerts are evaluated and persisted by each host's API. When another
  // machine is selected the same read is relayed to that node.
  const alertSubjectKey = viewingRemote ? `${selectedMachineID}:${binding ?? ''}` : 'local';
  const alertState = useServerAlerts(!paused && readsAlerts && !noReadingsPossible, alertSubjectKey);
  const { waiting, anyWaiting, offer } = useSignIn();
  // Alerts that wait for a sign-in are unknown, not on their way.
  const serverAlerts = waiting && alertState.feed.status === 'loading'
    ? { ...alertState, feed: { ...alertState.feed, status: 'error' as const, error: 'Sign in to see the alerts.' } } : alertState;

  const revealOverviewWorkspace = (id: WorkspaceId, event: ReactMouseEvent<HTMLAnchorElement>) => {
    if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    // Commit the fragment through the router. A delayed native hashchange from
    // the previous click must never reopen an already superseded workspace.
    event.preventDefault();
    if (location.hash !== '#' + id) void navigate({ pathname: '/', search: location.search, hash: '#' + id });
    const target = document.getElementById(id);
    const announce = event.detail === 0 && (!target || Boolean(target.querySelector('[aria-busy="true"]')));
    openDeferredWorkspace(id, announce, event.detail === 0);
  };

  useEffect(() => {
    const controller = new AbortController();
    void fetchScenarioLink('compute-manager', controller.signal)
      .then(url => { if (!controller.signal.aborted) setComputeManagerURL(url); })
      .catch(() => undefined);
    return () => { controller.abort(); };
  }, []);
  const billing = computeManagerURL ? { manage: computeManagerURL } : undefined;
  useEffect(() => () => { setAsk(undefined); }, [path]);
  const asked = ask?.path === path ? ask : undefined;
  const openPanel = (panel: PanelRequest) => { setAsk(last => ({ id: (last?.id ?? 0) + 1, path, panel })); };
  const offered = useRef(offer?.id);
  useSignedInElsewhere();
  useEffect(() => {
    if (!offer || offered.current === offer.id) return;
    offered.current = offer.id;
    openPanel({ kind: 'sign-in', reason: offer.purpose });
  });
  const listState = anyWaiting && machineDiscovery === 'loading' ? 'signed-out' : machineDiscovery;
  // The list of computers is asked for on every page, but only here is it what the person came for.
  const pageWaits = waiting || (path === '/fleet' && anyWaiting);
  // The plain figures are there for anyone, so the panel doesn't cover them until something else is opened.
  const showsFigures = path === '/' || path.startsWith('/metrics/');
  const opened = !showsFigures || systemSettingsModalOpen || deferredWorkspaceState.kind !== 'closed';
  useEffect(() => { if (pageWaits && opened) gate.offerOnce(); }, [pageWaits, opened]);
  const openConnect = () => { openPanel({ kind: 'connect' }); };
  const computeRoot = {
    ask: asked,
    computeManagerURL,
  };

  setRemoteSubject(viewingRemote ? { node: selectedMachineID, binding } : undefined);
  const monitor = useSystemMonitor(range.seconds, {
    enabled: !paused,
    active: monitoringActive && !noReadingsPossible,
    binding,
    processes: location.pathname === '/metrics/cpu',
    interfaceHistory: path === '/metrics/network' && wantsPacketHistory(location.search),
    node: selectedMachineID || undefined,
  });
  const {
    metrics, detailedMetrics, processMonitorData, infrastructureData, subsystemErrors,
    metricHistory, isLoading, healthStatus, healthStale, healthError, isCheckingHealth, isStale,
    lastSuccessfulFetch, toggleMonitoring, refreshHealth, refresh, refreshMetrics
  } = monitor;
  const metricSourceFailures: Array<{ source: string; message: string; hasPreviousData: boolean }> = [];
  if (subsystemErrors.metrics) metricSourceFailures.push({
    source: viewingRemote ? 'Remote readings' : 'Current readings',
    message: subsystemErrors.metrics.error,
    hasPreviousData: metrics !== null,
  });
  if (!viewingRemote && subsystemErrors.detailedMetrics) metricSourceFailures.push({
    source: 'Detailed readings',
    message: subsystemErrors.detailedMetrics.error,
    hasPreviousData: detailedMetrics !== null,
  });
  const metricDetailFailures = subsystemErrors.history
    ? [...metricSourceFailures, {
      source: 'Metric history',
      message: subsystemErrors.history.error,
      hasPreviousData: metricHistory?.windowSeconds === range.seconds && Boolean(metricHistory.windowStart),
    }]
    : metricSourceFailures;
  // The detail view already owns retry and per-source diagnostics.
  const detailReportsFailure = path.startsWith('/metrics/') && !!subsystemErrors.metrics;
  useEffect(() => {
    if (!isLoading && !performance.getEntriesByName("app-interactive").length) performance.mark("app-interactive");
  }, [isLoading]);

  // While a remote subject is silent, every panel below is showing the same
  // frozen moment. Dimming the whole region says so once, instead of leaving
  // each card to look independently live.
  const readingsFrozen = viewingRemote && isStale;

  const {
    agents,
    isSpawningAgent,
    spawnAgentError,
    unknownSpawnOutcome,
    refreshSpawnStatus,
    retryUnknownSpawn,
    stoppingAgentIds,
    agentErrors,
    refreshAgents,
    spawnAgent,
    stopAgent
  } = useInvestigationAgents({
    enabled: location.pathname === '/'
      && deferredWorkspaceState.kind !== 'closed'
      && deferredWorkspaceState.kind !== 'failed'
      && deferredWorkspaceState.id === 'investigations-workspace',
    onReceipt: () => { void refresh(); },
  });

  const {
    modalState,
    openScriptEditor,
    closeScriptEditor,
    closeScriptResults,
    executeScript,
    saveScript,
    executionOutcomeUnknown,
    acknowledgeExecutionOutcome
  } = useScriptExecution();

  const hasOpenScriptModal = modalState.scriptEditor.isOpen || modalState.scriptResults.isOpen;

  const openDetailPage = (cardType: CardType, condition?: { alert: Alert; revalidated: boolean }) => {
    preloadMetricDetail(cardType);
    const active = document.activeElement;
    inspectionReturn.current = { path: location.pathname, subject: selectedMachineID, scrollY: appShellScrollTop(), focusName: active instanceof HTMLElement ? controlName(active) : undefined, focusAlertId: active instanceof HTMLElement ? active.dataset.alertId : undefined };
    startTransition(() => {
      void navigate(
        { pathname: `/metrics/${cardType}`, search: subjectSearch },
        { state: condition ? { condition: { ...condition, fromIncidents: location.pathname === '/incidents', subject: selectedMachineID, target: cardType, windowStart: metricHistory?.windowStart, windowEnd: metricHistory?.windowEnd, evaluatedAt: serverAlerts.feed.evaluatedAt } } : null },
      );
    });
  };

  const handleBackToDashboard = () => {
    startTransition(() => { void navigate({ pathname: '/', search: subjectSearch }); });
  };

  // A remote read route never mounts until the selected machine has a
  // verified binding; otherwise an initial render could query an unverified
  // node before inventory settles.
  const remoteVerifiedRoute = (name: string, content: ReactNode) => viewingRemote && !binding ? (
    <div className="machine-strip" role="status">
      <div className="machine-strip__bar">
        <span>{name} data is withheld until <b>{selectedMachine?.name ?? selectedMachineID}</b> has a verified reading binding.</span>
        <ActionButton type="button" onClick={() => { setSelectedMachineID(''); }}>Back to this computer</ActionButton>
      </div>
    </div>
  ) : content;

  const handleOpenIncidentSource = (source: 'logs' | 'forensics', entry: TimelineEntry) => {
    if (source === 'forensics') {
      startTransition(() => { void navigate('/forensics'); });
      return;
    }
    startTransition(() => { void navigate({ pathname: '/logs', search: incidentLogsSearch(window.location.search, entry.at, range) }); });
  };

  const handleInvestigateIncident = (entry: TimelineEntry) => {
    const windowEnd = new Date();
    const windowStart = new Date(windowEnd.getTime() - range.seconds * 1000);
    const windowEndIso = windowEnd.toISOString();
    const windowStartIso = windowStart.toISOString();
    const eventTime = entry.at ? new Date(entry.at).toLocaleString() : 'time not reported';
    setIncidentInvestigationNote([
      'Review this dashboard event before starting an investigation.',
      `Event: ${entry.title} (${eventTime})`,
      `Evidence: ${entry.detail}`,
      `Dashboard window: ${range.label} (${windowStartIso} to ${windowEndIso})`,
      'This note does not start an investigation or enable auto-fix.'
    ].join('\n'));
    if (location.pathname === '/') openDeferredWorkspace('investigations-workspace');
    else startTransition(() => { void navigate('/#investigations-workspace', { state: { incidentId: entry.id, since: windowStartIso, until: windowEndIso } }); });
  };

  const togglePanel = (panelType: PanelType) => {
    setExpandedPanels(items => toggleSetMember(items, panelType));
  };

  const toggleTerminal = () => {
    setTerminalVisible(visible => !visible);
  };

  return (
    <SystemMonitorErrorBoundary>
      <VegaShell subjectSearch={subjectSearch} prepare={preloadNavigation} pendingJoinRequests={pendingJoinCount}
        header={<Header
          showTimeControls={monitoringActive || path === '/logs'}
          agents={agents}
          onStopAgent={stopAgent}
          stoppingAgentIds={stoppingAgentIds}
          agentErrors={agentErrors}
          onRefreshAgents={() => { void refreshAgents(); }}
          onToggleTerminal={toggleTerminal}
          onOpenSettings={() => { setSystemSettingsModalOpen(true); }}
          healthStatus={healthStatus}
          healthStale={healthStale}
          healthError={healthError}
          onToggleMonitoring={toggleMonitoring}
          onRefreshHealth={refreshHealth}
          isLoadingHealth={isCheckingHealth}
          machines={machines}
          machineDiscovery={listState}
          onRetryMachines={anyWaiting ? () => { gate.offer('see'); } : refreshMachineData}
          selectedMachineID={selectedMachineID}
          // The Plan page has its own, which can also show every computer.
          onSelectMachine={path === '/plan' ? undefined : path === '/fleet' ? id => { void navigate({ pathname: '/', search: id ? '?' + new URLSearchParams({ machine: id }).toString() : '' }); } : setSelectedMachineID}
          onFleet={() => { void navigate('/fleet'); }}
          onAddMachine={openConnect}
          terminalDisabledReason={selectedMachineID ? 'System output is local to this computer; remote terminal actions are not granted by system-monitor.' : undefined}
        />}
      >
        <>

        {unknownSubject ? (
          <div className="machine-strip" role="status">
            <div className="machine-strip__bar">
              <span>{machineDiscovery === 'loading' ? <>Checking machine <b>{selectedMachineID}</b>. No readings are shown yet.</> : machineDiscovery === 'error' ? <>Machine list unavailable; cannot verify <b>{selectedMachineID}</b>. No readings are shown.</> : <>Machine <b>{selectedMachineID}</b> is not available in the current machine list. No readings are shown.</>}</span>
              <ActionButton type="button" onClick={() => { setSelectedMachineID(''); }}>Back to this computer</ActionButton>
            </div>
          </div>
        ) : viewingRemote && selectedMachine ? (
          <MachineIdentityStrip
            machine={selectedMachine}
            isStale={isStale}
            paused={paused}
            lastSuccessfulFetch={lastSuccessfulFetch}
            retryIntervalSeconds={monitor.retryIntervalSeconds}
            firstSamplePending={monitoringActive && !noReadingsPossible && !isStale && !metrics && !subsystemErrors.metrics}
            refreshing={!noReadingsPossible && monitor.isLoading}
            refreshError={subsystemErrors.metrics?.error}
            onRetry={noReadingsPossible || subsystemErrors.metrics?.detail?.code === 'conflict' ? retryDiscovery : refreshMetrics}
            onGrantAccess={selectedMachine.id ? async () => {
              await grantMachineMonitorAccess(selectedMachine.id);
              retryDiscovery();
            } : undefined}
            onBackToLocal={() => { setSelectedMachineID(''); }}
          />
        ) : (
          <ConnectionStatusBanner
            isStale={isStale && (paused || !detailReportsFailure)}
            paused={paused}
            lastSuccessfulFetch={lastSuccessfulFetch}
            onRefresh={() => { void refresh(); }}
          />
        )}

        {pageWaits ? <SignInNotice partly={showsFigures} /> : null}

        {/* A machine switch must discard remote-scoped UI immediately, even
            when the newly local route is still loading its code chunk. Plan
            shows every computer, so it stays and only its one-computer part
            starts again. */}
        <RouteContentBoundary routeKey={path === '/plan' ? path : `${selectedMachineID}:${path}`}>
          <RemoteReadOnlyContext.Provider value={viewingRemote}>
          <MetricNavigationContext state={navigationState} subject={selectedMachineID} pathname={location.pathname} />
          <Routes>
            <Route
              path="/"
              element={(
                  <OverviewPage
                    data={{
                      readings: {
                        metrics: monitor.metrics,
                        deviceGraph: monitor.deviceGraph,
                        deviceGraphLoading: monitor.deviceGraphLoading,
                        detailedMetrics: monitor.detailedMetrics,
                        infrastructureData: monitor.infrastructureData,
                        investigations: monitor.investigations,
                        metricHistory: monitor.metricHistory,
                        historyLoading: monitor.historyLoading,
                        loading: monitor.isLoading,
                        stale: monitor.isStale,
                        processorActive: viewingRemote
                          ? (serverAlerts.feed.status === 'paused' ? false : serverAlerts.feed.status === 'ready' || serverAlerts.feed.status === 'unevaluated' ? true : undefined)
                          : monitor.healthStatus?.processor_active,
                        processorStale: viewingRemote ? false : monitor.healthStale,
                        processorLoading: monitor.isCheckingHealth,
                        errors: {
                          metrics: monitor.subsystemErrors.metrics?.error,
                          history: monitor.subsystemErrors.history?.error,
                          deviceGraph: monitor.subsystemErrors.deviceGraph?.error,
                          infrastructure: monitor.subsystemErrors.infrastructure?.error,
                        },
                      },
                      alerts: { alerts: serverAlerts.alerts, feed: serverAlerts.feed },
                      machine: selectedMachine,
                      subject: { id: selectedMachineID, remote: viewingRemote, noReadingsPossible, readingsFrozen },
                      view: {
                        paused,
                        expandedInfrastructure: expandedPanels.has('infrastructure'),
                        workspaceAnnouncement, deferredWorkspace: deferredWorkspaceState,
                        agents, isSpawningAgent, spawnAgentError, unknownSpawnOutcome,
                        incidentNote: incidentInvestigationNote,
                      },
                    }}
                    actions={{
                      startMonitoring: toggleMonitoring,
                      refresh,
                      refreshDeviceGraph: monitor.refreshDeviceGraph,
                      refreshInfrastructure: monitor.refreshInfrastructure,
                      refreshMetrics: monitor.refreshMetrics,
                      preloadMetricDetails: preloadMetricDetail,
                      refreshAlerts: serverAlerts.refresh,
                      openDetail: openDetailPage,
                      toggleInfrastructure: togglePanel,
                      openWorkspace: id => { openDeferredWorkspace(id); },
                      revealWorkspace: revealOverviewWorkspace,
                      openIncidentSource: handleOpenIncidentSource,
                      investigateIncident: handleInvestigateIncident,
                      workspaceMounted,
                      workspaceFailed,
                      openScriptEditor,
                      spawnAgent,
                      refreshSpawnStatus,
                      retryUnknownSpawn,
                    }}
                  />
              )}
            />

            <Route
              path="/scripts"
              element={(
                <RouteBoundary message="Scripts page failed to render.">
                  <InvestigationScriptsPage
                    onOpenScriptEditor={openScriptEditor}
                  />
                </RouteBoundary>
              )}
            />
            <Route
              path="/reports"
              element={(
                <RouteBoundary message="Reports failed to render.">
                  <ReportsPanel />
                </RouteBoundary>
              )}
            />

            <Route path="/metrics/*" element={(
              <MetricDetailRoutes
                data={{
                  subject: {
                    name: selectedMachine?.name ?? (selectedMachineID || 'This computer'),
                    remote: viewingRemote,
                    node: selectedMachine?.id,
                    binding,
                  },
                  metrics,
                  detailedMetrics,
                  detailedMetricsError: subsystemErrors.detailedMetrics ?? null,
                  processMonitorData,
                  infrastructureData,
                  metricHistory,
                  historyError: subsystemErrors.history ?? null,
                  processError: subsystemErrors.processes ?? null,
                  detailFailures: metricDetailFailures,
                  historyLoading: monitor.historyLoading,
                }}
                actions={{
                  retry: refresh,
                  back: handleBackToDashboard,
                  returnToLocal: () => { setSelectedMachineID(''); },
                }}
              />
            )} />
            <Route
              path="/forensics"
              element={remoteVerifiedRoute('Forensics', (
                <RouteBoundary message="Forensics page failed to render.">
                  <ForensicsPage />
                </RouteBoundary>
              ))}
            />
            <Route
              path="/logs"
              element={remoteVerifiedRoute('Logs', (
                <RouteBoundary message="Logs page failed to render.">
                  <LogsPage />
                </RouteBoundary>
              ))}
            />
            <Route path="/capacity" element={<Navigate replace to={{
              pathname: location.hash === '#capacity-consumers' ? '/workloads' : location.hash === '#capacity-answers' ? '/history' : '/plan',
              search: location.search, hash: location.hash,
            }} />} />
            <Route path="/fleet" element={<FleetPage onRent={() => { openPanel({ kind: 'plan', rent: true }); }} machines={machines} discovery={listState} refresh={refreshMachineData} link={openConnect} pendingRequests={pendingJoinCount} />} />
            <Route path="/plan" element={(
              <RouteBoundary message="Plan failed to render.">
                <ComputeRoot {...computeRoot}>
                  <PlanPage
                    machineId={selectedMachineID}
                    machineName={selectedMachine?.name ?? selectedMachineID}
                    machineReady={binding !== undefined}
                    linkedIds={linkedIds}
                    onThisComputer={() => { setLast(old => ({ ...old, machineID: '' })); }}
                  />
                </ComputeRoot>
              </RouteBoundary>
            )} />
            <Route path="/workloads" element={<WorkloadsPage />} />
            <Route path="/history" element={<HistoryPage />} />
            <Route path="/incidents" element={(
              <IncidentsPage
                details={detailedMetrics} stale={isStale || Boolean(subsystemErrors.detailedMetrics)}
                panel={{
                  alerts: serverAlerts.alerts, feed: serverAlerts.feed, viewPaused: paused,
                  onRefresh: paused || !serverAlerts.refresh ? undefined : () => { void serverAlerts.refresh?.(); },
                  onInspect: (card, alert, revalidated) => { openDetailPage(card, { alert, revalidated }); },
                  onInspectOther: () => { void navigate('/#investigations-workspace'); },
                }}
                timeline={{
                  history: metricHistory, historyLoading: monitor.historyLoading, historyError: subsystemErrors.history?.error,
                  onRetryHistory: refresh, investigations: monitor.investigations,
                  onOpenSource: handleOpenIncidentSource, onInvestigate: handleInvestigateIncident,
                }}
              />
            )} />
          </Routes>
          </RemoteReadOnlyContext.Provider>
        </RouteContentBoundary>

        {/* On any other page the panels arrive when one is asked for. */}
        {asked && path !== '/plan' ? (
          <SystemMonitorErrorBoundary fallback={null}>
            <Suspense fallback={<LazyActionFallback label="panel" />}>
              <ComputeRoot {...computeRoot} />
            </Suspense>
          </SystemMonitorErrorBoundary>
        ) : null}

        {terminalVisible ? (
          <SystemMonitorErrorBoundary fallback={null}>
            <Suspense fallback={<LazyActionFallback label="terminal" />}>
              <Terminal
                isVisible={terminalVisible}
                onClose={toggleTerminal}
              />
            </Suspense>
          </SystemMonitorErrorBoundary>
        ) : null}

        {hasOpenScriptModal ? (
          <RemoteReadOnlyContext.Provider value={viewingRemote}>
            <SystemMonitorErrorBoundary fallback={null}>
              <Suspense fallback={<LazyActionFallback label="script tools" />}>
                <ModalsContainer
                  modalState={modalState}
                  onCloseScriptEditor={closeScriptEditor}
                  onCloseScriptResults={closeScriptResults}
                  onExecuteScript={executeScript}
                  onSaveScript={saveScript}
                  executionOutcomeUnknown={executionOutcomeUnknown}
                  onAcknowledgeExecutionOutcome={acknowledgeExecutionOutcome}
                />
              </Suspense>
            </SystemMonitorErrorBoundary>
          </RemoteReadOnlyContext.Provider>
        ) : null}

        {/* System Settings Modal */}
        {systemSettingsModalOpen ? (
          <SystemMonitorErrorBoundary fallback={null}>
            <Suspense fallback={<LazyActionFallback label="system settings" />}>
              <SystemSettingsModal
                isOpen={systemSettingsModalOpen}
                billing={billing}
                onClose={() => { setSystemSettingsModalOpen(false); }}
              />
            </Suspense>
          </SystemMonitorErrorBoundary>
        ) : null}
        </>
      </VegaShell>
    </SystemMonitorErrorBoundary>
  );
}

export default function App() {
  const basename = getRouterBasename();

  return (
    <ThemeProvider>
      <ToastManagerProvider>
        <TimeRangeProvider>
          <BrowserRouter basename={basename}>
            <AppContent />
          </BrowserRouter>
        </TimeRangeProvider>
        <Toast />
      </ToastManagerProvider>
    </ThemeProvider>
  );
}
