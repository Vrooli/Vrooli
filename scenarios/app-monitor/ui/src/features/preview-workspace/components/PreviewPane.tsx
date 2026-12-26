import { Profiler, memo, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { CSSProperties } from 'react';
import type { BridgeShortcutIntent } from '@vrooli/iframe-bridge';
import type { PointerEvent as ReactPointerEvent } from 'react';
import clsx from 'clsx';
import { GripVertical, Trash2 } from 'lucide-react';
import ErrorBoundary, { SectionErrorFallback } from '@/components/AppErrorBoundary';
import AppModal from '@/components/AppModal';
import AppPreviewToolbar from '@/components/AppPreviewToolbar';
import DeviceEmulationToolbar from '@/components/device-emulation/DeviceEmulationToolbar';
import DeviceEmulationViewport from '@/components/device-emulation/DeviceEmulationViewport';
import DeviceVisionFilterDefs from '@/components/device-emulation/DeviceVisionFilterDefs';
import AppLogsPanel from '@/components/logs/AppLogsPanel';
import ReportIssueDialog from '@/components/report/ReportIssueDialog';
import PreviewInspectorPanel from '@/components/views/PreviewInspectorPanel';
import usePreviewInspector from '@/components/views/usePreviewInspector';
import { useAppLogs } from '@/hooks/useAppLogs';
import { useDeviceEmulation } from '@/hooks/useDeviceEmulation';
import { usePreviewAppLifecycle } from '@/hooks/usePreviewAppLifecycle';
import { usePreviewBridgeComplianceCheck } from '@/hooks/usePreviewBridgeComplianceCheck';
import { usePreviewIframeReadinessFallback } from '@/hooks/usePreviewIframeReadinessFallback';
import { usePreviewNavigationSession } from '@/hooks/usePreviewNavigationSession';
import type { PreviewNavigationSessionSnapshot } from '@/hooks/usePreviewNavigationSession';
import { usePreviewReportSession } from '@/hooks/usePreviewReportSession';
import { usePreviewToolbarSession } from '@/hooks/usePreviewToolbarSession';
import { usePreviewUrlOrchestration } from '@/hooks/usePreviewUrlOrchestration';
import { usePreviewOverlay } from '@/hooks/usePreviewOverlay';
import { useAppViewRecording } from '@/hooks/useAppViewRecording';
import { useAppInsights } from '@/hooks/useAppInsights';
import { useOverlayRouter } from '@/hooks/useOverlayRouter';
import { useKeyboardScope } from '@/hooks/useKeyboardScopes';
import { appService } from '@/services/api';
import { logger } from '@/services/logger';
import { useAppsStore } from '@/state/appsStore';
import { usePreviewWorkspaceStore } from '../state/previewWorkspaceStore';
import { usePreviewPaneRuntimeStore } from '../state/previewPaneRuntimeStore';
import type { App } from '@/types';
import type { BridgeComplianceResult } from '@/hooks/useIframeBridge';
import { isRunningStatus, locateAppByIdentifier, resolveAppIdentifier, resolvePreviewContext } from '@/utils/appPreview';
import PreviewFallbackState from '@/components/preview/PreviewFallbackState';
import { onProfilerRender } from '@/lib/profiler';
import { usePaneMetadata } from './usePaneMetadata';
import './PreviewPane.css';

// Iframes default-deny powerful features. Without delegating these explicitly,
// the proxied scenario's getUserMedia / clipboard / fullscreen calls fail with
// NotAllowedError and the browser never prompts. Same-origin proxy paths
// inherit the parent policy when listed here.
const PREVIEW_IFRAME_ALLOW =
  'microphone; camera; clipboard-read; clipboard-write; autoplay; fullscreen';

// AI_CHECK: APP_MONITOR_RENDER_PERF=2 | LAST: 2026-05-04
const EMPTY_APPS: App[] = [];

export interface PreviewPaneProps {
  paneId: string;
  appId: string | null;
  isFocused: boolean;
  isPreviewEager?: boolean;
  isArrangeMode: boolean;
  isBeingDragged: boolean;
  canRemove: boolean;
  onFocus: (paneId: string) => void;
  onRemove: (paneId: string) => void;
  onArrangeDragStart: (paneId: string, event: ReactPointerEvent<HTMLButtonElement>) => void;
  onShortcut?: (paneId: string, intent: BridgeShortcutIntent) => void;
}

function PreviewPaneImpl({
  paneId,
  appId,
  isFocused,
  isPreviewEager = true,
  isArrangeMode,
  isBeingDragged,
  canRemove,
  onFocus,
  onRemove,
  onArrangeDragStart,
  onShortcut,
}: PreviewPaneProps) {
  const { openOverlay } = useOverlayRouter();
  const apps = useAppsStore((state) => state.apps ?? EMPTY_APPS);
  const setAppsState = useAppsStore((state) => state.setAppsState);
  const persistedPaneViewState = usePreviewWorkspaceStore((state) => state.paneViewState[paneId]);
  const paneViewState = usePreviewPaneRuntimeStore((state) => state.paneViewState[paneId]);
  const workspaceZoom = usePreviewWorkspaceStore((state) => state.workspaceZoom);
  const setPersistedPaneViewState = usePreviewWorkspaceStore((state) => state.setPaneViewState);
  const hydratePaneViewState = usePreviewPaneRuntimeStore((state) => state.hydratePaneViewState);
  const setPaneViewState = usePreviewPaneRuntimeStore((state) => state.setPaneViewState);
  const resetPaneViewState = usePreviewPaneRuntimeStore((state) => state.resetPaneViewState);
  const initialPaneViewState = paneViewState ?? persistedPaneViewState;
  const [statusMessage, setStatusMessage] = useState<string | null>('Select an app to preview.');
  const [isIframeLoading, setIsIframeLoading] = useState(false);
  const [isLogsVisible, setIsLogsVisible] = useState(() => initialPaneViewState?.isLogsVisible ?? false);
  const [isDetailsOpen, setIsDetailsOpen] = useState(false);
  const [isFullView, setIsFullView] = useState(() => initialPaneViewState?.isFullView ?? false);
  const [isSmallScreen, setIsSmallScreen] = useState(() => (
    typeof window !== 'undefined' && typeof window.matchMedia === 'function'
      ? window.matchMedia('(max-width: 640px)').matches
      : false
  ));
  const [previewReloadToken, setPreviewReloadToken] = useState(0);
  const [iframeLoadedAt, setIframeLoadedAt] = useState<number | null>(null);
  const [iframeLoadError, setIframeLoadError] = useState<string | null>(null);
  const [isPaneVisible, setIsPaneVisible] = useState(() => (
    isPreviewEager
    || typeof window === 'undefined'
    || typeof window.IntersectionObserver === 'undefined'
  ));
  const [hasActivatedPreview, setHasActivatedPreview] = useState(false);
  const [reportDialogOpen, setReportDialogOpen] = useState(false);
  const [bridgeCompliance, setBridgeCompliance] = useState<BridgeComplianceResult | null>(null);
  const [paneSurfaceNode, setPaneSurfaceNode] = useState<HTMLDivElement | null>(null);
  const [previewContainerNode, setPreviewContainerNode] = useState<HTMLDivElement | null>(null);
  const iframeRef = useRef<HTMLIFrameElement | null>(null);
  const paneRef = useRef<HTMLDivElement | null>(null);
  const previewContainerRef = useRef<HTMLDivElement | null>(null);
  const lastAssignedAppIdentifierRef = useRef<string | null>(null);
  const persistPaneStateTimerRef = useRef<number | null>(null);
  const setPaneSurfaceRef = useCallback((node: HTMLDivElement | null) => {
    paneRef.current = node;
    setPaneSurfaceNode((current) => (current === node ? current : node));
  }, []);
  const setPreviewContainerRef = useCallback((node: HTMLDivElement | null) => {
    previewContainerRef.current = node;
    setPreviewContainerNode((current) => (current === node ? current : node));
  }, []);

  useEffect(() => {
    if (isPreviewEager) {
      setIsPaneVisible(true);
      return;
    }
    if (typeof window === 'undefined' || typeof window.IntersectionObserver === 'undefined') {
      setIsPaneVisible(true);
      return;
    }
    const node = paneSurfaceNode;
    if (!node) {
      return;
    }

    const observer = new window.IntersectionObserver((entries) => {
      const entry = entries[0];
      setIsPaneVisible(Boolean(entry?.isIntersecting));
    }, {
      root: null,
      rootMargin: '320px 0px',
      threshold: 0.01,
    });
    observer.observe(node);
    return () => {
      observer.disconnect();
    };
  }, [isPreviewEager, paneSurfaceNode]);

  useEffect(() => {
    hydratePaneViewState(paneId, persistedPaneViewState);
  }, [hydratePaneViewState, paneId, persistedPaneViewState]);

  const activeAppIdentifier = useMemo(() => {
    if (!appId) {
      return null;
    }
    const trimmed = appId.trim();
    return trimmed.length > 0 ? trimmed : null;
  }, [appId]);

  const shouldPreferExistingApp = useCallback((existing: App | null, incoming: App): boolean => {
    if (!existing) {
      return false;
    }
    const existingIdentifier = resolveAppIdentifier(existing);
    const incomingIdentifier = resolveAppIdentifier(incoming);
    if (!existingIdentifier || !incomingIdentifier || existingIdentifier !== incomingIdentifier) {
      return false;
    }

    const existingIsRich = !existing.is_partial && existing.status && existing.status !== 'unknown';
    const incomingIsPoor = Boolean(incoming.is_partial || !incoming.status || incoming.status === 'unknown');
    return existingIsRich && incomingIsPoor;
  }, []);

  const navigationSession = usePreviewNavigationSession({
    iframeRef,
    setStatusMessage,
    onShortcut: useCallback(({ intent }: { intent: BridgeShortcutIntent }) => onShortcut?.(paneId, intent), [onShortcut, paneId]),
    initialState: initialPaneViewState,
    onStateChange: useCallback((nextState: PreviewNavigationSessionSnapshot) => {
      setPaneViewState(paneId, nextState);
    }, [paneId, setPaneViewState]),
  });

  const {
    bridge,
    previewUrl,
    previewUrlInput,
    hasCustomPreviewUrl,
    canGoBack,
    canGoForward,
    handleUrlInputChange,
    handleUrlInputKeyDown,
    handleUrlInputBlur,
    handleGoBack,
    handleGoForward,
    applyDefaultPreviewUrl,
    applyPreviewUrlValue,
    resetPreviewState,
    setPreviewUrl,
    initialPreviewUrlRef,
    history,
    historyIndex,
    clearNavigationSession,
  } = navigationSession;
  const basePreviewContext = useMemo(() => resolvePreviewContext({
    activeAppIdentifier,
    previewUrlInput,
    hasCustomPreviewUrl,
  }), [activeAppIdentifier, hasCustomPreviewUrl, previewUrlInput]);
  const resolvedAppIdentifier = basePreviewContext.resolvedAppIdentifier;
  const {
    state: bridgeState,
    runComplianceCheck,
    resetState: resetBridgeState,
    requestScreenshot,
    logState,
    configureLogs,
    getRecentLogs,
    requestLogBatch,
    networkState,
    configureNetwork,
    getRecentNetworkEvents,
    requestNetworkBatch,
    inspectState,
    startInspect,
    stopInspect,
    setInspectTargetIndex,
    shiftInspectTarget,
  } = bridge;
  const syncPreviewUrl = usePreviewUrlOrchestration({
    hasCustomPreviewUrl,
    previewUrl,
    applyDefaultPreviewUrl,
    resetPreviewState,
    setPreviewUrl,
    initialPreviewUrlRef,
  });
  const activePreviewUrl = useMemo(
    () => bridgeState.href || previewUrl || '',
    [bridgeState.href, previewUrl],
  );
  const shouldLoadPreview = Boolean(previewUrl && (isPreviewEager || isPaneVisible || isFullView || hasActivatedPreview));
  const { setPreviewOverlay, fallbackState } = usePreviewOverlay({
    previewUrl,
    previewReloadToken,
    loading: isIframeLoading,
    statusMessage,
    defaultEmptyMessage: 'Select an app to start this pane.',
    bridgeIsReady: bridgeState.isReady,
    iframeLoadedAt,
    iframeLoadError,
  });
  const {
    reportElementCaptures,
    setHasPrimaryCaptureDraft,
    stagedCaptureCount,
    canCaptureScreenshot,
    bridgeSupportsScreenshot,
    isPreviewSameOrigin,
    handleInspectorCaptureAdded,
    handleElementCaptureNoteChange,
    handleRemoveElementCapture,
    resetElementCaptures: handleResetElementCaptures,
    resetReportDraftState,
  } = usePreviewReportSession({
    activePreviewUrl,
    bridgeState: {
      isSupported: bridgeState.isSupported,
      caps: bridgeState.caps,
    },
    logPrefix: '[preview-pane]',
  });

  const deviceEmulation = useDeviceEmulation({
    container: previewContainerNode,
    storageNamespace: paneId,
  });
  const {
    isActive: isDeviceEmulationActive,
    isViewportActive: isDeviceViewportActive,
    toggleActive: toggleDeviceEmulation,
    toolbar: deviceToolbar,
    viewport: deviceViewport,
  } = deviceEmulation;
  const useDeviceViewport = isDeviceEmulationActive && isDeviceViewportActive;
  const standardPreviewZoom = useDeviceViewport ? 1 : (isDeviceEmulationActive ? deviceViewport.zoom : workspaceZoom);
  const standardPreviewStyle = useMemo<CSSProperties | undefined>(() => {
    if (standardPreviewZoom === 1) {
      return undefined;
    }
    const percent = 100 / standardPreviewZoom;
    return {
      width: `${percent}%`,
      height: `${percent}%`,
      transform: `scale(${standardPreviewZoom})`,
      transformOrigin: 'top left',
    };
  }, [standardPreviewZoom]);

  const handleOpenReportDialog = useCallback(() => {
    setReportDialogOpen(true);
  }, []);

  useEffect(() => {
    if (!isFullView || typeof document === 'undefined') {
      return;
    }
    document.body.classList.add('preview-pane-fullscreen-active');
    return () => {
      document.body.classList.remove('preview-pane-fullscreen-active');
    };
  }, [isFullView]);

  useEffect(() => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
      return;
    }
    const mediaQuery = window.matchMedia('(max-width: 640px)');
    const handleChange = (event: MediaQueryListEvent) => {
      setIsSmallScreen(event.matches);
    };
    setIsSmallScreen(mediaQuery.matches);
    mediaQuery.addEventListener('change', handleChange);
    return () => {
      mediaQuery.removeEventListener('change', handleChange);
    };
  }, []);

  useKeyboardScope({
    id: `preview-pane-full-view-escape-${paneId}`,
    priority: 850,
    enabled: isFullView,
    onKeyDown: (event) => {
      if (event.key !== 'Escape' || typeof document === 'undefined') {
        return false;
      }
      // If browser fullscreen is active, let the higher-priority shell handler
      // handle exiting that first.
      if (document.fullscreenElement) {
        return false;
      }
      event.preventDefault();
      setIsFullView(false);
      return true;
    },
  });

  usePreviewBridgeComplianceCheck({
    enabled: reportDialogOpen,
    runComplianceCheck,
    onSuccess: setBridgeCompliance,
    onError: (error) => {
      logger.debug('[preview-pane] Bridge compliance check unavailable', error);
      setBridgeCompliance(null);
    },
  });
  const handleResetForMissingIdentifier = useCallback(() => {
    setIsIframeLoading(false);
    setStatusMessage('Select an app to preview.');
    setIsLogsVisible(false);
    setIframeLoadError(null);
    setReportDialogOpen(false);
    resetReportDraftState();
  }, [resetReportDraftState]);

  const {
    currentApp,
    setCurrentApp,
    isMetadataLoading: metadataLoadingFromHydration,
  } = usePaneMetadata({
    paneId,
    apps,
    resolvedAppIdentifier,
    scenarioIdentifierFromUrl: basePreviewContext.scenarioIdentifierFromUrl,
    shouldPreferExistingApp,
    setAppsState,
    getApp: appService.getApp,
    setStatusMessage,
    onResetForMissingIdentifier: handleResetForMissingIdentifier,
  });
  useAppViewRecording({
    appId: resolvedAppIdentifier,
    appSnapshot: currentApp,
    setAppsState,
    setCurrentApp,
  });
  const previewContext = useMemo(() => resolvePreviewContext({
    activeAppIdentifier,
    previewUrlInput,
    hasCustomPreviewUrl,
    currentApp,
  }), [activeAppIdentifier, currentApp, hasCustomPreviewUrl, previewUrlInput]);

  useEffect(() => {
    setPaneViewState(paneId, { isLogsVisible });
  }, [isLogsVisible, paneId, setPaneViewState]);

  useEffect(() => {
    setPaneViewState(paneId, { isFullView });
  }, [isFullView, paneId, setPaneViewState]);

  useEffect(() => {
    if (!paneViewState || typeof window === 'undefined') {
      return;
    }
    if (persistPaneStateTimerRef.current !== null) {
      window.clearTimeout(persistPaneStateTimerRef.current);
    }

    persistPaneStateTimerRef.current = window.setTimeout(() => {
      persistPaneStateTimerRef.current = null;
      setPersistedPaneViewState(paneId, {
        previewUrl: paneViewState.previewUrl,
        previewUrlInput: paneViewState.previewUrlInput,
        hasCustomPreviewUrl: paneViewState.hasCustomPreviewUrl,
        initialPreviewUrl: paneViewState.initialPreviewUrl,
        isLogsVisible: paneViewState.isLogsVisible,
        isFullView: paneViewState.isFullView,
      });
    }, 500);

    return () => {
      if (persistPaneStateTimerRef.current !== null) {
        window.clearTimeout(persistPaneStateTimerRef.current);
        persistPaneStateTimerRef.current = null;
      }
    };
  }, [paneId, paneViewState, setPersistedPaneViewState]);

  useEffect(() => {
    if (!paneViewState) {
      return;
    }
    setIsLogsVisible((current) => (
      current === paneViewState.isLogsVisible ? current : paneViewState.isLogsVisible
    ));
    setIsFullView((current) => (
      current === paneViewState.isFullView ? current : paneViewState.isFullView
    ));
  }, [paneViewState]);

  useEffect(() => {
    const normalize = (value: string | null): string | null => {
      if (!value) {
        return null;
      }
      const trimmed = value.trim().toLowerCase();
      return trimmed.length > 0 ? trimmed : null;
    };

    const previous = normalize(lastAssignedAppIdentifierRef.current);
    const next = normalize(activeAppIdentifier);
    lastAssignedAppIdentifierRef.current = activeAppIdentifier;

    if (previous === null || previous === next) {
      return;
    }

    // Changing the pane's assigned app should reset stale per-pane URL state so
    // a prior custom/invalid proxy target cannot keep the pane stuck.
    clearNavigationSession();
    resetPaneViewState(paneId);
    resetBridgeState();
    setIsIframeLoading(false);
    setIframeLoadedAt(null);
    setIframeLoadError(null);
    setStatusMessage('Loading app metadata...');
    setPreviewOverlay(null);
    setReportDialogOpen(false);
    resetReportDraftState();
  }, [
    activeAppIdentifier,
    clearNavigationSession,
    paneId,
    resetBridgeState,
    resetPaneViewState,
    resetReportDraftState,
    setPreviewOverlay,
  ]);

  useEffect(() => {
    if (!currentApp) {
      return;
    }

    const { hasPreviewCandidate } = syncPreviewUrl({
      appForPreview: currentApp,
    });
    if (!hasPreviewCandidate) {
      setIsIframeLoading(false);
      setStatusMessage('Preview unavailable for this app (no UI port found).');
      return;
    }

    if (!isRunningStatus(currentApp.status)) {
      setStatusMessage('App is not running. Start it to load preview.');
    } else {
      setStatusMessage(null);
    }
  }, [currentApp, syncPreviewUrl]);

  useEffect(() => {
    if (!previewUrl) {
      setHasActivatedPreview(false);
      return;
    }
    if (shouldLoadPreview) {
      setHasActivatedPreview(true);
    }
  }, [previewUrl, shouldLoadPreview]);

  useEffect(() => {
    setPreviewOverlay(null);
    setIframeLoadError(null);
    setIframeLoadedAt(null);
    setIsIframeLoading(Boolean(previewUrl && shouldLoadPreview));
  }, [previewReloadToken, previewUrl, setPreviewOverlay, shouldLoadPreview]);

  const logsState = useAppLogs({
    app: currentApp,
    appId: currentApp?.id ?? resolvedAppIdentifier,
    active: isLogsVisible,
  });

  const onRefresh = useCallback(() => {
    if (!resolvedAppIdentifier) {
      return;
    }

    const historyTarget = historyIndex >= 0 ? (history[historyIndex] ?? null) : null;
    const refreshTarget = bridgeState.href || historyTarget || previewUrl;

    if (refreshTarget && refreshTarget !== previewUrl) {
      setPreviewUrl(refreshTarget);
    }

    setIsIframeLoading(Boolean(refreshTarget || previewUrl));
    setStatusMessage('Refreshing preview...');
    setPreviewOverlay(null);
    setIframeLoadError(null);
    setIframeLoadedAt(null);
    resetBridgeState();
    setPreviewReloadToken((value) => value + 1);

    appService.getApp(resolvedAppIdentifier)
      .then((fetched) => {
        if (fetched) {
          setCurrentApp(fetched);
        }
      })
      .catch((error) => {
        logger.warn('[preview-pane] Failed to refresh app', error);
      });
  }, [bridgeState.href, history, historyIndex, previewUrl, resolvedAppIdentifier, resetBridgeState, setCurrentApp, setPreviewOverlay, setPreviewUrl]);

  const {
    openPreviewTarget,
    buildUrlSuggestionSections,
    handleOpenScenarioSelector,
    handleOpenPreviewInNewTab: onOpenInNewTab,
  } = usePreviewToolbarSession({
    bridgeHref: bridgeState.href,
    previewUrl,
    history,
    apps,
    openOverlay,
    appOpenMode: 'replace-focused',
    onBeforeOpenScenarioSelector: () => onFocus(paneId),
  });

  const inspector = usePreviewInspector({
    inspectState,
    startInspect,
    stopInspect,
    setInspectTargetIndex,
    shiftInspectTarget,
    requestScreenshot,
    previewUrl,
    currentAppIdentifier: resolvedAppIdentifier,
    iframeRef,
    previewViewRef: paneRef,
    previewViewNode: paneSurfaceNode,
    onCaptureAdd: handleInspectorCaptureAdded,
    onViewReportRequest: handleOpenReportDialog,
  });

  // DOC: scenarios/app-monitor/docs/internal/SEAMS.md#recursive-self-embedding-prevention
  const onIframeLoad = useCallback(() => {
    try {
      const doc = iframeRef.current?.contentDocument;
      if (doc?.querySelector('[data-app-monitor-self]')) {
        setIframeLoadError('Recursive embedding detected');
        if (iframeRef.current) iframeRef.current.src = 'about:blank';
        setIsIframeLoading(false);
        return;
      }
    } catch { /* cross-origin — fine */ }
    setIsIframeLoading(false);
    setIframeLoadedAt(Date.now());
    setIframeLoadError(null);
    setStatusMessage(null);
    setPreviewOverlay(null);
  }, [setPreviewOverlay]);

  const onIframeError = useCallback(() => {
    setIsIframeLoading(false);
    setIframeLoadedAt(null);
    setIframeLoadError('Preview iframe failed to load.');
  }, []);

  usePreviewIframeReadinessFallback({
    iframeRef,
    enabled: isIframeLoading && Boolean(previewUrl) && !iframeLoadError,
    onReady: () => {
      setIsIframeLoading(false);
      setIframeLoadedAt(Date.now());
      setIframeLoadError(null);
      setStatusMessage(null);
    },
  });

  const lifecycleToggleLabels = useMemo(() => ({ start: 'Start app', stop: 'Stop app' }), []);
  const lifecycle = usePreviewAppLifecycle({
    currentApp,
    setStatusMessage,
    failureMessageForAction: (action) => `Unable to ${action} this application. Check logs for details.`,
    toggleLabels: lifecycleToggleLabels,
    restartLabel: 'Restart app',
    onSuccess: async ({ appId: currentAppId, action }) => {
      const refreshed = await appService.getApp(currentAppId);
      if (refreshed) {
        setCurrentApp(refreshed);
      } else if (action === 'stop') {
        setCurrentApp((previous) => (
          previous ? { ...previous, status: 'stopped', updated_at: new Date().toISOString() } : previous
        ));
      }

      if (action === 'stop') {
        setStatusMessage('Application stopped. Start it again to load preview.');
      } else if (action === 'start') {
        setStatusMessage('Application started. Refreshing preview...');
        setPreviewReloadToken((value) => value + 1);
      } else {
        setStatusMessage('Restart command sent. Refreshing preview...');
        setPreviewReloadToken((value) => value + 1);
      }
    },
  });

  const scenarioActionIdentifier = resolvedAppIdentifier;

  const handleOpenDetails = useCallback(() => {
    setIsDetailsOpen(true);
  }, []);

  const handleToggleApp = useCallback(() => {
    if (currentApp) {
      void lifecycle.handleToggleCurrentApp();
      return;
    }
    if (scenarioActionIdentifier) {
      void lifecycle.runAction(scenarioActionIdentifier, 'start');
    }
  }, [currentApp, lifecycle, scenarioActionIdentifier]);

  const handleRestartApp = useCallback(() => {
    if (currentApp) {
      void lifecycle.handleRestartCurrentApp();
      return;
    }
    if (scenarioActionIdentifier) {
      void lifecycle.runAction(scenarioActionIdentifier, 'restart');
    }
  }, [currentApp, lifecycle, scenarioActionIdentifier]);

  const handleToggleLogs = useCallback(() => {
    setIsLogsVisible((value) => !value);
  }, []);

  const handleToggleFullView = useCallback(() => {
    setIsFullView((value) => !value);
  }, []);

  const paneActions = useMemo(() => (
    <>
      {isArrangeMode && !isFullView && !isSmallScreen && (
        <button
          type="button"
          className={clsx('preview-toolbar__icon-btn', 'preview-toolbar__icon-btn--secondary')}
          onPointerDown={(event) => onArrangeDragStart(paneId, event)}
          aria-label="Drag pane"
          title="Drag pane"
        >
          <GripVertical size={18} aria-hidden />
        </button>
      )}
      {canRemove && !isFullView && (
        <button
          type="button"
          className={clsx('preview-toolbar__icon-btn', 'preview-toolbar__icon-btn--danger')}
          onClick={() => onRemove(paneId)}
          aria-label="Remove pane"
          title="Remove pane"
        >
          <Trash2 size={18} aria-hidden />
        </button>
      )}
    </>
  ), [isArrangeMode, isFullView, isSmallScreen, canRemove, onArrangeDragStart, onRemove, paneId]);

  const isAppRunning = lifecycle.isAppRunning;
  const toggleActionLabel = lifecycle.toggleActionLabel;
  const restartActionLabel = lifecycle.restartActionLabel;
  const actionInProgress = lifecycle.actionInProgress;
  const {
    diagnostics,
    diagnosticsLoading,
    diagnosticsError,
    lighthouseHistory,
    lighthouseLoading,
    lighthouseError,
    completeness,
    completenessLoading,
    completenessError,
    proxyMetadata,
    refetchDiagnostics,
    refetchLighthouse,
    refetchCompleteness,
  } = useAppInsights(
    currentApp?.id ?? resolvedAppIdentifier ?? null,
    { preload: isDetailsOpen },
  );
  const modalFallbackApp = useMemo(() => {
    if (!resolvedAppIdentifier) {
      return null;
    }
    return locateAppByIdentifier(apps, resolvedAppIdentifier);
  }, [resolvedAppIdentifier, apps]);
  const appForModal = currentApp ?? modalFallbackApp;
  const hasScenarioContext = previewContext.hasScenarioContext;

  return (
    <div
      className={clsx(
        'preview-pane',
        isFocused && 'preview-pane--focused',
        isFullView && 'preview-pane--full-view',
        isBeingDragged && 'preview-pane--dragging',
      )}
      data-preview-pane-id={paneId}
      onMouseDown={() => onFocus(paneId)}
      aria-label={`Preview pane ${paneId}`}
      ref={setPaneSurfaceRef}
    >
      <DeviceVisionFilterDefs />
      <AppPreviewToolbar
        canGoBack={canGoBack}
        canGoForward={canGoForward}
        onGoBack={handleGoBack}
        onGoForward={handleGoForward}
        onRefresh={onRefresh}
        isRefreshing={metadataLoadingFromHydration || isIframeLoading}
        onOpenDetails={handleOpenDetails}
        previewUrlInput={previewUrlInput}
        onPreviewUrlInputChange={handleUrlInputChange}
        onPreviewUrlInputBlur={handleUrlInputBlur}
        onPreviewUrlInputKeyDown={handleUrlInputKeyDown}
        onOpenInNewTab={onOpenInNewTab}
        openPreviewTarget={openPreviewTarget}
        urlStatusClass={lifecycle.urlStatusClass}
        urlStatusTitle={statusMessage ?? lifecycle.appStatusLabel}
        hasDetailsWarning={false}
        hasCurrentApp={hasScenarioContext}
        isAppRunning={isAppRunning}
        pendingAction={lifecycle.pendingAction}
        actionInProgress={actionInProgress}
        toggleActionLabel={toggleActionLabel}
        onToggleApp={handleToggleApp}
        restartActionLabel={restartActionLabel}
        onRestartApp={handleRestartApp}
        onToggleLogs={handleToggleLogs}
        areLogsVisible={isLogsVisible}
        onReportIssue={handleOpenReportDialog}
        appStatusLabel={lifecycle.appStatusLabel}
        isFullView={isFullView}
        onToggleFullView={handleToggleFullView}
        isDeviceEmulationActive={isDeviceEmulationActive}
        onToggleDeviceEmulation={toggleDeviceEmulation}
        canInspect={inspectState.supported}
        isInspecting={inspectState.active}
        onToggleInspect={inspector.handleToggleInspectMode}
        menuPortalContainer={paneSurfaceNode}
        canOpenTabsOverlay={isFullView}
        previewInteractionSignal={previewReloadToken}
        issueCaptureCount={stagedCaptureCount}
        developerActionCapabilities={previewContext.developerActions}
        showDetailsButton={true}
        showLifecycleMenu={!isSmallScreen}
        showDevMenu={true}
        rightInlineActions={paneActions}
        buildUrlSuggestionSections={buildUrlSuggestionSections}
        onSelectUrlSuggestion={applyPreviewUrlValue}
        onOpenScenarioSelector={handleOpenScenarioSelector}
        scenarioSelectorLabel="Replace this pane from scenarios"
      />

      {isDeviceEmulationActive && !isLogsVisible && (
        <div className="preview-pane__emulation-toolbar-wrap">
          <DeviceEmulationToolbar {...deviceToolbar} />
        </div>
      )}

      <ErrorBoundary fallback={SectionErrorFallback}>
        <PreviewInspectorPanel
          inspectState={inspectState}
          previewUrl={previewUrl}
          inspector={inspector}
        />
      </ErrorBoundary>

      <div className="preview-pane__body">
        {isLogsVisible ? (
          <AppLogsPanel
            app={currentApp}
            onClose={() => setIsLogsVisible(false)}
            {...logsState}
          />
        ) : previewUrl ? (
          <div
            className={clsx(
              'preview-pane__iframe-shell',
              useDeviceViewport && 'preview-pane__iframe-shell--emulated',
            )}
            ref={setPreviewContainerRef}
          >
            {shouldLoadPreview ? (
              useDeviceViewport ? (
                <DeviceEmulationViewport {...deviceViewport}>
                  <iframe
                    key={previewReloadToken}
                    ref={iframeRef}
                    src={previewUrl}
                    title={`${currentApp?.name ?? 'Application'} preview pane`}
                    className="preview-pane__iframe"
                    loading="eager"
                    allow={PREVIEW_IFRAME_ALLOW}
                    onLoad={onIframeLoad}
                    onError={onIframeError}
                  />
                </DeviceEmulationViewport>
              ) : (
                <div
                  className={clsx(
                    'preview-pane__iframe-scale',
                    standardPreviewZoom !== 1 && 'preview-pane__iframe-scale--zoomed',
                    isDeviceEmulationActive && `device-emulation-viewport__scheme--${deviceViewport.colorScheme}`,
                  )}
                  style={standardPreviewStyle}
                >
                  <div
                    className={clsx(
                      'preview-pane__iframe-scale-inner',
                      isDeviceEmulationActive && `device-emulation-viewport__vision--${deviceViewport.vision}`,
                    )}
                  >
                    <iframe
                      key={previewReloadToken}
                      ref={iframeRef}
                      src={previewUrl}
                      title={`${currentApp?.name ?? 'Application'} preview pane`}
                      className="preview-pane__iframe"
                      loading="eager"
                      allow={PREVIEW_IFRAME_ALLOW}
                      onLoad={onIframeLoad}
                      onError={onIframeError}
                    />
                  </div>
                </div>
              )
            ) : (
              <div className="preview-pane__empty" role="status">
                Preview will load when this pane is visible.
              </div>
            )}
            {fallbackState && <PreviewFallbackState state={fallbackState} variant="overlay" />}
          </div>
        ) : (
          fallbackState ? (
            <PreviewFallbackState state={fallbackState} variant="panel" />
          ) : (
            <div className="preview-pane__empty" role="status">
              {statusMessage ?? 'Select an app to start this pane.'}
            </div>
          )
        )}
      </div>

      {isDetailsOpen && appForModal && (
        <AppModal
          app={appForModal}
          isOpen={isDetailsOpen}
          onClose={() => setIsDetailsOpen(false)}
          onAction={async (currentAppId, action) => {
            await lifecycle.runAction(currentAppId, action);
          }}
          onViewLogs={() => {
            setIsLogsVisible(true);
            setIsDetailsOpen(false);
          }}
          proxyMetadata={proxyMetadata}
          previewUrl={previewUrl}
          preloadedDiagnostics={diagnostics}
          diagnosticsLoading={diagnosticsLoading}
          diagnosticsError={diagnosticsError}
          onRefetchDiagnostics={refetchDiagnostics}
          preloadedLighthouseHistory={lighthouseHistory}
          lighthouseLoading={lighthouseLoading}
          lighthouseError={lighthouseError}
          onRefetchLighthouse={refetchLighthouse}
          preloadedCompleteness={completeness}
          completenessLoading={completenessLoading}
          completenessError={completenessError}
          onRefetchCompleteness={refetchCompleteness}
        />
      )}

      {reportDialogOpen && (
        <ErrorBoundary fallback={SectionErrorFallback}>
          <ReportIssueDialog
            isOpen={reportDialogOpen}
            onClose={() => setReportDialogOpen(false)}
            appId={currentApp?.id ?? resolvedAppIdentifier ?? undefined}
            app={currentApp}
            activePreviewUrl={openPreviewTarget || null}
            canCaptureScreenshot={canCaptureScreenshot}
            previewContainerRef={previewContainerRef}
            iframeRef={iframeRef}
            isPreviewSameOrigin={isPreviewSameOrigin}
            bridgeSupportsScreenshot={bridgeSupportsScreenshot}
            requestScreenshot={requestScreenshot}
            bridgeState={bridgeState}
            logState={logState}
            configureLogs={configureLogs}
            getRecentLogs={getRecentLogs}
            requestLogBatch={requestLogBatch}
            networkState={networkState}
            configureNetwork={configureNetwork}
            getRecentNetworkEvents={getRecentNetworkEvents}
            requestNetworkBatch={requestNetworkBatch}
            bridgeCompliance={bridgeCompliance}
            elementCaptures={reportElementCaptures}
            onElementCaptureNoteChange={handleElementCaptureNoteChange}
            onElementCaptureRemove={handleRemoveElementCapture}
            onElementCapturesReset={handleResetElementCaptures}
            onPrimaryCaptureDraftChange={setHasPrimaryCaptureDraft}
          />
        </ErrorBoundary>
      )}
    </div>
  );
}

const PreviewPane = memo(function PreviewPane(props: PreviewPaneProps) {
  return (
    <Profiler id="PreviewPane" onRender={onProfilerRender}>
      <PreviewPaneImpl {...props} />
    </Profiler>
  );
});

export default PreviewPane;
