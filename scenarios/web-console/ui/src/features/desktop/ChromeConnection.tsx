import { useCallback, useEffect, useRef, useState } from "react";
import { AppWindow, Globe, Loader2, MoreHorizontal, RefreshCw, RotateCw, ShieldCheck, Trash2, X } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { SwipeActions } from "@vrooli/react-component-library/SwipeActions/1";
import { Menu as RclMenu, MenuContent, MenuItem, MenuSeparator, MenuTrigger } from "@vrooli/react-component-library/Menu/2";
import { useTranslation } from "react-i18next";
import { APIError } from "../../lib/errors";
import { browserAccess, browserAccessChanged } from "../../api/browserAccess";
import { authenticatedLocalFetch } from "../../api/client";
import { copyText } from "../../lib/clipboard";
import { resolveLocalUiUrl } from "../../lib/localUiUrl";
import { sessionPath, withSidePane } from "../../lib/workspaceRoutes";
import { ChromeArt } from "../../../../../device-control/extension-client/ChromeArt";
import { ChromeAgentPrompt, ChromeAgentTabs, ChromeChooser, ChromeInstall, ChromeShare, ChromeTimer } from "../../../../../device-control/extension-client/ChromeGuide";
import { bundledVersion, needsUpdate, checkChromeRequest, detectBridge } from "../../../../../device-control/extension-client/bridge";
import { chromeHosts, chromePending, requestChromeReload, chromeTabs, type ChromeHost, type ChromeTabEntry, offerChromeRegistration, prepareBridge } from "./chromeBridge";
import { useHandoffRequestStore } from "../../stores/useHandoffRequestStore";
import { discoverRunBrowser } from "./RunBrowserTarget";
import type { BrowserPaneSession } from "./BrowserPane";


// Only named, fixed destinations may be requested by a conversation link.
export const googleCloud = "https://console.cloud.google.com/auth/overview";

const preferenceKey = "web-console.chromeHost";
function rememberHost(id: string) {
  try {
    if (id) localStorage.setItem(preferenceKey, id);
    else localStorage.removeItem(preferenceKey);
  } catch { /* Storage may be disabled. */ }
}
function uniqueHosts(hosts: ChromeHost[]) {
  const byLabel = new Map<string, ChromeHost>();
  for (const host of hosts) {
    const key = host.label.trim().toLowerCase();
    const previous = byLabel.get(key);
    if (!previous || (!previous.online && host.online)) byLabel.set(key, host);
  }
  return [...byLabel.values()];
}

// A compact row for the registered-browser actions menu.
const compactItem = "!min-h-9 !grid-cols-[minmax(0,1fr)_auto] !gap-2 !px-2 !py-1.5";

// A favicon the web page can load for an arbitrary site. Chrome's own
// chrome://favicon is unavailable here, so resolve through the public service
// and fall back to a neutral glyph if it fails.
function tabFavicon(url: string) {
  try { return `https://www.google.com/s2/favicons?sz=64&domain=${encodeURIComponent(new URL(url).hostname)}`; }
  catch { return ""; }
}

const tabRowClass = "flex min-w-0 flex-1 items-center gap-3 rounded-xl border border-wc-default bg-wc-surface-raised px-3 py-2.5 text-left transition-colors hover:border-wc-accent/60 hover:bg-wc-surface-base disabled:opacity-60 disabled:hover:border-wc-default disabled:hover:bg-wc-surface-raised";

// One open tab the owner can connect or close. Shows the site icon, the page
// title and the address, so the choice is a real tab and not a bare button.
function ChromeTabRow({ tab, disabled = false, onPick, onClose, closeLabel, swipeLabel, testId }: {
  tab: ChromeTabEntry;
  disabled?: boolean;
  onPick?: () => void;
  onClose?: () => void;
  closeLabel?: string;
  swipeLabel?: string;
  testId?: string;
}) {
  const [broken, setBroken] = useState(false);
  const [swipeOpen, setSwipeOpen] = useState(false);
  const closeText = closeLabel || "Close tab";
  const icon = tab.fav_icon || tabFavicon(tab.url);
  const content = <>
    <span className="grid size-6 shrink-0 place-items-center overflow-hidden rounded-md border border-wc-default bg-wc-surface-base" aria-hidden="true">
      {broken || !icon ? <Globe className="size-3.5 text-wc-text-muted" />
        : <img src={icon} alt="" className="size-4" loading="lazy" onError={() => setBroken(true)} />}
    </span>
    <span className="grid min-w-0 flex-1 gap-0.5">
      <span className="truncate text-sm font-medium text-wc-text-primary">{tab.title || tab.url}</span>
      <span className="truncate text-xs text-wc-text-muted">{tab.url}</span>
    </span>
  </>;
  const row = <div className="flex min-w-0 items-stretch gap-1">
    {onPick ? (
      <button type="button" disabled={disabled} aria-label={tab.title || tab.url} onClick={onPick} className={tabRowClass}>
        {content}
      </button>
    ) : (
      <span className={tabRowClass.replace("hover:border-wc-accent/60 ", "").replace("hover:bg-wc-surface-base ", "")}>{content}</span>
    )}
    {onClose && <IconButton type="button" size="sm" shape="rounded" surface="ghost" disabled={disabled}
      aria-label={closeText} title={closeText} onClick={onClose} data-testid={testId ? `${testId}-close` : undefined}>
      <X className="size-4" aria-hidden />
    </IconButton>}
  </div>;
  return <li>
    {onClose ? <SwipeActions
      testId={testId}
      actions={[{ id: "close", label: closeText, icon: <X className="size-4" aria-hidden />, tone: "destructive", onSelect: onClose }]}
      actionLabels="hidden" releaseMode="rest"
      label={swipeLabel}
      open={swipeOpen}
      onOpenChange={setSwipeOpen}
      disabled={disabled}
      className="rounded-xl"
    >{row}</SwipeActions> : row}
  </li>;
}

type Stage = "idle" | "checking" | "review" | "install" | "waiting" | "expired" | "failed" | "inactive" | "register" | "busy" | "denied" | "remote" | "enable-agent-tabs" | "existing-waiting" | "existing-problem" | "pending";
type ChromeIntent = "agent-tab" | "existing" | "google-cloud";
type PendingAction = "agent-tab" | "existing" | "google-cloud" | "new-tab";


