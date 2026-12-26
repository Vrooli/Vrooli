import { usePhoneInstall } from "./components/usePhoneInstall";
// DOC: docs/concepts/ARCHITECTURE.md#system-layers
import { lazy, Profiler, Suspense, useEffect, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { useActionQuery } from "./lib/actionQueries";
import { useTranslation } from "react-i18next";
import { useNavigate } from "react-router-dom";
import { fetchHealth } from "./api/health";
import { HEALTH_RETRY_COUNT, HEALTH_RETRY_DELAY_MS } from "./consts/config";
import { HandednessProvider } from "@vrooli/react-component-library/useHandedness";
import ErrorBoundary from "./components/AppErrorBoundary";
import { useWorkspaceStore } from "./stores/useWorkspaceStore";
import {
  audioUnavailableBanner,
  connectionBanner,
} from "./components/banners/descriptors";
import type { MaybeBanner } from "./components/banners/types";
import { useCapabilities } from "./hooks/useCapabilities";
import { onProfilerRender } from "./lib/profiler";
import { useAppViewport } from "./hooks/useAppViewport";
import LaunchScreen from "./components/LaunchScreen";
import ContextCompactionSheet from "./components/ContextCompactionSheet";
import { parseApprovalsDeepLink, useApprovalsStore } from "./stores/useApprovalsStore";
import { parseFilePreviewDeepLink, stripFilePreviewDeepLink, useFilePreviewDeepLinkStore } from "./stores/useFilePreviewDeepLinkStore";

const DesktopFleet = lazy(() => import("./features/desktop/DesktopFleet"));
const Workspace = lazy(() => import("./components/Workspace"));
const PageIdentityTool = lazy(() => import("./features/page-identity/PageIdentityTool").then((module) => ({ default: module.PageIdentityTool })));

export default function App() {
  // Approvals deep link: web-console has NO router, so a push/chat link that
  // should land on one decision is parsed from the boot URL into the store once.
  // Workspace consumes the intent (open the inbox + select the decision) with
  // the same deferred-intent discipline it uses for a reopened session. We strip
  // the query afterward so a refresh does not reopen the inbox.
  const requestApprovalsOpen = useApprovalsStore((state) => state.requestOpen);
  const requestFilePreview = useFilePreviewDeepLinkStore((state) => state.request);
  const navigate = useNavigate();
  useEffect(() => {
    if (typeof window === "undefined") return;
    if (!new URLSearchParams(window.location.search).has("google_oauth")) return;
    navigate({ pathname: "/settings/integrations", search: window.location.search }, { replace: true });
  }, [navigate]);

  useEffect(() => {
    if (typeof window === "undefined") return;
    const link = parseApprovalsDeepLink(window.location.search);
    const filePath = parseFilePreviewDeepLink(window.location.search, window.location.hash);
    const hasFileParam = new URLSearchParams(window.location.search).has("file");
    if (!link.open && !hasFileParam) return;
    if (link.open) requestApprovalsOpen(link.decisionId);
    if (filePath) requestFilePreview(filePath);
    try {
      const url = new URL(window.location.href);
      if (link.open) {
        for (const key of ["approval", "decision", "authorization", "run", "approvals"]) url.searchParams.delete(key);
      }
      const nextUrl = hasFileParam ? stripFilePreviewDeepLink(url.href) : `${url.pathname}${url.search}${url.hash}`;
      window.history.replaceState({}, "", nextUrl);
    } catch { /* non-fatal: the intent is already recorded */ }
  }, [requestApprovalsOpen, requestFilePreview]);

  // Size the canvas during health/chunk loading too. Workspace hydration and
  // terminal followers consume this same keyboard state after they mount.
  const setKeyboardOpen = useWorkspaceStore((state) => state.setKeyboardOpen);
  useAppViewport({ onKeyboardChange: setKeyboardOpen });
  // A hidden page has no keyboard on screen. A phone that locked or was
  // backgrounded with its keyboard up would otherwise leave the leader's
  // declared state stuck at open until the socket closed.
  useEffect(() => {
    const onVisibilityChange = () => { if (document.visibilityState === "hidden") setKeyboardOpen(false); };
    document.addEventListener("visibilitychange", onVisibilityChange);
    return () => { document.removeEventListener("visibilitychange", onVisibilityChange); };
  }, [setKeyboardOpen]);
  const handedness = useWorkspaceStore((state) => state.handedness);
  const audioIntent = useWorkspaceStore((state) => state.audioIntent);
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [dismissed, setDismissed] = useState(false);
  const [pageIdentityMode, setPageIdentityMode] = useState(() => typeof window !== "undefined" && new URLSearchParams(window.location.search).get("ux") === "page-identity");
  useEffect(() => {
    const syncMode = () => { setPageIdentityMode(new URLSearchParams(window.location.search).get("ux") === "page-identity"); };
    window.addEventListener("popstate", syncMode);
    return () => { window.removeEventListener("popstate", syncMode); };
  }, []);
  const healthQuery = useActionQuery({
    queryKey: ["health"],
    queryFn: fetchHealth,
    retry: HEALTH_RETRY_COUNT,
    retryDelay: HEALTH_RETRY_DELAY_MS,
    meta: { operation: "web_console.health.check" },
    // Keep polling so banner auto-clears when connection recovers
	refetchInterval: (query) => query.state.status === "error" ? 10 * 1000 : false,
  });
  useEffect(() => {
    if (healthQuery.isSuccess && !performance.getEntriesByName("app-interactive").length) performance.mark("app-interactive");
  }, [healthQuery.isSuccess]);
  const capabilitiesQuery = useCapabilities();
  const { isLoading, error, isFetching } = healthQuery;

  const audioCapability = capabilitiesQuery.data?.capabilities.find((capability) => capability.id === "audio-tools");
  // The API's own `message` rides along: it covers every reason code, including
  // the ones the UI has no bespoke copy for.
  //
  // Gated on `audioIntent`: this is a *standing* condition, not an event.
  // Raising it on load told every reader, on every open, about an
  // optional feature none of them had asked for — and because the
  // condition outlives the dismissal, closing it only revealed the next
  // notice for the same fact. Until something in this session actually
  // reaches for audio, the state stays where a status belongs: the mic
  // button's own appearance and the capability list in Settings.
  const audioUnavailable = !audioIntent
    ? null
    : capabilitiesQuery.error
      ? { reason: "discovery_failed" }
      : audioCapability?.status === "unavailable"
        ? {
            reason: audioCapability.reasonCode || "scenario_not_running",
            message: audioCapability.message,
          }
        : null;

  // Reset dismissed state when connection recovers or drops again
  const showBanner = !!error && !dismissed;
  const leavePageIdentity = () => {
    const url = new URL(window.location.href);
    url.searchParams.delete("ux");
    window.history.replaceState({}, "", `${url.pathname}${url.search}${url.hash}`);
    setPageIdentityMode(false);
  };

  /**
   * App-level notices are handed to Workspace rather than rendered here.
   * Two stacked banner surfaces meant two safe-area owners — App reserved the
   * notch and told Workspace to skip it via a `topSafeAreaReserved` prop — and
   * nothing arbitrated between them. One region, one owner, one arbitration.
   */
  const install = usePhoneInstall();
  const appBanners: MaybeBanner[] = [
    install.banner,
    showBanner &&
      connectionBanner(t, {
        retrying: isFetching,
        onRetry: () => {
          setDismissed(false);
          void queryClient.invalidateQueries({ queryKey: ["health"] });
        },
        onDismiss: () => { setDismissed(true); },
      }),
    audioUnavailableBanner(t, audioUnavailable),
  ];

  return (
    // The reach-side preference is published once, at the root, so every
    // anchored surface below resolves the same answer. Writing direction is
    // applied on top of it by the library and is not this setting's concern.
    <HandednessProvider value={handedness}>
    <ErrorBoundary region="app">
      {install.guide}
      {/* Keep the installed app's edge sample independent of sheets and header layout. */}
      <div className="wc-ios-status-sample" aria-hidden="true" />

      {/* Always render workspace — even during initial load or error */}
      <Suspense fallback={<LaunchScreen />}>
        {window.location.pathname === "/desktops" ? <DesktopFleet /> : pageIdentityMode ? (
          <PageIdentityTool onClose={leavePageIdentity} />
        ) : isLoading ? (
          <LaunchScreen />
        ) : (
          <Profiler id="Workspace" onRender={onProfilerRender}>
            <Workspace appBanners={appBanners} />
          </Profiler>
        )}
      </Suspense>
      <ContextCompactionSheet />
    </ErrorBoundary>
    </HandednessProvider>
  );
}
