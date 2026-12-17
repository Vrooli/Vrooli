import { useCallback, useEffect, useRef, useState } from "react";
import { AppWindow, Loader2 } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { useTranslation } from "react-i18next";
import { APIError } from "../../lib/errors";
import { copyText } from "../../lib/clipboard";
import { resolveLocalUiUrl } from "../../lib/localUiUrl";
import { sessionPath, withSidePane } from "../../lib/workspaceRoutes";
import { checkChromeRequest, chromeHosts, type ChromeHost, detectBridge, offerChromeRegistration, prepareBridge } from "./chromeBridge";
import { discoverRunBrowser } from "./RunBrowserTarget";
import type { BrowserPaneSession } from "./BrowserPane";

import { version as bundledVersion } from "../../../../../scenario-to-extension/templates/selected-tab-bridge/manifest.json";

// Older protocol-v1 copies did not report their extension version.
function needsUpdate(version?: string) {
  if (!version) return true;
  const installed = version.split(".").map(Number);
  for (const [index, expected] of bundledVersion.split(".").map(Number).entries()) {
    const actual = installed[index] ?? 0;
    if (actual !== expected) return actual < expected;
  }
  return false;
}

// Only named, fixed destinations may be requested by a conversation link.
export const googleCloud = "https://console.cloud.google.com/auth/overview";

const preferenceKey = "web-console.chromeHost";
function rememberHost(id: string) {
  try {
    if (id) localStorage.setItem(preferenceKey, id);
    else localStorage.removeItem(preferenceKey);
  } catch { /* Storage may be disabled. */ }
}

type Stage = "idle" | "checking" | "install" | "waiting" | "expired" | "failed" | "inactive" | "register" | "busy" | "denied" | "remote";
type PickerWindow = Window & { showDirectoryPicker?: (opts: { mode: "readwrite" }) => Promise<FileSystemDirectoryHandle> };

