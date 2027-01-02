import { useCallback, useEffect, useRef, useState } from "react";
import { AppWindow, Puzzle } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { useTranslation } from "react-i18next";
import { browserAccess, watchBrowserAccess } from "../../api/browserAccess";
import { strings } from "../../consts/strings";
import { sessionPath, withSidePane } from "../../lib/workspaceRoutes";
import { detectBridge, sendChromePairing } from "../../../../../device-control/extension-client/bridge";
import { ChromeTimer } from "../../../../../device-control/extension-client/ChromeGuide";
import { chromeHosts, readChromeResponse, type ChromeHost } from "./chromeBridge";

interface Request {
  id: string;
  expires: number;
  local: boolean;
  hosts: ChromeHost[];
}

type View =
  | { state: "request"; request: Request; busy?: boolean }
  | { state: "waiting"; id: string; expires: number }
  | { state: "retained"; status: "available" | "waiting" | "private"; id: string; expires: number; busy?: boolean }
  | { state: "failed"; expires?: number };

async function readRequest(sessionId: string, signal: AbortSignal): Promise<View | undefined> {
  const response = await browserAccess(sessionId, signal, { action: "check" });
  if (!response.ok || response.status === 204) return;
  const data = await readChromeResponse(response);
  const expires = typeof data.expires_at === "string" ? Date.parse(data.expires_at) : NaN;
  if (!data.request_id || typeof data.request_id !== "string" || !(expires > Date.now())) return;
  const status: unknown = data.retained_tab;
  if (status === "available" || status === "waiting" || status === "private") {
    return { state: "retained", status, id: data.request_id, expires };
  }
  if (status !== undefined) return;
  if (data.waiting_for_tab === true) return { state: "waiting", id: data.request_id, expires };
  const local = Boolean(await detectBridge());
  let hosts: ChromeHost[] = [];
  if (!local) {
    try {
      const inventory = await chromeHosts(signal);
      const items = inventory.ok ? (await readChromeResponse(inventory)).hosts : undefined;
      if (Array.isArray(items)) hosts = items.filter((item: unknown): item is ChromeHost =>
        typeof item === "object" && item !== null && "online" in item && item.online === true &&
        "id" in item && typeof item.id === "string" && "label" in item && typeof item.label === "string");
    } catch {
      // A missing host inventory still leaves the owner free to decline.
      signal.throwIfAborted();
    }
  }
  return { state: "request", request: { id: data.request_id, expires, local, hosts } };
}

