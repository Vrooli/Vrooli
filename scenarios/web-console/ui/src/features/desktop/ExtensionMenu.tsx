import { InlineChromePopup, type InlineSelection } from "./InlineChromePopup";
import { ExtensionPopup } from "../../../../../device-control/extension-client/ExtensionPopup";
import { readPins, togglePin, sessionAvailability, type PopupSession, type ExtensionContext } from "../../../../../device-control/extension-client/availability";
import { ExternalLink, Pin, PinOff, Loader2, Puzzle } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { useTranslation } from "react-i18next";
import { fetchBrowserExtensions, type BrowserExtensionOption } from "../../api/browserExtensions";
import { chromeHosts, openChromeExtension, requestChromeReload, type ChromeHost } from "./chromeBridge";
import { strings } from "../../consts/strings";

export function ExtensionMenu({ context, onBrowseDesktops }: { context?: ExtensionContext; onBrowseDesktops?: (label?: string) => void }) {
  const labels = strings.workspaceBrowserNavigation;
  const [pins, setPins] = useState(readPins);
  const [active, setActive] = useState<{ name: string; session: PopupSession }>();
  const [selection, setSelection] = useState<InlineSelection>();
  const [openedDesktop, setOpenedDesktop] = useState<{ host: ChromeHost; extension: BrowserExtensionOption }>();
  const [opening, setOpening] = useState(false);
  const [failed, setFailed] = useState("");
  const [revision, refresh] = useState(0);
  const [hostState, setHostState] = useState<"pending" | "ready" | "failed">("pending");
  const [hosts, setHosts] = useState<ChromeHost[]>([]);
  const { t: translateRaw } = useTranslation();
  const t = translateRaw as (key: string) => string;
  const [open, setOpen] = useState(false);
  const [extensions, setExtensions] = useState<BrowserExtensionOption[]>();
  const [error, setError] = useState("");
  const menuRef = useRef<HTMLDivElement>(null);
  const menuDialogRef = useRef<HTMLDivElement>(null);

  const loadPins = Boolean(!open && pins.length && !extensions);
  useEffect(() => {
    if (!open && !loadPins) return;
    setError("");
    const controller = new AbortController();
    setHosts([]);
    setHostState("pending");
    if (open) chromeHosts(controller.signal).then(async (response) => {
      if (!response.ok) throw new Error();
      const { hosts } = await response.json();
      if (!Array.isArray(hosts)) throw new Error();
      if (!controller.signal.aborted) {
        setHostState("ready");
        setHosts(hosts.filter((host: ChromeHost) => host.online && host.extension_version));
      }
    }).catch(() => { if (!controller.signal.aborted) setHostState("failed"); });
    fetchBrowserExtensions(controller.signal)
      .then((items) => {
        if (controller.signal.aborted) return;
        setExtensions(items);
        setError("");
      })
      .catch((cause: unknown) => {
        if (controller.signal.aborted) return;
        setError(cause instanceof Error && cause.name === "AbortError" ? "" : t(strings.workspaceBrowserNavigation.extensionUnavailable));
      });
    return () => { controller.abort(); };
  }, [open, t, revision, loadPins]);

  useEffect(() => {
    if (!open) return;
    const onPointerDown = (event: PointerEvent) => {
      const target = event.target as Node;
      if (!menuRef.current?.contains(target) && !menuDialogRef.current?.contains(target)) setOpen(false);
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") setOpen(false);
    };
    document.addEventListener("pointerdown", onPointerDown);
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("pointerdown", onPointerDown);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [open]);

  useEffect(() => {
    if (!open) setOpenedDesktop(undefined);
  }, [open]);

  useEffect(() => {
    setSelection(undefined);
  }, [open, context?.provider, context?.targetId, context?.paneHandle]);

  const shared = context?.provider === "chrome" && context.targetId
    ? context.paneHandle ? { pane_handle: context.paneHandle } : { studio_id: context.targetId }
    : undefined;
  const inlineHosts = (extension: BrowserExtensionOption) => shared && extension.popup
    ? hosts.filter(host => host.capabilities?.includes("inline-popup") &&
      host.extension_inventory?.some(item => item.id === extension.id && item.enabled))
    : [];
  function showInline(host: ChromeHost, extension: BrowserExtensionOption) {
    if (!shared) return;
    setFailed("");
    setSelection({ host, extension, target: shared });
    if (menuDialogRef.current) menuDialogRef.current.scrollTop = 0;
  }

  async function launch(action: () => Promise<unknown>, desktop?: { host: ChromeHost; extension: BrowserExtensionOption }) {
    if (opening) return;
    setFailed("");
    setOpenedDesktop(undefined);
    setOpening(true);
    try {
      await action();
      if (desktop) {
        setOpenedDesktop(desktop);
        if (menuDialogRef.current) menuDialogRef.current.scrollTop = 0;
      }
      else setOpen(false);
    } catch (cause) {
      const code = cause instanceof Error && "code" in cause ? cause.code : undefined;
      switch (code) {
        case "popup_target_changed": setFailed(labels.popupTargetChanged); break;
        case "host_offline": case "extension_timeout": setFailed(labels.popupOffline); break;
        case "extension_update_required": setFailed(labels.popupUpdate); break;
        case "popup_unavailable":
          setFailed(labels.popupUnavailable);
          setOpenedDesktop(desktop);
          if (menuDialogRef.current) menuDialogRef.current.scrollTop = 0;
          break;
        default: setFailed(labels.extensionFailed);
      }
      setOpen(true);
    } finally {
      setOpening(false);
    }
  }

  const popup = (extension: BrowserExtensionOption) => {
    const openPopup = context?.openPopup;
    return extension.popup && context?.managed_extensions?.[extension.id] && openPopup
      ? async () => setActive({ name: extension.name, session: await openPopup(extension.id) }) : undefined;
  };

  const extensionIcon = (extension: BrowserExtensionOption, className: string) =>
    extension.icon
      ? <img src={extension.icon} alt="" className={`${className} object-cover`} />
      : <Puzzle className={`${className} p-1.5 text-wc-text-secondary`} aria-hidden="true" />;

  return (
    <div ref={menuRef} className="relative flex shrink-0 items-center">
      {extensions?.filter(extension => extension.popup && pins.includes(extension.id)).map(extension => {
        const action = popup(extension);
        return <button type="button" key={extension.id} aria-label={extension.name} title={extension.name}
          className="grid size-8 place-items-center rounded-full hover:bg-wc-accent/10"
          disabled={opening} onClick={() => {
            setFailed("");
            if (action) void launch(action);
            else setOpen(true);
          }}>
          {extensionIcon(extension, "size-5 rounded")}
        </button>;
      })}
      <button
        type="button"
        aria-label={t(strings.workspaceBrowserNavigation.extensions)}
        title={t(strings.workspaceBrowserNavigation.extensions)}
        aria-haspopup="dialog"
        aria-expanded={open}
        className={`grid size-8 place-items-center rounded-full text-wc-text-secondary transition-colors hover:bg-wc-accent/10 hover:text-wc-text-primary focus-visible:outline-wc-accent ${open ? "bg-wc-accent/10 text-wc-text-primary" : ""}`}
        onClick={() => { setFailed(""); setOpen((value) => !value); }}
      >
        <Puzzle className="size-4" aria-hidden="true" />
      </button>
      {active && <ExtensionPopup {...active} failed={t(labels.extensionFailed)} closeLabel={t(labels.closeExtension)}
        refreshLabel={t(labels.reload)} close={() => setActive(undefined)} />}
      {open && createPortal(
        <div className="fixed inset-0 z-wc-menu" onPointerDown={(event) => {
          if (event.target === event.currentTarget) setOpen(false);
        }}>
          <div
            ref={menuDialogRef}
            role="dialog"
            aria-label={t(strings.workspaceBrowserNavigation.extensions)}
            style={(() => {
              const rect = menuRef.current?.getBoundingClientRect();
              return rect ? { position: "fixed" as const, top: rect.bottom + 6, right: Math.max(8, Math.min(window.innerWidth - 348, window.innerWidth - rect.right)), maxHeight: Math.max(120, window.innerHeight - rect.bottom - 14) } : undefined;
            })()}
            className="w-[340px] max-w-[calc(100vw-16px)] max-h-[75dvh] overflow-y-auto rounded-[10px] border border-wc-default bg-wc-surface-raised text-wc-text-primary shadow-[0_10px_30px_rgba(0,0,0,0.22)]"
          >
            {selection ? <InlineChromePopup selection={selection} back={() => setSelection(undefined)} close={() => setOpen(false)} /> : <>
            <div className="flex items-center justify-between px-4 pb-1.5 pt-3">
              <h2 className="text-sm font-semibold leading-5">{t(strings.workspaceBrowserNavigation.extensions)}</h2>
            </div>
            <div className="pb-1.5">
              {!extensions && !error && (
                <p role="status" className="flex items-center gap-2 px-4 py-3 text-xs text-wc-text-secondary">
                  <Loader2 className="size-3.5 animate-spin motion-reduce:animate-none" aria-hidden="true" />
                  {t(strings.app.loading)}
                </p>
              )}
              {openedDesktop && <div className="mx-3 mb-2 rounded-lg bg-wc-accent/10 px-3 py-2 text-sm">
                <div role={failed ? "alert" : "status"}>
                  <strong className="block break-words">{openedDesktop.extension.name} · {openedDesktop.host.label}</strong>
                  {t(failed || labels.popupOpenedDesktop)}
                </div>
                {onBrowseDesktops && <button type="button" className="min-h-11 text-left font-medium text-wc-text-primary underline underline-offset-4"
                  onClick={() => { setOpen(false); onBrowseDesktops(openedDesktop.host.label); }}>
                  {t(labels.popupViewDesktop)}
                </button>}
              </div>}
              {failed && !openedDesktop && <p role="alert" className="px-4 py-3 text-xs">{t(failed)}</p>}
              {error && <p role="alert" className="px-4 py-3 text-xs text-wc-text-secondary">{error}</p>}
              {extensions?.length === 0 && <p className="px-4 py-3 text-xs text-wc-text-secondary">{t(strings.workspaceBrowserNavigation.noExtensions)}</p>}
              {extensions && extensions.length > 0 && (
                <div role="list" className="divide-y divide-wc-default">
                  {extensions.map((extension) => {
                    const current = context && sessionAvailability(context, extension);
                    const action = popup(extension);
                    const candidates = inlineHosts(extension);
                    const primary = candidates.length === 1 ? candidates[0] : undefined;
                    const pinned = pins.includes(extension.id);
                    const pinLabel = t(pinned ? labels.extensionUnpin : labels.extensionPin) + " · " + extension.name;
                    const PinIcon = pinned ? PinOff : Pin;
                    return <div role="listitem" key={extension.id} className="px-3 py-2">
                      <div className="flex items-center gap-1">
                        <button type="button" disabled={(!action && !primary) || opening}
                          className="flex min-w-0 flex-1 items-center gap-3 rounded-lg p-1 text-left enabled:hover:bg-wc-accent/10"
                          onClick={() => primary ? showInline(primary, extension) : action && void launch(action)}>
                          {extensionIcon(extension, "size-8 shrink-0 rounded-lg")}
                          <span className="min-w-0">
                            <span className="block truncate text-[13px] font-medium">{extension.name}</span>
                            <span className="block text-xs text-wc-text-secondary">
                              {current ? t(labels[current.label]) : extension.description}
                              {current?.version && " · v" + current.version}
                            </span>
                            {(action || primary) && <span className="block text-xs text-wc-accent">{t(labels.extensionOpen)}</span>}
                          </span>
                        </button>
                        {extension.popup && <button type="button" aria-label={pinLabel} title={pinLabel}
                          className="grid size-8 place-items-center rounded-full hover:bg-wc-accent/10"
                          onClick={() => setPins(togglePin(pins, extension.id))}>
                          <PinIcon className="size-4" aria-hidden="true" />
                        </button>}
                      </div>
                      <div className="ms-12 space-y-1 text-xs text-wc-text-secondary">
                        {hosts.map(host => {
                          if (primary === host) return null;
                          if (candidates.includes(host)) return <button type="button" key={host.id}
                            disabled={opening} className="block min-h-11 text-left text-wc-text-primary underline"
                            onClick={() => showInline(host, extension)}>{t(labels.extensionOpen)} · {host.label}</button>;
                          const installed = host.extension_inventory?.find(item => item.id === extension.id);
                          const status = installed
                            ? (installed.enabled ? "v" + installed.version : t(labels.extensionDisabled))
                            : t(host.inventory_status === "complete" ? labels.extensionMissing : labels.extensionUnknown);
                          const title = t(labels.extensionOther) + " · " + host.label + " · " + status;
                          return extension.popup && installed?.enabled && host.capabilities?.includes("open-extension")
                            ? <button type="button" key={host.id} disabled={opening} className="block text-left text-wc-text-primary underline"
                                onClick={() => void launch(() => context?.provider === "chrome" && context.targetId
                                  ? openChromeExtension(host.id, extension.id, context.paneHandle
                                    ? { pane_handle: context.paneHandle } : { studio_id: context.targetId })
                                  : openChromeExtension(host.id, extension.id), { host, extension })}>
                                {t(labels.extensionOpen)} · {title}
                              </button>
                            : <span key={host.id} className="block">{title}</span>;
                        })}
                        {extension.interface_url ? <a href={extension.interface_url} target="_blank" rel="noopener noreferrer"
                          className="flex items-center gap-1 hover:underline" onClick={() => setOpen(false)}>
                          {extension.interface_label || extension.name}
                          <ExternalLink className="size-3" aria-hidden="true" />
                        </a> : extension.interface_label && <span className="block">{t(labels.extensionNotConnected)} · {t(labels.extensionRouteHint)}</span>}
                      </div>
                    </div>;
                  })}
                </div>
              )}
            </div>

            {hosts.map(host => <BridgeUpdate key={host.id} host={host} onReload={() => refresh(value => value + 1)} />)}
            {extensions && <div className="px-4 pb-2 text-xs text-wc-text-secondary">
              {hostState === "failed" && t(strings.workspaceBrowserNavigation.extensionUnknown)}
              {hostState === "ready" && !hosts.length && t(strings.workspaceBrowserNavigation.extensionOffline)}
              {hosts.some(host => host.inventory_status === "partial" &&
                extensions.some(extension => !host.extension_inventory?.some(item => item.id === extension.id))) && t(strings.workspaceBrowserNavigation.extensionReview)}
            </div>}
            {onBrowseDesktops && !openedDesktop && <button type="button" className="mx-4 mb-2 text-xs font-medium text-wc-text-primary underline underline-offset-4"
                onClick={() => { setOpen(false); onBrowseDesktops(); }}>
                {t(strings.workspaceBrowserNavigation.extensionDesktop)}
              </button>}
            </>}
          </div>
        </div>,
        document.body,
      )}
    </div>
  );
}

function BridgeUpdate({ host, onReload }: { host: ChromeHost; onReload: () => void }) {
  const { t } = useTranslation();
  const [state, setState] = useState<"reloadCancelled" | "reloadBusy" | "reloadShareLost" | "offline" | "failed" | "reconnecting" | "reloadingExtension" | "reloadExtension">("reloadExtension");
  const controller = useRef<AbortController | undefined>(undefined);
  useEffect(() => () => controller.current?.abort(), []);
  if (!["update_required", "update_recommended"].includes(host.compatibility?.status ?? "")) return null;
  const busy = state === "reloadingExtension";
  async function reload() {
    const attempt = new AbortController();
    controller.current = attempt;
    setState("reloadingExtension");
    try {
      const result = await requestChromeReload(attempt.signal, host, () => window.confirm(t(strings.chromeConnection.confirmStopReload, { host: host.label })));
      if (attempt.signal.aborted) return;
      if (result.status === "reloaded") onReload();
      else setState(result.status);
    } catch {
      if (!attempt.signal.aborted) setState("failed");
    }
  }
  return <div className="px-4 pb-2 text-xs">
    <button type="button" disabled={busy} className="font-medium underline underline-offset-4" onClick={() => void reload()}>
      {t(busy ? strings.chromeConnection.reloadingExtension : strings.chromeConnection.reloadExtension)} · {host.label}
    </button>
    {!busy && state !== "reloadExtension" && <p role="status">{t(strings.chromeConnection[state])}</p>}
  </div>;
}
