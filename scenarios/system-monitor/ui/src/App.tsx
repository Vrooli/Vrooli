// DOC: docs/concepts/ARCHITECTURE.md#ui
import { lazy, startTransition, Suspense, useEffect, useMemo, useRef, useState } from 'react';
import type { MouseEvent as ReactMouseEvent, ReactNode } from 'react';
import { BrowserRouter, Routes, Route, useLocation, useNavigate } from 'react-router-dom';
import { getProxyInfo } from '@vrooli/api-base/client/detect';
import { Activity, BarChart, Code2, FileText, HardDrive, Search } from 'lucide-react';
import { AppShell } from '@vrooli/react-component-library/AppShell/2';
import { Spinner } from '@vrooli/react-component-library/Spinner/1';
import { useMachineSelection } from './features/machines/useMachineSelection';
import { Header } from './shared/components/Header';
import type { WorkspaceId } from './features/monitoring/model/deferredWorkspace';
import { useDeferredWorkspace } from './features/monitoring/hooks/useDeferredWorkspace';
import { readMetricNavigationState } from './features/metrics/navigationState';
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
import type { Alert, CardType, PanelType } from './types';
import './styles/tokens.css';
import './styles/base.css';
import './styles/app-composition.css';
import './shared/components/Modal.css';
import { ActionButton } from './shared/components/ActionButton';
import { LocalOnlyRouteNotice } from './features/machines/components/LocalOnlyRouteNotice';
import { revealWorkspace } from './shared/dom/revealWorkspace';
import { appShellScrollTop, setAppShellScrollTop } from './shared/dom/appShellScroll';
import { LOADING_INDICATOR_DELAY_MS } from './shared/asyncPresentation';
import { usePendingIndicator } from './shared/hooks/usePendingIndicator';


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
const loadCapacityPage = () => import('./features/capacity/pages/CapacityPage').then(m => ({ default: m.CapacityPage }));
const ReportsPanel = lazy(loadReportsPanel);
const OverviewPage = lazy(loadOverviewPage);
const MetricDetailRoutes = lazy(() => loadMetricDetailRoutes().then(module => ({ default: module.MetricDetailRoutes })));
const Terminal = lazy(() => import('./shared/components/Terminal').then(m => ({ default: m.Terminal })));
const InvestigationScriptsPage = lazy(loadInvestigationScriptsPage);
const ForensicsPage = lazy(loadForensicsPage);
const LogsPage = lazy(loadLogsPage);
const CapacityPage = lazy(loadCapacityPage);
const ModalsContainer = lazy(() => import('./features/investigations/modals/ModalsContainer').then(m => ({ default: m.ModalsContainer })));
const SystemSettingsModal = lazy(() => import('./features/settings/components/SystemSettingsModal').then(m => ({ default: m.SystemSettingsModal })));

const navigationChunks: Record<string, () => Promise<unknown>> = {
  dashboard: loadOverviewPage,
  metrics: loadMetricDetailRoutes,
  forensics: loadForensicsPage,
  logs: loadLogsPage,
  capacity: loadCapacityPage,
  scripts: loadInvestigationScriptsPage,
  reports: loadReportsPanel,
};

function preloadNavigation(id: string) {
  const load = navigationChunks[id];
  if (load) void load().catch(() => undefined);
}