// Mounted above the visible conversation. The prompt cannot be created from
// message text. A UI approval prepares one pairing, then Chrome asks which tab.
export function BrowserAccessPrompt({ sessionId }: { sessionId: string }) {
  const { t } = useTranslation();
  const labels = strings.browserAccess;
  const [view, setView] = useState<View>();
  const decision = useRef<AbortController>();
  const query = useRef<AbortController>();
  // A busy extension can retry the same one-use pairing, never a second grant.
  const retry = useRef<{ id: string; grant: Record<string, unknown> }>();

  const deliver = useCallback(async (id: string, signal: AbortSignal, grant: Record<string, unknown>) => {
    signal.throwIfAborted();
    retry.current = { id, grant };
    const expires = await sendChromePairing(sessionId, signal, grant);
    if (typeof expires !== "number" || !(expires > Date.now())) throw new Error();
    if (!signal.aborted) {
      retry.current = undefined;
      setView({ state: "waiting", id, expires });
    }
  }, [sessionId]);

  const refresh = useCallback(async (changed?: string, retryDelivery = false) => {
    if (decision.current || (changed && changed !== sessionId)) return;
    query.current?.abort();
    const controller = new AbortController();
    query.current = controller;
    const { signal } = controller;
    try {
      const next = await readRequest(sessionId, signal);
      if (signal.aborted) return;
      if (next?.state === "waiting" && next.id === retry.current?.id) {
        setView({ state: "failed", expires: next.expires });
        if (retryDelivery) {
          decision.current = controller;
          await deliver(next.id, signal, retry.current.grant);
        }
        return;
      }
      retry.current = undefined;
      setView(next);
    } catch {
      // Hide unverified prompts. Keep an approved pairing retryable until expiry.
      if (!signal.aborted && !retry.current) setView(undefined);
    } finally {
      if (decision.current === controller) decision.current = undefined;
    }
  }, [deliver, sessionId]);

  useEffect(() => {
    const unsubscribe = watchBrowserAccess(changed => { void refresh(changed); });
    void refresh();
    return () => {
      unsubscribe();
      query.current?.abort();
      decision.current?.abort();
      decision.current = undefined;
      retry.current = undefined;
    };
  }, [refresh]);

  const waitingForInstall = view?.state === "request" && !view.request.local && !view.request.hosts.length;
  useEffect(() => {
    // A sleeping phone can miss the expiry event even when there was no
    // outstanding request at the time. Refresh the decision, never approve.
    const resume = () => { if (!document.hidden) void refresh(); };
    document.addEventListener("visibilitychange", resume);
    if (waitingForInstall || view?.state === "retained") window.addEventListener("focus", resume);
    return () => {
      document.removeEventListener("visibilitychange", resume);
      window.removeEventListener("focus", resume);
    };
  }, [refresh, waitingForInstall, view?.state]);

  const dismiss = useCallback(() => {
    query.current?.abort();
    decision.current?.abort();
    decision.current = undefined;
    retry.current = undefined;
    setView(undefined);
  }, []);

  useEffect(() => {
    const expiry = view?.state === "request" ? view.request.expires : view?.expires;
    if (!expiry) return;
    const timer = window.setTimeout(() => {
      if (view?.state === "retained" && view.status === "waiting") void refresh();
      else dismiss();
    }, Math.max(0, expiry - Date.now()));
    return () => { window.clearTimeout(timer); };
  }, [dismiss, refresh, view]);

  async function answer(request: Request, approve: boolean, host?: string) {
    if (decision.current || request.expires <= Date.now()) return;
    query.current?.abort();
    const controller = new AbortController();
    const { signal } = controller;
    decision.current = controller;
    setView({ state: "request", request, busy: true });
    try {
      const response = await browserAccess(sessionId, signal, approve
        ? { action: "approve", request_id: request.id, host_id: host }
        : { action: "decline", request_id: request.id });
      if (!response.ok) throw new Error();
      if (!approve) {
        if (!signal.aborted) setView(undefined);
        return;
      }
      const grant = await readChromeResponse(response);
      if (!host) {
        await deliver(request.id, signal, grant);
        return;
      }
      const expires = typeof grant.expires_at === "string" ? Date.parse(grant.expires_at) : NaN;
      if (!(expires > Date.now())) throw new Error();
      if (!signal.aborted) setView({ state: "waiting", id: request.id, expires });
    } catch {
      if (!signal.aborted) setView({ state: "failed", expires: request.expires });
    } finally {
      if (decision.current === controller) decision.current = undefined;
    }
  }

  async function decideReturn(request: Extract<View, { state: "retained" }>, action: "resume" | "forget") {
    if (decision.current || request.expires <= Date.now()) return;
    query.current?.abort();
    const controller = new AbortController();
    decision.current = controller;
    setView({ ...request, busy: true });
    try {
      const response = await browserAccess(sessionId, controller.signal, { action, request_id: request.id });
      if (!response.ok && response.status !== 409) throw new Error();
      if (controller.signal.aborted) return;
      decision.current = undefined;
      await refresh();
    } catch {
      if (!controller.signal.aborted) setView({ state: "failed", expires: request.expires });
    } finally {
      if (decision.current === controller) decision.current = undefined;
    }
  }

  if (!view) return null;
  if (view.state === "retained") {
    const waiting = view.status === "waiting";
    return (
      <section className="flex max-h-[45%] shrink-0 flex-wrap items-center gap-3 overflow-auto border-b border-wc-default bg-wc-surface-raised px-4 py-3"
        aria-label={t(labels.expired)} aria-live="polite" aria-busy={Boolean(view.busy)}>
        <div className="min-w-0 flex-1 basis-64">
          <h3 className="text-sm font-semibold text-wc-text-primary">{t(waiting ? labels.checkingTab : labels.expired)}</h3>
          <p className="mt-1 text-xs leading-5 text-wc-text-secondary">{t(waiting ? labels.reopen : view.status === "private" ? labels.finish : labels.again)}</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button type="button" variant="secondary" size="sm" disabled={view.busy} onClick={() => { void decideReturn(view, "forget"); }}>{t(labels.forget)}</Button>
          {!waiting && <Button type="button" size="sm" disabled={view.busy} onClick={() => { void decideReturn(view, "resume"); }}>{t(labels.resume)}</Button>}
        </div>
      </section>
    );
  }
  const request = view.state === "request" ? view.request : undefined;
  const busy = view.state === "request" && view.busy;
  const setupRoute = sessionPath(sessionId, "messages") + withSidePane("", { kind: "devices", sessionId }) + "&chromeStart=install";

  return (
    <section className="flex max-h-[45%] shrink-0 flex-wrap items-center gap-3 overflow-auto border-b border-wc-default bg-wc-surface-raised px-4 py-3"
      aria-label={t(labels.title)} aria-live="polite" aria-busy={busy}>
      {view.state === "waiting" ? <Puzzle className="size-5 shrink-0 text-wc-accent" aria-hidden /> :
        <AppWindow className="size-5 shrink-0 text-wc-accent" aria-hidden />}
      <div className="min-w-0 flex-1 basis-64">
        <h3 className="text-sm font-semibold text-wc-text-primary">{t(view.state === "waiting" ? labels.choose : labels.title)}</h3>
        <p className="mt-1 text-xs leading-5 text-wc-text-secondary">
          {t(view.state === "waiting" ? labels.instructions : view.state === "failed" ? labels.failed : labels.scope)}
        </p>
        {waitingForInstall && <a className="mt-1 inline-block text-sm text-wc-accent underline" href={setupRoute}>{t(labels.setup)}</a>}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {view.state === "waiting" && <ChromeTimer until={view.expires} label={t(strings.chromeConnection.expires)} />}
        {request ? <>
          <Button type="button" variant="secondary" size="sm" disabled={busy} onClick={() => void answer(request, false)}>{t(labels.decline)}</Button>
          {request.local && <Button type="button" size="sm" disabled={busy} onClick={() => void answer(request, true)}>{t(labels.approve)}</Button>}
          {request.hosts.map(host => <Button key={host.id} type="button" size="sm" disabled={busy} onClick={() => void answer(request, true, host.id)}>{t(labels.remote, { machine: host.label })}</Button>)}
        </> : <Button type="button" variant="secondary" size="sm" onClick={dismiss}>{t(labels.dismiss)}</Button>}
        {(waitingForInstall || view.state === "failed") && <Button type="button" size="sm" onClick={() => void refresh(undefined, true)}>{t(labels.check)}</Button>}
      </div>
    </section>
  );
}