export function ChromeConnection({ autoStart, sessionId, onConnected, onStudioTarget, disabled, inventoryRestricted, mode = "compact" }: {
  autoStart?: boolean;
  sessionId: string;
  onConnected: (session: BrowserPaneSession) => void;
  onStudioTarget?: (id: string) => void;
  disabled: boolean;
  inventoryRestricted?: boolean;
  mode?: "compact" | "connect";
}) {
  const { t: translate } = useTranslation();
  const t = (key: string, values?: Record<string, unknown>) => (translate as (k: string, v?: Record<string, unknown>) => string)("chromeConnection." + key, values);
  const destination = new URLSearchParams(location.search).get("chromeStart");
  const forGoogle = destination === "google-cloud";
  const forSetup = autoStart && destination === "install";
  const agentTab = forGoogle ? googleCloud : "/chrome-tab.html";
  const [remoteStatus, setRemoteStatus] = useState("remote");
  const [hosts, setHosts] = useState<ChromeHost[]>([]);
  const [selected, setSelected] = useState(() => {
    try { return localStorage.getItem(preferenceKey) ?? ""; } catch { return ""; }
  });
  const hostChoices = uniqueHosts(hosts);
  const host = hostChoices.find(item => item.id === selected) ?? hostChoices.find(item => item.online) ?? hostChoices[0];
  const [confirmForget, setConfirmForget] = useState(false);
  const [pending, setPending] = useState(false);
  const [reloading, setReloading] = useState(false);
  const [remoteTabs, setRemoteTabs] = useState<ChromeTabEntry[]>([]);
  const [selectedTab, setSelectedTab] = useState<ChromeTabEntry>();
  const [closingTab, setClosingTab] = useState<number>();
  const [tabError, setTabError] = useState(false);
  const [stage, setStage] = useState<Stage>("idle");
  const [existingIssue, setExistingIssue] = useState<"inactive" | "failed" | "unavailable">("failed");
  const [remoteAction, setRemoteAction] = useState<"existing" | "new-tab" | "google-cloud" | "agent-tab">();
  // True while the owner picks a tab the registered host enumerated remotely;
  // the local extension popup path leaves it false and keeps its own steps.
  const [remoteExisting, setRemoteExisting] = useState(false);
  // The owner's own live view of the tab they shared: Device Control minted a
  // one-time studio share, so Web Console shows it inline with no agent run.
  const [studioTarget, setStudioTarget] = useState<string>();
  const [pendingAction, setPendingAction] = useState<PendingAction>();
  const [pendingReady, setPendingReady] = useState(false);
  const intent = useRef<ChromeIntent>();
  const autoIntent = useRef<ChromeIntent>();
  const [update, setUpdate] = useState(false);
  const [folder, setFolder] = useState<string>();
  const [storeUrl, setStoreUrl] = useState<string>();
  const [copied, setCopied] = useState<string>();
  const [localUrl, setLocalUrl] = useState<string>();
  const [until, setUntil] = useState(0);
  const recovered = useRef(false);
  const controller = useRef<AbortController>();
  const connected = useRef(onConnected);
  connected.current = onConnected;
  useEffect(() => () => controller.current?.abort(), [sessionId]);
  const poll = useCallback((signal: AbortSignal, result: number, expire: () => void) => {
    let timer: number | undefined;
    signal.addEventListener("abort", () => { window.clearTimeout(timer); }, { once: true });
    const check = async () => {
      const next = await discoverRunBrowser(sessionId, signal).catch(() => undefined);
      if (signal.aborted) return;
      if (next?.mode === "user-attached") { connected.current(next); return; }
      if (Date.now() >= result) { expire(); return; }
      timer = window.setTimeout(() => { void check(); }, document.hidden ? 4000 : 1500);
    };
    void check();
  }, [sessionId]);

  const canCloseTabs = Boolean(host?.capabilities?.includes("close-tabs"));
  const closeTab = async (tab: ChromeTabEntry) => {
    if (!host || pending || closingTab !== undefined) return;
    const attempt = new AbortController();
    setClosingTab(tab.id);
    setTabError(false);
    try {
      const response = await chromeHosts(attempt.signal, {
        host_id: host.id, web_console_session_id: sessionId, destination: "close-tab", tab_id: tab.id,
      });
      if (!response.ok) { setTabError(true); return; }
      setRemoteTabs(items => items.filter(item => item.id !== tab.id));
      setSelectedTab(current => current?.id === tab.id ? undefined : current);
    } catch {
      setTabError(true);
    } finally {
      setClosingTab(undefined);
    }
  };
  const hostAction = async (action: "forget" | "existing" | "new-tab" | "google-cloud" | "agent-tab" | "share-tab", targetHost = host, tabId?: number) => {
    if (!targetHost || pending) return;
    controller.current?.abort();
    const attempt = new AbortController();
    controller.current = attempt;
    const { signal } = attempt;
    setConfirmForget(false);
    setPending(true);
    if (action !== "forget") setRemoteAction(action === "share-tab" ? "existing" : action);
    const finish = (status: string) => {
      setRemoteStatus(status);
      setPending(false);
    };
    try {
      const response = await chromeHosts(signal, action === "forget" ? { host_id: targetHost.id } :
        { host_id: targetHost.id, web_console_session_id: sessionId, destination: action, ...(tabId ? { tab_id: tabId } : {}) });
      signal.throwIfAborted();
      if ([401, 403].includes(response.status)) { finish("owner"); return; }
      if (response.status === 409 || response.status === 410) {
        const failure = await response.clone().json().catch(() => null) as { error?: string; code?: string } | null;
        if (failure?.error === "chrome_opt_in_required") {
          setPending(false);
          setStage("enable-agent-tabs");
          return;
        }
        if (response.status === 410 || failure?.code === "browser_run_not_active") { finish("inactive"); return; }
        if (failure?.code === "browser_pairing_unavailable") { finish("browserUnavailable"); return; }
        finish("busy"); return;
      }
      if (!response.ok) { finish("failed"); return; }
      if (action === "forget") {
        setHosts(items => items.filter(item => item.id !== targetHost.id));
        if (selected === targetHost.id) {
          setSelected("");
          rememberHost("");
        }
        finish("forgotten"); return;
      }
      const { expires_at, pending: isPending, studio_target_id } = await response.json() as { expires_at?: unknown; pending?: unknown; studio_target_id?: unknown };
      const expires = typeof expires_at === "string" ? Date.parse(expires_at) : NaN;
      signal.throwIfAborted();
      if (!Number.isFinite(expires)) { finish("failed"); return; }
      rememberHost(targetHost.id);
      setSelected(targetHost.id);
      setUntil(expires);
      if (action === "existing") {
        // A registered host answers an existing-tab request with its open tabs;
        // show the remote picker instead of the local Chrome popup steps. Clear
        // pending so the owner can pick; each pick re-arms it for share-tab.
        setPendingAction(undefined);
        setPendingReady(false);
        setRemoteExisting(true);
        setStage("existing-waiting");
        finish("remote");
        return;
      }
      if (action === "share-tab") {
        // The owner picked one tab. Device Control minted a one-time studio
        // share, so the owner opens a live view of their own tab at once; an
        // agent is never required to connect first.
        if (typeof studio_target_id === "string" && /^[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}$/i.test(studio_target_id)) {
          setStudioTarget(studio_target_id);
        }
        setPendingAction("existing");
        setPendingReady(false);
        setStage("pending");
        finish("pending");
        return;
      }
      if (isPending === true) {
        setPendingAction(action);
        setPendingReady(false);
        setStage("pending");
        finish("pending");
        return;
      }
      setPendingAction(undefined);
      setPendingReady(false);
      setRemoteStatus("approve");
      poll(signal, expires, () => { finish("expired"); });
    } catch { if (!signal.aborted) finish("failed"); }
  };
  useEffect(() => {
    if (stage !== "pending" || disabled || !pendingAction) return;
    const attempt = controller.current;
    if (!attempt) return;
    const { signal } = attempt;
    let stopped = false;
    let timer: number | undefined;
    const check = async () => {
      if (stopped) return;
      const pending = await chromePending(sessionId, signal).catch(() => undefined);
      if (stopped) return;
      if (pending?.pending) setPendingReady(true);
      const next = await discoverRunBrowser(sessionId, signal).catch(() => undefined);
      if (stopped) return;
      if (next?.mode === "user-attached") { connected.current(next); return; }
      if (until > 0 && Date.now() >= until) {
        setPendingAction(undefined);
        setPendingReady(false);
        // A remote picker share that times out goes back to a clear retry, not
        // an empty panel the owner cannot act on.
        if (remoteExisting) { setExistingIssue("failed"); setStage("existing-problem"); }
        else setStage("idle");
        return;
      }
      timer = window.setTimeout(() => { void check(); }, document.hidden ? 12000 : 4000);
    };
    void check();
    return () => { stopped = true; window.clearTimeout(timer); };
  }, [stage, sessionId, pendingAction, disabled, until, remoteExisting]);
  // While the owner chooses an existing tab, poll the tab list Chrome reported
  // so they can connect one directly from Web Console without the popup. If the
  // host never answers within the request window, fall back to a clear problem.
  useEffect(() => {
    if (stage !== "existing-waiting" || disabled || !remoteExisting) { setRemoteTabs([]); return; }
    let stopped = false;
    let sawTabs = false;
    let timer: number | undefined;
    const check = async () => {
      if (stopped) return;
      const attempt = new AbortController();
      const tabs = await chromeTabs(sessionId, attempt.signal).catch(() => undefined);
      if (stopped) return;
      if (tabs) { setRemoteTabs(tabs); if (tabs.length > 0) sawTabs = true; }
      if (!sawTabs && until > 0 && Date.now() >= until) {
        setExistingIssue("failed");
        setStage("existing-problem");
        return;
      }
      timer = window.setTimeout(() => { void check(); }, document.hidden ? 6000 : 3000);
    };
    void check();
    return () => { stopped = true; window.clearTimeout(timer); };
  }, [stage, sessionId, disabled, until, remoteExisting]);
  const reloadHost = async () => {
    if (!host || pending || reloading) return;
    const attempt = new AbortController();
    controller.current = attempt;
    setReloading(true);
    try {
      const result = await requestChromeReload(attempt.signal, host, () => window.confirm(t("confirmStopReload", { host: host.label })));
      if (attempt.signal.aborted) return;
      if (result.status === "reloaded") {
        setHosts(items => items.map(item => item.id === host.id ? result.host : item));
      }
      setRemoteStatus(result.status);
    } catch {
      if (!attempt.signal.aborted) setRemoteStatus("failed");
    } finally {
      if (!attempt.signal.aborted) setReloading(false);
    }
  };
  const start = useCallback(async (reuseTab = false, installed?: Awaited<ReturnType<typeof detectBridge>>) => {
    controller.current?.abort();
    const attempt = new AbortController();
    controller.current = attempt;
    const { signal } = attempt;
    const chosenIntent = intent.current;
    const googleIntent = forGoogle || chosenIntent === "google-cloud";
    if (!reuseTab) recovered.current = false;
    setStage("checking");
    setUpdate(false);
    setFolder(undefined);
    setStoreUrl(undefined);
    setCopied(undefined);
    setPending(false);
    setPendingAction(undefined);
    setPendingReady(false);
    setConfirmForget(false);
    setHosts([]);
    setLocalUrl(undefined);
    setRemoteExisting(false);
    setStudioTarget(undefined);
    try {
      // Only the extension handshake needs a local browser.
      let status = "remote";
      const current = await discoverRunBrowser(sessionId, signal).catch((error: unknown) => {
        status = error instanceof APIError && [401, 403].includes(error.status) ? "owner" : "lookupFailed";
        return undefined;
      });
      signal.throwIfAborted();
      if (current?.mode === "user-attached") { connected.current(current); return; }
      const local = ["localhost", "127.0.0.1"].includes(location.hostname) && window.top === window;
      const bridge = local ? installed || await detectBridge() : undefined;
      signal.throwIfAborted();
      if (bridge && (installed || forSetup)) {
        // Returning from setup must not compete with an approval waiting
        // in Messages. Only the owner's decision may prepare that pairing.
        const access = await browserAccess(sessionId, signal, { action: "check" });
        signal.throwIfAborted();
        if (access.status === 200) {
          setStage("review");
          browserAccessChanged(sessionId);
          return;
        }
        if (access.status === 204 && forSetup) {
          setStage("expired");
          return;
        }
        if (access.status !== 204) {
          setStage(access.status === 403 || access.status === 401 ? "denied" : "failed");
          return;
        }
      }
      if (!local || (bridge && bridge.agentTabs)) {
        let loadedHosts: ChromeHost[] = [];
        if (!inventoryRestricted && status !== "owner") {
          try {
            const response = await chromeHosts(signal);
            if ([401, 403].includes(response.status)) status = "owner";
            else if (response.ok) {
              const data = await response.json() as Record<string, unknown>;
              signal.throwIfAborted();
              if (!Array.isArray(data.hosts)) throw new Error();
              loadedHosts = data.hosts.filter((item: ChromeHost | null) => item && typeof item.id === "string" &&
                item.id && typeof item.label === "string" && item.label.trim() && typeof item.online === "boolean");
              setHosts(loadedHosts);
            } else if (response.status !== 404) status = "hostsFailed";
          } catch { if (status === "remote") status = "hostsFailed"; }
        }
        signal.throwIfAborted();
        // A local opt-in still needs a registered browser route. Offer one
        // while the enable steps are visible so returning from the extension
        // can continue automatically.
        if (chosenIntent === "agent-tab" && local && bridge && bridge.standalone &&
            loadedHosts.length === 0) {
          await offerChromeRegistration(signal).catch(() => "inactive");
          signal.throwIfAborted();
        }
        setRemoteStatus(status);
        const route = sessionPath(sessionId, "messages") + withSidePane("", { kind: "devices", sessionId });
        const chromeIntent = googleIntent ? "google-cloud" : forSetup ? "install" : "new-tab";
        const url = await resolveLocalUiUrl(route + "&chromeStart=" + chromeIntent).catch(() => undefined);
        if (!signal.aborted) { setLocalUrl(url); setStage("remote"); }
        // A named chooser action may continue on the selected browser after
        // hosts finish loading. Wait for the state update before acting.
        if (!signal.aborted && (chosenIntent === "agent-tab" || chosenIntent === "existing")) {
          autoIntent.current = chosenIntent;
        }
        return;
      }

      if (!bridge || needsUpdate(bridge.extensionVersion)) {
        // Path discovery must never delay pairing with a compatible extension.
        const lookup = authenticatedLocalFetch("/api/v1/browser/chrome-extension", {
          signal, cache: "no-store", redirect: "error", mode: "same-origin",
        }).then(async response => response.ok ? (await response.json() as Record<string, unknown>) : undefined)
          .then(info => {
            if (signal.aborted || !info) return;
            if (typeof info.path === "string") setFolder(info.path);
            if (typeof info.store_url === "string") setStoreUrl(info.store_url);
          })
          .catch(() => undefined);
        if (!bridge) {
          await lookup;
          if (!signal.aborted) setStage("install");
          return;
        }
        setUpdate(true);
      }
      if (chosenIntent === "agent-tab") {
        if (bridge.standalone) await offerChromeRegistration(signal).catch(() => "inactive");
        signal.throwIfAborted();
        setStage("enable-agent-tabs");
        return;
      }
      if (chosenIntent === "existing") {
        // A one-tab share needs only the pairing grant; do not add a browser
        // registration offer to the extension prompt.
        const prepared = await prepareBridge(sessionId, signal, false);
        signal.throwIfAborted();
        if (prepared === "inactive") {
          setExistingIssue("inactive");
          setStage("existing-problem");
          return;
        }
        if (prepared === "unavailable") {
          setExistingIssue("unavailable");
          setStage("existing-problem");
          return;
        }
        if (typeof prepared !== "number") {
          setExistingIssue("failed");
          setStage("existing-problem");
          return;
        }
        setUntil(prepared);
        setStage("existing-waiting");
        poll(signal, prepared, () => { setStage("expired"); });
        return;
      }
      let result = await prepareBridge(sessionId, signal, bridge.registration);
      if (result === "inactive") {
        const idle = bridge.standalone ? await offerChromeRegistration(signal) : "inactive";
        signal.throwIfAborted();
        setStage(idle);
        if (idle !== "register" && idle !== "inactive") return;
        // A send can start a run while this pane stays open. Keep the original intent
        // bounded and cancellable. Never rotate a successful pairing on a timer.
        const until = Date.now() + 300_000;
        while (result === "inactive") {
          await new Promise<void>(resolve => {
            const done = () => {
              window.clearTimeout(timer);
              signal.removeEventListener("abort", done);
              resolve();
            };
            const timer = window.setTimeout(done, 5000);
            signal.addEventListener("abort", done, { once: true });
          });
          signal.throwIfAborted();
          if (Date.now() >= until) { setStage("expired"); return; }
          result = await prepareBridge(sessionId, signal, bridge.registration);
        }
      }
      signal.throwIfAborted();
      if (typeof result !== "number") { setStage(result === "unavailable" ? "failed" : result); return; }
      setUntil(result);
      setStage("waiting");
      // The extension needs a real HTTP page for activeTab. Never put a
      // conversation ID or pairing material in the new tab.
      if (!reuseTab) window.open(googleIntent ? googleCloud : agentTab, "_blank", "noopener,noreferrer");
      poll(signal, result, () => { setStage("expired"); });
    } catch { if (!signal.aborted) setStage("failed"); }
  }, [sessionId, agentTab, forGoogle, inventoryRestricted, poll, forSetup]);
  useEffect(() => {
    if (!autoStart || disabled || stage !== "idle") return;
    const timer = window.setTimeout(() => void start(), 0);
    return () => { window.clearTimeout(timer); };
  }, [autoStart, disabled, stage, start]);
  // Continue a chooser action once the selected registered browser is known.
  // The person already chose the action; never invent one from page state.
  useEffect(() => {
    if (disabled || pending || stage !== "remote" || (remoteStatus !== "remote" && remoteStatus !== "lookupFailed") || !autoIntent.current || !host) return;
    if (!host.online) return;
    const next = autoIntent.current;
    if (next === "agent-tab" && !host.agent_tabs) {
      autoIntent.current = undefined;
      setStage("enable-agent-tabs");
      return;
    }
    autoIntent.current = undefined;
    void hostAction(next, host);
  }, [disabled, pending, stage, remoteStatus, host, hostAction]);
  // Once the extension opts in, continue without forcing another click.
  useEffect(() => {
    if (stage !== "enable-agent-tabs" || disabled) return;
    let stopped = false;
    const check = async () => {
      if (stopped) return;
      const bridge = await detectBridge().catch(() => undefined);
      if (stopped || !bridge || !bridge.agentTabs) return;
      stopped = true;
      intent.current = "agent-tab";
      autoIntent.current = undefined;
      void start();
    };
    const timer = window.setInterval(() => { void check(); }, 2000);
    const resume = () => { if (!document.hidden) void check(); };
    window.addEventListener("focus", resume);
    document.addEventListener("visibilitychange", resume);
    return () => {
      stopped = true;
      window.clearInterval(timer);
      window.removeEventListener("focus", resume);
      document.removeEventListener("visibilitychange", resume);
    };
  }, [disabled, stage, start]);
  // Switching tabs to copy a path or returning from a native folder picker
  // must preserve the current instruction. Resume only after Chrome answers.
  const checkingInstall = useRef(false);
  const checkExtension = useCallback(async () => {
    const signal = controller.current?.signal;
    if (disabled || checkingInstall.current || !signal) return false;
    checkingInstall.current = true;
    try {
      const installed = await detectBridge();
      if (!installed || signal.aborted) return false;
      await start(false, installed);
      return true;
    } finally {
      checkingInstall.current = false;
    }
  }, [disabled, start]);
  useEffect(() => {
    if (stage !== "install" || disabled) return;
    const resume = () => { if (!document.hidden) void checkExtension(); };
    window.addEventListener("focus", resume);
    document.addEventListener("visibilitychange", resume);
    return () => {
      window.removeEventListener("focus", resume);
      document.removeEventListener("visibilitychange", resume);
    };
  }, [stage, disabled, checkExtension]);
  // A reload can erase a pending request while the destination tab stays open.
  // Resume once, within the original wait. Never retry a rejected approval.
  useEffect(() => {
    const existing = stage === "existing-waiting";
    if ((stage !== "waiting" && !existing) || disabled || !controller.current) return;
    const attempt = controller.current;
    let checking = false;
    let stopped = false;
    const cancelled = () => stopped || attempt.signal.aborted;
    const check = async () => {
      if (checking || cancelled()) return;
      checking = true;
      const result = await checkChromeRequest(sessionId);
      checking = false;
      if (cancelled()) return;
      if (result?.failed) {
        attempt.abort();
        if (existing) {
          setExistingIssue("failed");
          setStage("existing-problem");
        } else {
          setStage("failed");
        }
      } else if (result?.reset && !recovered.current) {
        recovered.current = true;
        void start(true);
      }
    };
    const resume = () => void check();
    const timer = window.setInterval(resume, 3000);
    window.addEventListener("focus", resume);
    return () => {
      stopped = true;
      window.clearInterval(timer);
      window.removeEventListener("focus", resume);
    };
  }, [sessionId, stage, disabled, start]);
  // Remote path for "connect an existing tab": ask the registered host for its
  // open tabs and let the owner pick one here, without the extension popup.
  const connectExistingViaHost = async () => {
    if (!host?.online || pending) return;
    controller.current?.abort();
    const attempt = new AbortController();
    controller.current = attempt;
    const { signal } = attempt;
    setRemoteAction("existing");
    setRemoteExisting(true);
    setPending(true);
    try {
      const response = await chromeHosts(signal, { host_id: host.id, web_console_session_id: sessionId, destination: "existing" });
      signal.throwIfAborted();
      if (!response.ok) { setExistingIssue("failed"); setStage("existing-problem"); return; }
      const { expires_at } = await response.json() as { expires_at?: unknown };
      const expires = typeof expires_at === "string" ? Date.parse(expires_at) : NaN;
      if (!Number.isFinite(expires)) { setExistingIssue("failed"); setStage("existing-problem"); return; }
      setUntil(expires);
      setStage("existing-waiting");
    } catch {
      if (!signal.aborted) { setExistingIssue("failed"); setStage("existing-problem"); }
    } finally {
      if (!signal.aborted) setPending(false);
    }
  };
  const chooseAction = (next: ChromeIntent) => {
    if (disabled) return;
    intent.current = next;
    autoIntent.current = undefined;
    if (next === "existing" && host?.online) { void connectExistingViaHost(); return; }
    void start();
  };
  const copyLine = (label: string, value: string) => (
    <div className="mt-1 flex flex-wrap items-center gap-2">
      <code className="min-w-0 select-all break-all text-xs text-wc-text-primary">{value}</code>
      <Button type="button" size="sm" variant="secondary" onClick={() => {
        void copyText(value).then(success => { setCopied(success ? label : "manual"); });
      }}>{t(copied === label ? "copied" : label)}</Button>
    </div>
  );
  const renderPending = () => {
    if (!pendingAction) return null;
    const existing = pendingAction === "existing";
    const prompt = translate(`chromeConnection.${existing ? "agentPromptExisting" : "agentPromptNew"}`) as string;
    const promptCard = <ChromeAgentPrompt
      title={t("pendingTitle")}
      lead={t(existing ? "pendingExistingLead" : "pendingNewLead")}
      prompt={prompt}
      copy={copyText}
      copyLabel={t("copyPrompt")}
      copiedLabel={t("copiedPrompt")}
      handoffLabel={t("handoff")}
      onHandoff={() => { useHandoffRequestStore.getState().open(sessionId, prompt); }}
      until={until}
      timerLabel={t("expires")}
    />;
    if (existing) {
      if (remoteExisting) {
        // The tab was chosen in Web Console, so the popup steps do not apply.
        // The owner opens a live view of their own tab at once; an agent is a
        // separate, optional path and is never required to see the tab.
        return <div className="grid gap-3 text-sm text-wc-text-secondary">
          <h3 className="m-0 text-base font-semibold text-wc-text-primary">{t("connectExistingTab")}</h3>
          {selectedTab && <ul className="m-0 grid list-none gap-1 p-0"><ChromeTabRow tab={selectedTab} /></ul>}
          {studioTarget && onStudioTarget && <div className="grid gap-1">
            <Button type="button" variant="primary" size="md" disabled={disabled}
              className="justify-self-start" onClick={() => { onStudioTarget(studioTarget); }}>
              <span className="inline-flex items-center gap-1.5">
                <AppWindow className="size-4 shrink-0" aria-hidden="true" />
                {t("openLiveView")}
              </span>
            </Button>
            <p className="m-0 leading-6">{t("openLiveViewHint")}</p>
          </div>}
          {pendingReady ? promptCard : !studioTarget && <p role="status" className="m-0 flex items-center gap-2 leading-6">
            <Loader2 className="size-4 shrink-0 animate-spin motion-reduce:animate-none" aria-hidden="true" />
            {t("sharingTab")}
          </p>}
        </div>;
      }
      return <div className="grid gap-3 text-sm text-wc-text-secondary">
        <ChromeShare t={t} until={until} variant="existing" />
        {pendingReady ? promptCard : <p role="status" className="m-0 leading-6">{t("pendingShare")}</p>}
      </div>;
    }
    if (!pendingReady) {
      return <div className="flex items-center gap-3 text-sm text-wc-text-secondary" role="status">
        <Loader2 className="size-4 shrink-0 animate-spin motion-reduce:animate-none" aria-hidden="true" />
        {t("pendingOpening")}
      </div>;
    }
    return promptCard;
  };
  const installer = (
    <ChromeInstall
      t={t}
      folder={folder}
      storeUrl={storeUrl}
      disabled={disabled}
      copy={copyText}
      check={stage === "install" ? checkExtension : undefined}
      update={stage !== "install"}
      zip={{
        label: t("download"),
        hint: t("downloadHint"),
        packing: t("packing"),
        extract: t("extract"),
        downloadError: t("downloadError"),
        download: async () => {
          const { downloadChromeBridge } = await import("./chromeBridgeFiles");
          await downloadChromeBridge(bundledVersion);
        },
      }}
    />
  );
  const updateGuide = update && <details className="mt-2">
    <summary className="cursor-pointer text-wc-accent">{translate("chromeConnection.update", { version: bundledVersion })}</summary>
    {installer}
  </details>;
  const renderConnect = () => {
    const restricted = inventoryRestricted || remoteStatus === "owner";
    const offline = Boolean(host && !host.online);
    const problem = ["hostsFailed", "busy", "failed", "expired", "lookupFailed", "inactive", "browserUnavailable", "reloadBusy", "reloadShareLost"].includes(remoteStatus);
    const status = remoteStatus !== "remote" && host ? remoteStatus : undefined;
    const cardsDisabled = disabled || pending || offline || restricted;

    const flow = (() => {
      if (stage === "pending") return renderPending();
      if (stage === "install") return installer;
      if (stage === "review" || (forSetup && stage === "expired")) {
        return <div className="vc-guide" role="status">
          <p>{t(stage === "expired" ? "setupExpired" : stage)}</p>
          <a href={sessionPath(sessionId, "messages")}>{t("messages")}</a>
        </div>;
      }
      if (stage === "waiting") {
        return <div className="grid gap-3 text-sm text-wc-text-secondary">
          <ChromeShare t={t} until={until} variant="new" />
          <p>{t("waiting")}</p>
          <a href={agentTab} target="_blank" rel="noopener noreferrer"
            className="font-medium text-wc-accent underline underline-offset-2">{t("openTab")}</a>
          {updateGuide}
        </div>;
      }
      if (stage === "existing-waiting") {
        return <div className="grid gap-3 text-sm text-wc-text-secondary">
          {!remoteExisting ? <ChromeShare t={t} until={until} variant="existing" /> : remoteTabs.length > 0 ? (
            <div className="grid gap-2">
              <h3 className="m-0 text-base font-semibold text-wc-text-primary">{t("connectExistingTab")}</h3>
              <p className="m-0 max-w-xl leading-6">{t("connectExistingHint")}</p>
              <>
                <ul className="m-0 grid list-none gap-1 p-0">
                  {remoteTabs.map((tab) => (
                    <ChromeTabRow key={tab.id} tab={tab} disabled={disabled || pending || closingTab !== undefined}
                      testId={`chrome-tab-${tab.id}`}
                      onPick={() => { setSelectedTab(tab); void hostAction("share-tab", host, tab.id); }}
                      onClose={canCloseTabs ? () => { void closeTab(tab); } : undefined}
                      closeLabel={t("closeTabAria", { name: tab.title || tab.url })}
                      swipeLabel={t("tabActions", { name: tab.title || tab.url })} />
                  ))}
                </ul>
                {tabError && <p role="alert" className="m-0 text-sm text-wc-text-secondary">{t("closeTabFailed")}</p>}
              </>
            </div>
          ) : (
            <div className="grid gap-3">
              <h3 className="m-0 text-base font-semibold text-wc-text-primary">{t("connectExistingTab")}</h3>
              <p className="m-0 flex items-center gap-2 leading-6" role="status">
                <Loader2 className="size-4 shrink-0 animate-spin motion-reduce:animate-none" aria-hidden="true" />
                {t("existingLooking")}
              </p>
              <ChromeTimer until={until} label={t("expires")} />
            </div>
          )}
          {updateGuide}
          <div className="flex flex-wrap gap-2">
            <Button type="button" variant="secondary" size="md" disabled={disabled} onClick={() => { chooseAction("existing"); }}>
              {t("tryAgain")}
            </Button>
            <Button type="button" variant="ghost" size="md" disabled={disabled} onClick={() => {
              controller.current?.abort();
              setStage("idle");
            }}>
              {t("cancel")}
            </Button>
          </div>
        </div>;
      }
      if (stage === "existing-problem") {
        return <div className="grid gap-3 text-sm text-wc-text-secondary">
          <h3 className="m-0 text-base font-semibold text-wc-text-primary">{t("connectExistingTab")}</h3>
          <p role="alert" className="m-0 max-w-xl leading-6">
            {t(existingIssue === "inactive" ? "existingInactive" : existingIssue === "unavailable" ? "browserUnavailable" : "existingFailed")}
          </p>
          <div className="flex flex-wrap gap-2">
            <Button type="button" variant="primary" size="md" disabled={disabled} onClick={() => { chooseAction("existing"); }}>
              {t("tryAgain")}
            </Button>
            <Button type="button" variant="ghost" size="md" disabled={disabled} onClick={() => { setStage("idle"); }}>
              {t("back")}
            </Button>
          </div>
        </div>;
      }
      if (stage === "enable-agent-tabs") {
        return <ChromeAgentTabs
          title={t("enableAgentTabsTitle")}
          lead={t("enableAgentTabsLead")}
          steps={[t("enableAgentTabsStep1"), t("enableAgentTabsStep2"), t("enableAgentTabsStep3")]}
          privacy={t("enableAgentTabsPrivacy")}
          actions={<>
            <Button type="button" variant="primary" size="md" disabled={disabled} onClick={() => { chooseAction("agent-tab"); }}>
              {t("checkAgentTabs")}
            </Button>
            <Button type="button" variant="ghost" size="md" disabled={disabled} onClick={() => { setStage("idle"); intent.current = undefined; }}>
              {t("back")}
            </Button>
            <span role="status" className="text-xs text-wc-text-secondary">{t("enableAgentTabsAuto")}</span>
          </>}
        />;
      }
      if (stage === "remote" && restricted) {
        return <div className="grid gap-3">
          <p role="alert" className="m-0 max-w-xl text-sm leading-6 text-wc-text-secondary">{t("owner")}</p>
          <a href="/settings/account" className="text-sm font-medium text-wc-accent underline underline-offset-2">{t("account")}</a>
        </div>;
      }
      if (stage === "remote" && remoteStatus === "approve") {
        const automatic = remoteAction !== "existing" && host?.agent_tabs === true;
        if (automatic) {
          return <div className="flex flex-wrap items-center gap-3 text-sm text-wc-text-secondary">
            <span role="status">{translate("chromeConnection.openingControlled", { machine: host?.label })}</span>
            <ChromeTimer until={until} label={t("expires")} />
          </div>;
        }
        return <div className="grid gap-3 text-sm text-wc-text-secondary">
          <ChromeShare t={t} until={until} variant={remoteAction === "new-tab" || remoteAction === "google-cloud" ? "new" : "existing"} />
          <div className="flex flex-wrap gap-2">
            <Button type="button" variant="secondary" size="md" disabled={disabled || pending}
              onClick={() => { void hostAction(remoteAction === "new-tab" || remoteAction === "google-cloud" ? remoteAction : "existing"); }}>
              {t("tryAgain")}
            </Button>
            <Button type="button" variant="ghost" size="md" disabled={disabled} onClick={() => {
              controller.current?.abort();
              setPending(false);
              setStage("idle");
            }}>
              {t("cancel")}
            </Button>
          </div>
        </div>;
      }
      if (stage === "remote") {
        return <div className="grid gap-3 text-sm text-wc-text-secondary">
          {status && <p role={problem ? "alert" : "status"} className="m-0 max-w-xl leading-6">{t(status)}</p>}
          {!host && remoteStatus === "remote" && <p role="status" className="m-0 max-w-xl leading-6">
            {t(localUrl ? "firstSetup" : "desktop")}
          </p>}
          {!host && localUrl && <>
            <a href={localUrl} target="_blank" rel="noopener noreferrer"
              className="font-medium text-wc-accent underline underline-offset-2">{t("openLocal")}</a>
            {copyLine("copySetup", localUrl)}
          </>}
          {host && localUrl && <details className="text-sm">
            <summary className="cursor-pointer text-wc-accent">{t("setup")}</summary>
            {copyLine("copySetup", localUrl)}
          </details>}
          {copied === "manual" && <p className="m-0">{t("manual")}</p>}
          {updateGuide}
        </div>;
      }
      if (stage === "checking") {
        return <div className="flex items-center gap-3 text-sm text-wc-text-secondary" role="status">
          <Loader2 className="size-4 shrink-0 animate-spin motion-reduce:animate-none" aria-hidden="true" />
          {t("checking")}
        </div>;
      }
      if (stage === "failed") {
        return <p role="alert" className="m-0 text-sm leading-6 text-wc-text-secondary">{t("failed")}</p>;
      }
      return null;
    })();

    return <ChromeChooser
      scene={stage === "enable-agent-tabs" ? "agent-tabs" : offline ? "desktop" : "ready"}
      title={t(offline ? "remoteOfflineTitle" : "remoteOnlineTitle")}
      lead={t(offline ? "remoteOfflineLead" : "remoteOnlineLead")}
      startLabel={t(forGoogle ? "connectGoogle" : "startControlledTab")}
      startHint={t(host && !host.online ? "agentTabsCardHint" : forGoogle || !host || host.agent_tabs ? "startControlledHint" : "agentTabsCardHint")}
      existingLabel={t("connectExistingTab")}
      existingHint={t("connectExistingHint")}
      disabled={cardsDisabled}
      offline={offline}
      offlineHint={t("offlineHint")}
      onStart={() => { chooseAction(forGoogle ? "google-cloud" : "agent-tab"); }}
      onExisting={() => { chooseAction("existing"); }}
    >
      {host && hostChoices.length > 0 && !restricted && <div className="grid gap-2">
        {hostChoices.length > 1 ? (
          <label className="grid min-w-0 gap-1.5 text-xs font-medium text-wc-text-secondary">
            {t("machine")}
            <select className="w-full min-w-0 rounded-lg border border-wc-default bg-wc-surface-base px-3 py-2 text-sm text-wc-text-primary"
              disabled={disabled || pending} value={host.id} onChange={event => {
                setSelected(event.target.value);
                rememberHost(event.target.value);
                setConfirmForget(false);
                setRemoteStatus("remote");
              }}>
              {hostChoices.map(item => <option key={item.id} value={item.id}>
                {item.label}{item.extension_version ? ` · v${item.extension_version}` : ""} · {t(item.online ? "online" : "offline")}
              </option>)}
            </select>
          </label>
        ) : (
          <div className="flex items-center gap-2 text-xs text-wc-text-secondary">
            <span className={`size-2 shrink-0 rounded-full ${host.online ? "bg-wc-success" : "bg-wc-text-muted"}`} aria-hidden="true" />
            <span>{t(host.online ? "online" : "offline")} · {host.label}{host.extension_version ? ` · v${host.extension_version}` : ""}</span>
          </div>
        )}
        {host.compatibility?.status === "update_recommended" && <p role="status" className="m-0 text-sm text-wc-text-secondary">{t("bridgeUpdate")}</p>}
        {host.compatibility?.status === "update_required" && <p role="alert" className="m-0 max-w-xl text-sm leading-6 text-wc-text-secondary">
          {t("updateRequired")}
        </p>}
        <div className="flex flex-wrap items-center gap-2">
          <RclMenu>
            <MenuTrigger {...{ asChild: true }}>
              <IconButton size="sm" shape="rounded" surface="ghost" aria-label={t("moreActions")} title={t("moreActions")}
                disabled={disabled} data-testid="chrome-host-actions">
                <MoreHorizontal aria-hidden="true" />
              </IconButton>
            </MenuTrigger>
            <MenuContent data-testid="chrome-host-menu" aria-label={t("moreActions")} className="min-w-48">
              <MenuItem className={compactItem} disabled={disabled || pending} onSelect={() => { void start(true); }}>
                <span className="flex items-center gap-2 text-sm">
                  <RefreshCw className="size-4 shrink-0 text-wc-text-secondary" aria-hidden="true" />{t("refresh")}
                </span>
              </MenuItem>
              <MenuItem className={compactItem} disabled={disabled || pending || offline || reloading} onSelect={() => { void reloadHost(); }}>
                <span className="flex items-center gap-2 text-sm">
                  <RotateCw className="size-4 shrink-0 text-wc-text-secondary" aria-hidden="true" />{t(reloading ? "reloadingExtension" : "reloadExtension")}
                </span>
              </MenuItem>
              <MenuSeparator />
              <MenuItem className={compactItem} disabled={disabled || pending} onSelect={() => { setConfirmForget(true); }}>
                <span className="flex items-center gap-2 text-sm">
                  <Trash2 className="size-4 shrink-0 text-wc-text-secondary" aria-hidden="true" />{t("forget")}
                </span>
              </MenuItem>
            </MenuContent>
          </RclMenu>
          {confirmForget && <>
            <Button type="button" size="sm" variant="secondary" disabled={disabled}
              onClick={() => { void hostAction("forget"); }}>{t("confirmForget")}</Button>
            <Button type="button" size="sm" variant="ghost" onClick={() => { setConfirmForget(false); }}>{t("cancel")}</Button>
          </>}
        </div>
        {confirmForget && <p className="m-0 text-sm leading-6 text-wc-text-secondary">{t("forgetHint")}</p>}
      </div>}
      {flow}
    </ChromeChooser>;
  };
  if (mode === "connect") return renderConnect();
  if (stage === "pending") return renderPending() ?? <div />;
  if (stage === "install") return installer;
  if (stage === "review" || (forSetup && stage === "expired")) {
    return <div className="vc-guide" role="status">
      <ChromeArt scene="ready" />
      <p>{t(stage === "expired" ? "setupExpired" : stage)}</p>
      <a href={sessionPath(sessionId, "messages")}>{t("messages")}</a>
    </div>;
  }
  if (stage === "waiting") {
    return <div className="grid gap-3 text-sm text-wc-text-secondary">
      <ChromeShare t={t} until={until} variant="new" />
      <p>{t("waiting")}</p>
      <a href={agentTab} target="_blank" rel="noopener noreferrer"
        className="font-medium text-wc-accent underline underline-offset-2">{t("openTab")}</a>
      {updateGuide}
    </div>;
  }
  if (stage === "existing-waiting") {
    return <div className="grid gap-3 text-sm text-wc-text-secondary">
      {!remoteExisting ? <ChromeShare t={t} until={until} variant="existing" /> : remoteTabs.length > 0 ? (
        <>
          <ul className="m-0 grid list-none gap-1 p-0">
            {remoteTabs.map((tab) => (
              <ChromeTabRow key={tab.id} tab={tab} disabled={disabled || pending || closingTab !== undefined}
                testId={`chrome-tab-${tab.id}`}
                onPick={() => { setSelectedTab(tab); void hostAction("share-tab", host, tab.id); }}
                onClose={canCloseTabs ? () => { void closeTab(tab); } : undefined}
                closeLabel={t("closeTabAria", { name: tab.title || tab.url })}
                swipeLabel={t("tabActions", { name: tab.title || tab.url })} />
            ))}
          </ul>
          {tabError && <p role="alert" className="m-0 text-sm text-wc-text-secondary">{t("closeTabFailed")}</p>}
        </>
      ) : (
        <p className="m-0 flex items-center gap-2 leading-6" role="status">
          <Loader2 className="size-4 shrink-0 animate-spin motion-reduce:animate-none" aria-hidden="true" />
          {t("existingLooking")}
        </p>
      )}
      {updateGuide}
      <div className="flex flex-wrap gap-2">
        <Button type="button" variant="secondary" size="md" disabled={disabled} onClick={() => { chooseAction("existing"); }}>
          {t("tryAgain")}
        </Button>
        <Button type="button" variant="ghost" size="md" disabled={disabled} onClick={() => {
          controller.current?.abort();
          setStage("idle");
        }}>
          {t("cancel")}
        </Button>
      </div>
    </div>;
  }
  if (stage === "existing-problem") {
    return <div className="grid gap-3 text-sm text-wc-text-secondary">
      <h3 className="m-0 text-base font-semibold text-wc-text-primary">{t("connectExistingTab")}</h3>
      <p role="alert" className="m-0 max-w-xl leading-6">
        {t(existingIssue === "inactive" ? "existingInactive" : "existingFailed")}
      </p>
      <div className="flex flex-wrap gap-2">
        <Button type="button" variant="primary" size="md" disabled={disabled} onClick={() => { chooseAction("existing"); }}>
          {t("tryAgain")}
        </Button>
        <Button type="button" variant="ghost" size="md" disabled={disabled} onClick={() => { setStage("idle"); }}>
          {t("back")}
        </Button>
      </div>
    </div>;
  }
  const restricted = inventoryRestricted || remoteStatus === "owner";
  if (stage === "enable-agent-tabs") {
    const steps = [t("enableAgentTabsStep1"), t("enableAgentTabsStep2"), t("enableAgentTabsStep3")];
    return <div className="grid gap-4">
      <ChromeArt scene="agent-tabs" />
      <div className="grid gap-1.5">
        <h3 className="m-0 text-lg font-semibold tracking-tight text-wc-text-primary">{t("enableAgentTabsTitle")}</h3>
        <p className="m-0 max-w-xl text-sm leading-6 text-wc-text-secondary">{t("enableAgentTabsLead")}</p>
      </div>
      <ol className="grid gap-2.5">
        {steps.map((step, index) => (
          <li key={step} className="grid min-w-0 grid-cols-[auto_minmax(0,1fr)] items-center gap-3 rounded-xl border border-wc-default bg-wc-surface-raised px-3.5 py-3 text-sm leading-5">
            <span className="grid size-7 shrink-0 place-items-center rounded-full bg-wc-accent/15 text-xs font-semibold text-wc-accent" aria-hidden="true">
              {index + 1}
            </span>
            <span className="min-w-0 text-wc-text-primary [overflow-wrap:anywhere]">{step}</span>
          </li>
        ))}
      </ol>
      <p className="m-0 flex items-start gap-2 text-xs leading-5 text-wc-text-secondary">
        <ShieldCheck className="mt-0.5 size-4 shrink-0 text-wc-accent" aria-hidden="true" />
        <span>{t("enableAgentTabsPrivacy")}</span>
      </p>
      <div className="flex flex-wrap items-center gap-2">
        <Button type="button" variant="primary" size="md" disabled={disabled} onClick={() => { chooseAction("agent-tab"); }}>
          {t("checkAgentTabs")}
        </Button>
        <Button type="button" variant="ghost" size="md" disabled={disabled} onClick={() => { setStage("idle"); }}>
          {t("back")}
        </Button>
        <span role="status" className="text-xs text-wc-text-secondary">{t("enableAgentTabsAuto")}</span>
      </div>
    </div>;
  }
  if (stage === "remote" && !restricted && remoteStatus === "approve") {
    const automatic = remoteAction !== "existing" && host?.agent_tabs === true;
    if (automatic) {
      return <div className="flex flex-wrap items-center gap-3 text-sm text-wc-text-secondary">
        <span role="status">{translate("chromeConnection.openingControlled", { machine: host?.label })}</span>
        <ChromeTimer until={until} label={t("expires")} />
      </div>;
    }
    return <div className="grid gap-3 text-sm text-wc-text-secondary">
      <ChromeShare t={t} until={until} variant={remoteAction === "new-tab" || remoteAction === "google-cloud" ? "new" : "existing"} />
      <div className="flex flex-wrap gap-2">
        <Button type="button" variant="secondary" size="md" disabled={disabled || pending}
          onClick={() => { void hostAction(remoteAction === "new-tab" || remoteAction === "google-cloud" ? remoteAction : "existing"); }}>
          {t("tryAgain")}
        </Button>
        <Button type="button" variant="ghost" size="md" disabled={disabled} onClick={() => {
          controller.current?.abort();
          setPending(false);
          setStage("idle");
        }}>
          {t("cancel")}
        </Button>
      </div>
    </div>;
  }
  return <div className="min-w-0">
    <Button variant="secondary" size="md" type="button" disabled={disabled || stage === "checking" || pending}
      onClick={() => void start(stage === "failed")}>
      <span className="inline-flex items-center gap-2">
        {stage === "checking" ? <Loader2 className="size-4 animate-spin motion-reduce:animate-none" aria-hidden /> :
          <AppWindow className="size-4" aria-hidden />}
        {t(stage === "remote" ? "refresh" : forGoogle ? "connectGoogle" : "connect")}
      </span>
    </Button>
    {stage === "idle" && <p className="mt-1 text-xs text-wc-text-secondary">{t("personalHint")}</p>}
    {stage !== "idle" && stage !== "checking" && <div className="mt-2 max-w-lg text-sm leading-5 text-wc-text-secondary" role="status">
      {stage !== "remote" ? t(stage) : restricted ? t("owner") : t(remoteStatus === "remote" && !host ? "firstSetup" : remoteStatus)}
      {updateGuide}
      {copied === "manual" && <p>{t("manual")}</p>}
      {stage === "remote" && <div className="mt-2 grid gap-2">
        {host && !restricted && <div className="grid min-w-0 gap-2 rounded-lg border border-current/20 p-2">
          <label className="grid min-w-0 gap-1 text-xs">{t("machine")}
            <select className="w-full min-w-0 truncate rounded border border-current/25 bg-transparent p-2 text-sm text-wc-text-primary"
              disabled={disabled || pending} value={host.id} onChange={event => {
                setSelected(event.target.value);
                rememberHost(event.target.value);
                setConfirmForget(false);
                setRemoteStatus("remote");
              }}>
              {hosts.map(item => <option key={item.id} value={item.id}>
                {item.label}{item.extension_version ? ` · v${item.extension_version}` : ""} · {t(item.online ? "online" : "offline")}
              </option>)}
            </select>
          </label>
          {!host.online && <p>{t("offlineHint")}</p>}
          {host.compatibility?.status === "update_recommended" && <p role="status" className="m-0 text-sm text-wc-text-secondary">{t("bridgeUpdate")}</p>}
        {host.compatibility?.status === "update_required" && <p role="alert" className="m-0">
            {t("updateRequired")}
          </p>}
          {confirmForget && <p>{t("forgetHint")}</p>}
          <div className="flex flex-wrap gap-2">
            {confirmForget ? <>
              <Button type="button" size="sm" variant="secondary" disabled={disabled}
                onClick={() => void hostAction("forget")}>{t("confirmForget")}</Button>
              <Button type="button" size="sm" variant="ghost" onClick={() => { setConfirmForget(false); }}>{t("cancel")}</Button>
            </> : <>
              <Button type="button" size="sm" variant="secondary" disabled={disabled || pending || !host.online}
                onClick={() => void hostAction(forGoogle ? "google-cloud" : "new-tab")}>{t(forGoogle ? "requestGoogle" : "requestNew")}</Button>
              <Button type="button" size="sm" variant="secondary" disabled={disabled || pending || !host.online}
                onClick={() => void hostAction("existing")}>{t("existing")}</Button>
              <Button type="button" size="sm" variant="secondary" disabled={disabled || pending || !host.online || reloading}
                onClick={() => void reloadHost()}>{t(reloading ? "reloadingExtension" : "reloadExtension")}</Button>
              <Button type="button" size="sm" variant="ghost" disabled={disabled || pending}
                onClick={() => { setConfirmForget(true); }}>{t("forget")}</Button>
            </>}
          </div>
        </div>}
        {restricted && <a className="text-wc-accent underline" href="/settings/account">{t("account")}</a>}
        {!restricted && localUrl && (host ? <details>
          <summary className="cursor-pointer">{t("setup")}</summary>
          {copyLine("copySetup", localUrl)}
        </details> : <>
          <a href={localUrl} target="_blank" rel="noopener noreferrer"
            className="block font-medium text-wc-accent underline underline-offset-2">{t("openLocal")}</a>
          {copyLine("copySetup", localUrl)}
        </>)}
        {!restricted && !host && !localUrl && <p>{t("desktop")}</p>}
      </div>}
    </div>}
  </div>;
}