function preloadMetricDetail(type: CardType) {
  void loadMetricDetailRoutes()
    .then(module => module.preloadMetricDetail(type))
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
  const overviewReturn = useRef<{ subject: string; scrollY: number; focusName?: string; focusAlertId?: string } | null>(null);
  const [incidentInvestigationNote, setIncidentInvestigationNote] = useState<string | null>(null);
  const [expandedPanels, setExpandedPanels] = useState<Set<PanelType>>(() => new Set());
  const [terminalVisible, setTerminalVisible] = useState(false);

  const [systemSettingsModalOpen, setSystemSettingsModalOpen] = useState(false);
  // The machine lives in the URL, not in component state. It is the subject of
  // everything on screen, so it has to survive a reload, be reachable by Back,
  // and be shareable: "look at what minimouse is doing" should be a link.
  const {
    selectedMachineID, selectedMachine, machines, discovery: machineDiscovery,
    retryDiscovery, selectMachine: setSelectedMachineID,
  } = useMachineSelection();
  const deferredWorkspace = useDeferredWorkspace(location.pathname, location.hash, selectedMachineID);
  const { state: deferredWorkspaceState, announcement: workspaceAnnouncement, open: openDeferredWorkspace,
    mounted: workspaceMounted, failed: workspaceFailed } = deferredWorkspace;
  const subjectSearch = selectedMachineID ? `?${new URLSearchParams({ machine: selectedMachineID }).toString()}` : '';
  const proxyInfo = getProxyInfo();
  const logoBase = (proxyInfo?.primary.path ?? proxyInfo?.basePath ?? '').replace(/\/+$/, '');
  const subjectHref = (path: string) => `${logoBase}${path}${subjectSearch}`;
  const routeTarget = (href: string) => logoBase && href.startsWith(`${logoBase}/`)
    ? href.slice(logoBase.length)
    : href;
  const path = location.pathname;
  const navItems = useMemo(() => {
    const href = (route: string) => `${logoBase}${route}${subjectSearch}`;
    return [
      { id: 'dashboard', label: 'Overview', shortLabel: 'Overview', href: href('/'), icon: <Activity size={18} />, current: path === '/' || path.startsWith('/metrics/'), testId: 'nav-dashboard' },
      { id: 'forensics', label: 'Forensics', href: href('/forensics'), icon: <Search size={18} />, current: path.startsWith('/forensics'), testId: 'nav-forensics' },
      { id: 'logs', label: 'Logs', href: href('/logs'), icon: <FileText size={18} />, current: path.startsWith('/logs'), testId: 'nav-logs' },
      { id: 'capacity', label: 'Capacity', href: href('/capacity'), icon: <HardDrive size={18} />, current: path.startsWith('/capacity'), testId: 'nav-capacity' },
      { id: 'scripts', label: 'Scripts', href: href('/scripts'), icon: <Code2 size={18} />, current: path.startsWith('/scripts'), mobile: false, testId: 'nav-scripts' },
      { id: 'reports', label: 'Reports', href: href('/reports'), icon: <BarChart size={18} />, current: path.startsWith('/reports'), mobile: false, testId: 'nav-reports' },
    ] as const;
  }, [logoBase, path, subjectSearch]);
  useEffect(() => {
    if (location.pathname !== '/' || !overviewReturn.current) return;
    const context = overviewReturn.current;
    overviewReturn.current = null;
    if (context.subject !== selectedMachineID) return;
    const frame = window.requestAnimationFrame(() => {
      setAppShellScrollTop(context.scrollY);
      if (context.focusName) {
        const controls = Array.from(document.querySelectorAll<HTMLElement>('main button, main a'));
        const control = context.focusAlertId ? controls.find(item => item.dataset.alertId === context.focusAlertId) : controls.find(item => controlName(item) === context.focusName);
        control?.focus({ preventScroll: true });
      }
    });
    return () => { window.cancelAnimationFrame(frame); };
  }, [location.pathname, selectedMachineID]);
  useEffect(() => {
    if (!location.pathname.startsWith('/metrics/')) return;
    const frame = window.requestAnimationFrame(() => {
      setAppShellScrollTop(0);
    });
    return () => { window.cancelAnimationFrame(frame); };
  }, [location.pathname]);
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
  const monitoringActive = location.pathname === '/' || location.pathname.startsWith('/metrics/');
  const unknownSubject = viewingRemote && !selectedMachine;
  // Alerts are evaluated and persisted by the API; the dashboard only reads
  // them. They describe the local host, so they are not fetched for a remote
  // subject.
  const serverAlerts = useServerAlerts(!viewingRemote && !paused && location.pathname === '/');

  const revealOverviewWorkspace = (id: WorkspaceId, event: ReactMouseEvent<HTMLAnchorElement>) => {
    const target = document.getElementById(id);
    const announce = event.detail === 0 && (!target || Boolean(target.querySelector('[aria-busy="true"]')));
    openDeferredWorkspace(id, announce, event.detail === 0);
  };

  const openAddMachine = () => {
    // Bridge owns pairing approval and the pending-request words. Keep this
    // entry in the machine control so an operator never has to leave the
    // monitoring context to begin linking another machine.
    window.open('/apps/vrooli-bridge/proxy/', '_blank', 'noopener,noreferrer');
  };

  const monitor = useSystemMonitor(range.seconds, {
    enabled: !paused,
    active: monitoringActive,
    processes: location.pathname === '/metrics/cpu',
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
  useEffect(() => {
    if (!isLoading && !performance.getEntriesByName("app-interactive").length) performance.mark("app-interactive");
  }, [isLoading]);

  // While a remote subject is silent, every panel below is showing the same
  // frozen moment. Dimming the whole region says so once, instead of leaving
  // each card to look independently live.
  const readingsFrozen = viewingRemote && isStale;

  // A machine that cannot be dispatched to has no readings to render at all.
  // The identity strip states that and why; four empty metric cards under it
  // would read as measurements of zero.
  const noReadingsPossible = viewingRemote && (!selectedMachine || !selectedMachine.dispatchable);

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
    enabled: !viewingRemote
      && location.pathname === '/'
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
    overviewReturn.current = { subject: selectedMachineID, scrollY: appShellScrollTop(), focusName: active instanceof HTMLElement ? controlName(active) : undefined, focusAlertId: active instanceof HTMLElement ? active.dataset.alertId : undefined };
    startTransition(() => {
      void navigate(
        { pathname: `/metrics/${cardType}`, search: window.location.search },
        { state: condition ? { condition: { ...condition, subject: selectedMachineID, target: cardType, windowStart: metricHistory?.windowStart, windowEnd: metricHistory?.windowEnd, evaluatedAt: serverAlerts.feed.evaluatedAt } } : null },
      );
    });
  };

  const handleBackToDashboard = () => {
    startTransition(() => { void navigate({ pathname: '/', search: window.location.search }); });
  };

  const localOnlyRoute = (name: string, content: ReactNode) => viewingRemote ? (
    <LocalOnlyRouteNotice
      workspace={name}
      machineName={selectedMachine?.name ?? selectedMachineID}
      onViewThisComputer={() => {
        const routeID = location.pathname.split('/').filter(Boolean)[0] ?? '';
        preloadNavigation(routeID);
        setSelectedMachineID('');
      }}
      onBackToOverview={handleBackToDashboard}
    />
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
    openDeferredWorkspace('investigations-workspace');
    if (location.pathname !== '/') startTransition(() => { void navigate('/', { state: { incidentId: entry.id, since: windowStartIso, until: windowEndIso } }); });
  };

  const togglePanel = (panelType: PanelType) => {
    setExpandedPanels(items => toggleSetMember(items, panelType));
  };

  const toggleTerminal = () => {
    setTerminalVisible(visible => !visible);
  };

  return (
    <SystemMonitorErrorBoundary>
      <AppShell
        className="app"
        density="sidebar"
        brand="Vega"
        brandHref={subjectHref('/')}
        brandMark={<img src={`${logoBase}/public/logo.svg`} alt="" className="app-shell-logo" />}
        items={navItems}
        renderLink={(item, props) => (
          <a
            data-rcl-selector="navigation.app-shell"
            {...props}
            href={props['aria-disabled'] ? undefined : props.href}
            role={props['aria-disabled'] ? 'link' : undefined}
            onPointerDown={() => { preloadNavigation(item.id); }}
            onPointerEnter={() => { preloadNavigation(item.id); }}
            onFocus={() => { preloadNavigation(item.id); }}
          >
            {props.children}
          </a>
        )}
        mobileNav="menu-tabs"
        mainClassName="main-content"
        sidebarStorageKey="system-monitor.primary-navigation"
        onNavigate={item => { startTransition(() => { void navigate(routeTarget(item.href)); }); }}
        header={<Header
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
          machineDiscovery={machineDiscovery}
          onRetryMachines={retryDiscovery}
          selectedMachineID={selectedMachineID}
          onSelectMachine={setSelectedMachineID}
          onAddMachine={openAddMachine}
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
            firstSamplePending={monitoringActive && selectedMachine.dispatchable && !isStale && !metrics && !subsystemErrors.metrics}
            refreshing={monitor.isLoading}
            refreshError={subsystemErrors.metrics?.error}
            onRetry={refreshMetrics}
            onBackToLocal={() => { setSelectedMachineID(''); }}
          />
        ) : (
          <ConnectionStatusBanner
            isStale={isStale}
            paused={paused}
            lastSuccessfulFetch={lastSuccessfulFetch}
            onRefresh={() => { void refresh(); }}
          />
        )}

        {/* A machine switch must discard remote-scoped UI immediately, even
            when the newly local route is still loading its code chunk. */}
        <RouteContentBoundary routeKey={`${selectedMachineID}:${location.pathname}`}>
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
                        processorActive: monitor.healthStatus?.processor_active,
                        processorStale: monitor.healthStale,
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
              element={localOnlyRoute('Scripts', (
                <RouteBoundary message="Scripts page failed to render.">
                  <InvestigationScriptsPage
                    onOpenScriptEditor={openScriptEditor}
                  />
                </RouteBoundary>
              ))}
            />
            <Route
              path="/reports"
              element={localOnlyRoute('Reports', (
                <RouteBoundary message="Reports failed to render.">
                  <ReportsPanel />
                </RouteBoundary>
              ))}
            />

            <Route path="/metrics/*" element={(
              <MetricDetailRoutes
                data={{
                  subject: { name: selectedMachine?.name ?? (selectedMachineID || 'This computer'), remote: viewingRemote },
                  metrics,
                  detailedMetrics,
                  detailedMetricsError: subsystemErrors.detailedMetrics ?? null,
                  processMonitorData,
                  infrastructureData,
                  metricHistory,
                  historyError: subsystemErrors.history ?? null,
                  processError: subsystemErrors.processes ?? null,
                  currentFailures: metricSourceFailures,
                  detailFailures: metricDetailFailures,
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
              element={localOnlyRoute('Forensics', (
                <RouteBoundary message="Forensics page failed to render.">
                  <ForensicsPage />
                </RouteBoundary>
              ))}
            />
            <Route
              path="/logs"
              element={localOnlyRoute('Logs', (
                <RouteBoundary message="Logs page failed to render.">
                  <LogsPage />
                </RouteBoundary>
              ))}
            />
            <Route
              path="/capacity"
              element={localOnlyRoute('Capacity', (
                <RouteBoundary message="Capacity page failed to render.">
                  <CapacityPage />
                </RouteBoundary>
              ))}
            />
          </Routes>
        </RouteContentBoundary>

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

        {hasOpenScriptModal && !viewingRemote ? (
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
        ) : null}

        {/* System Settings Modal */}
        {systemSettingsModalOpen ? (
          <SystemMonitorErrorBoundary fallback={null}>
            <Suspense fallback={<LazyActionFallback label="system settings" />}>
              <SystemSettingsModal
                isOpen={systemSettingsModalOpen}
                onClose={() => { setSystemSettingsModalOpen(false); }}
              />
            </Suspense>
          </SystemMonitorErrorBoundary>
        ) : null}
        </>
      </AppShell>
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