export function ChromeConnection({ autoStart, sessionId, onConnected, disabled, inventoryRestricted }: {
  autoStart?: boolean;
  sessionId: string;
  onConnected: (session: BrowserPaneSession) => void;
  disabled: boolean;
  inventoryRestricted?: boolean;
}) {
  const { t: translate } = useTranslation();
  const t = (key: string) => (translate as (k: string) => string)("chromeConnection." + key);
  const forGoogle = new URLSearchParams(location.search).get("chromeStart") === "google-cloud";
  const agentTab = forGoogle ? googleCloud : "/chrome-tab.html";
  const [remoteStatus, setRemoteStatus] = useState("remote");
  const [hosts, setHosts] = useState<ChromeHost[]>([]);
  const [selected, setSelected] = useState(() => {
    try { return localStorage.getItem(preferenceKey) ?? ""; } catch { return ""; }
  });
  const host = hosts.find(item => item.id === selected) ?? hosts.find(item => item.online) ?? hosts[0];
  const [confirmForget, setConfirmForget] = useState(false);
  const [pending, setPending] = useState(false);
  const [stage, setStage] = useState<Stage>("idle");
  const [update, setUpdate] = useState(false);
  const [folder, setFolder] = useState<string>();
  const [copied, setCopied] = useState<string>();
  const [localUrl, setLocalUrl] = useState<string>();
  const [files, setFiles] = useState<"saved" | "exists" | "saving" | "saveError">();
  const recovered = useRef(false);
  const controller = useRef<AbortController>();
  const connected = useRef(onConnected);
  connected.current = onConnected;
  useEffect(() => () => controller.current?.abort(), [sessionId]);
  const poll = useCallback((signal: AbortSignal, result: number, expire: () => void) => {
    let timer: number | undefined;
    signal.addEventListener("abort", () => { window.clearTimeout(timer); }, { once: true });
    const check = async () => {
      if (Date.now() >= result) { expire(); return; }
      const next = await discoverRunBrowser(sessionId, signal).catch(() => undefined);
      if (signal.aborted) return;
      if (next?.mode === "user-attached") { connected.current(next); return; }
      timer = window.setTimeout(() => { void check(); }, document.hidden ? 4000 : 1500);
    };
    void check();
  }, [sessionId]);

  const hostAction = async (action: "forget" | "existing" | "new-tab" | "google-cloud") => {
    if (!host || pending) return;
    controller.current?.abort();
    const attempt = new AbortController();
    controller.current = attempt;
    const { signal } = attempt;
    setConfirmForget(false);
    setPending(true);
    const finish = (status: string) => {
      setRemoteStatus(status);
      setPending(false);
    };
    try {
      const response = await chromeHosts(signal, action === "forget" ? { host_id: host.id } :
        { host_id: host.id, web_console_session_id: sessionId, destination: action });
      signal.throwIfAborted();
      if ([401, 403].includes(response.status)) { finish("owner"); return; }
      if (response.status === 409) { finish("busy"); return; }
      if (!response.ok) { finish("failed"); return; }
      if (action === "forget") {
        setHosts(items => items.filter(item => item.id !== host.id));
        if (selected === host.id) {
          setSelected("");
          rememberHost("");
        }
        finish("forgotten"); return;
      }
      const { expires_at } = await response.json() as Record<string, unknown>;
      const expires = typeof expires_at === "string" ? Date.parse(expires_at) : NaN;
      signal.throwIfAborted();
      if (!Number.isFinite(expires)) { finish("failed"); return; }
      rememberHost(host.id);
      setSelected(host.id);
      setRemoteStatus("approve");
      poll(signal, expires, () => { finish("expired"); });
    } catch { if (!signal.aborted) finish("failed"); }
  };
  const start = useCallback(async (reuseTab = false) => {
    controller.current?.abort();
    const attempt = new AbortController();
    controller.current = attempt;
    const { signal } = attempt;
    if (!reuseTab) recovered.current = false;
    setStage("checking");
    setUpdate(false);
    setFolder(undefined);
    setCopied(undefined);
    setPending(false);
    setConfirmForget(false);
    setHosts([]);
    setLocalUrl(undefined);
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
      const bridge = local ? await detectBridge() : undefined;
      signal.throwIfAborted();
      if (!local || (bridge && bridge.agentTabs)) {
        if (!inventoryRestricted && status !== "owner") {
          try {
            const response = await chromeHosts(signal);
            if ([401, 403].includes(response.status)) status = "owner";
            else if (response.ok) {
              const data = await response.json() as Record<string, unknown>;
              signal.throwIfAborted();
              if (!Array.isArray(data.hosts)) throw new Error();
              setHosts(data.hosts.filter((item: ChromeHost | null) => item && typeof item.id === "string" &&
                item.id && typeof item.label === "string" && item.label.trim() && typeof item.online === "boolean"));
            } else if (response.status !== 404) status = "hostsFailed";
          } catch { if (status === "remote") status = "hostsFailed"; }
        }
        signal.throwIfAborted();
        setRemoteStatus(status);
        const route = sessionPath(sessionId, "messages") + withSidePane("", { kind: "devices", sessionId });
        const url = await resolveLocalUiUrl(route + (forGoogle ? "&chromeStart=google-cloud" : "&chromeStart=new-tab")).catch(() => undefined);
        if (!signal.aborted) { setLocalUrl(url); setStage("remote"); }
        return;
      }

      if (!bridge || needsUpdate(bridge.extensionVersion)) {
        // Path discovery must never delay pairing with a compatible extension.
        const lookup = fetch("/api/v1/browser/chrome-extension", {
          signal, cache: "no-store", redirect: "error", mode: "same-origin",
        }).then(async response => response.ok ? (await response.json() as Record<string, unknown>).path : undefined)
          .then(path => { if (!signal.aborted && typeof path === "string") setFolder(path); })
          .catch(() => undefined);
        if (!bridge) {
          await lookup;
          if (!signal.aborted) setStage("install");
          return;
        }
        setUpdate(true);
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
      if (typeof result !== "number") { setStage(result); return; }
      setStage("waiting");
      // The extension needs a real HTTP page for activeTab. Never put a
      // conversation ID or pairing material in the new tab.
      if (!reuseTab) window.open(agentTab, "_blank", "noopener,noreferrer");
      poll(signal, result, () => { setStage("expired"); });
    } catch { if (!signal.aborted) setStage("failed"); }
  }, [sessionId, agentTab, forGoogle, inventoryRestricted, poll]);
  useEffect(() => {
    if (!autoStart || disabled || stage !== "idle") return;
    const timer = window.setTimeout(() => void start(), 0);
    return () => window.clearTimeout(timer);
  }, [autoStart, disabled, stage, start]);
  // Resume only a connection the person initiated. Chrome still requires tab consent.
  useEffect(() => {
    if (stage !== "install" || disabled) return;
    const resume = () => { void start(); };
    window.addEventListener("focus", resume);
    return () => { window.removeEventListener("focus", resume); };
  }, [stage, disabled, start]);
  // A reload can erase a pending request while the destination tab stays open.
  // Resume once, within the original wait. Never retry a rejected approval.
  useEffect(() => {
    if (stage !== "waiting" || disabled || !controller.current) return;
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
        setStage("failed");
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
  const copyLine = (label: string, value: string) => (
    <div className="mt-1 flex flex-wrap items-center gap-2">
      <code className="min-w-0 select-all break-all text-xs text-wc-text-primary">{value}</code>
      <Button type="button" size="sm" variant="secondary" onClick={() => {
        void copyText(value).then(success => { setCopied(success ? label : "manual"); });
      }}>{t(copied === label ? "copied" : label)}</Button>
    </div>
  );
  const picker = (window as PickerWindow).showDirectoryPicker;
  const save = async () => {
    if (!picker) return;
    try {
      setFiles("saving");
      const parent = await picker.call(window, { mode: "readwrite" });
      const { saveChromeBridge } = await import("./chromeBridgeFiles");
      setFiles(await saveChromeBridge(parent));
    } catch (error) {
      setFiles(error instanceof DOMException && error.name === "AbortError" ? undefined : "saveError");
    }
  };
  const restricted = inventoryRestricted || remoteStatus === "owner";
  return <div className="min-w-0">
    <div className="flex flex-wrap items-center gap-2">
      <Button variant="secondary" size="md" type="button" disabled={disabled || stage === "checking" || pending} onClick={() => void start(stage === "waiting" || stage === "failed")}>
        <span className="inline-flex items-center gap-2">{stage === "checking" || stage === "waiting" ?
          <Loader2 className="size-4 animate-spin" /> : <AppWindow className="size-4" />}{t(stage === "remote" ? "refresh" : stage === "install" ? "check" : forGoogle ? "connectGoogle" : "connect")}</span>
      </Button>
      {stage === "install" && !folder && picker && files !== "saved" &&
        <Button type="button" variant="ghost" size="md" disabled={files === "saving"} onClick={() => void save()}>{t("save")}</Button>}
    </div>
    {stage === "idle" && <p className="mt-1 text-xs text-wc-text-secondary">{t("personalHint")}</p>}
    {stage !== "idle" && stage !== "checking" && <div className="mt-2 max-w-lg text-sm leading-5 text-wc-text-secondary" role="status">
      {stage === "install" ? <>
        {!folder && <p>{t(files ?? (picker ? "install" : "desktop"))}</p>}
        {(folder || picker) && <>
          <ol className="mt-2 list-decimal space-y-3 pl-5">
            <li>{t("openExtensions")}{copyLine("copyAddress", "chrome://extensions")}</li>
            <li>{t("load")}</li>
            <li>{folder ? <>{t("pasteFolder")}{copyLine("copyFolder", folder)}</> : t("chooseFolder")}</li>
            <li>{t("return")}</li>
          </ol>
          {copied === "manual" && <p>{t("manual")}</p>}
          <a className="mt-2 inline-block text-wc-accent underline" target="_blank" rel="noopener noreferrer"
            href="https://developer.chrome.com/docs/extensions/get-started/tutorial/hello-world#load-unpacked">{t("guide")}</a>
        </>}
      </> : stage !== "remote" ? t(stage) : restricted ? t("owner") :
        remoteStatus === "approve" ? translate("chromeConnection.approve", { machine: host?.label }) : t(remoteStatus === "remote" && !host ? "firstSetup" : remoteStatus)}
      {update && stage !== "install" && <details className="mt-2">
        <summary className="cursor-pointer text-wc-accent">{translate("chromeConnection.update", { version: bundledVersion })}</summary>
        <p>{t("reload")}</p>
        {copyLine("copyAddress", "chrome://extensions")}
        {folder ? <>{t("switchFolder")}{copyLine("copyFolder", folder)}</> : picker && <>
          <p>{t("freshCopy")}</p>
          {files && <p>{t(files)}</p>}
          <Button type="button" size="sm" variant="secondary" disabled={files === "saving"} onClick={() => void save()}>{t("save")}</Button>
        </>}
        {copied === "manual" && <p>{t("manual")}</p>}
      </details>}
      {stage === "waiting" && <a href={agentTab} target="_blank" rel="noopener noreferrer"
        className="mt-1 block font-medium text-wc-accent underline underline-offset-2">{t("openTab")}</a>}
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
                {item.label} · {t(item.online ? "online" : "offline")}
              </option>)}
            </select>
          </label>
          {!host.online && <p>{t("offlineHint")}</p>}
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
