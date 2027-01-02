import { ArrowLeft, Loader2, RefreshCw, X } from "lucide-react";
import { useCallback, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import type { BrowserExtensionOption } from "../../api/browserExtensions";
import { strings } from "../../consts/strings";
import { openChromeExtension, type ChromeHost, type ChromePopupState, type ChromePopupTarget } from "./chromeBridge";

export type InlineSelection = {
  extension: BrowserExtensionOption;
  host: ChromeHost;
  target: ChromePopupTarget;
};

// Only the extension owns the actions. Render plain text and return opaque IDs
// to the same host and share. Never retry a mutating action on transport loss.
export function InlineChromePopup({ selection, back, close }: {
  selection: InlineSelection; back: () => void; close: () => void;
}) {
  const { host, extension, target } = selection;
  const { t } = useTranslation();
  const labels = strings.workspaceBrowserNavigation;
  const request = useRef<AbortController>();
  const [state, setState] = useState<ChromePopupState>();
  const [busy, setBusy] = useState(true);
  const [error, setError] = useState("");
  const run = useCallback(async (action: string) => {
    if (request.current) return;
    const controller = new AbortController();
    request.current = controller;
    setBusy(true);
    setError("");
    try {
      const next = await openChromeExtension(host.id, extension.id, target, action, controller.signal);
      if (!controller.signal.aborted) setState(next);
    } catch (cause) {
      if (controller.signal.aborted) return;
      setState(undefined);
      setError(cause instanceof Error && "code" in cause && cause.code === "popup_target_changed"
        ? labels.popupTargetChanged : labels.extensionFailed);
    } finally {
      if (!controller.signal.aborted) {
        request.current = undefined;
        setBusy(false);
      }
    }
  }, [host.id, extension.id, target, labels]);
  useEffect(() => {
    void run("open");
    return () => {
      request.current?.abort();
      request.current = undefined;
    };
  }, [run]);
  return <section className="p-3" aria-busy={busy}>
    <div className="flex items-center gap-2 border-b border-wc-default pb-2">
      <button type="button" className="grid size-10 place-items-center" onClick={back} aria-label={t(labels.extensions)}><ArrowLeft className="size-4" /></button>
      {extension.icon && <img src={extension.icon} alt="" className="size-7 rounded-lg" />}
      <div className="min-w-0 flex-1">
        <h2 className="truncate text-sm font-semibold">{extension.name}</h2>
        <p className="truncate text-xs text-wc-text-secondary">{host.label}</p>
      </div>
      <button type="button" disabled={busy} onClick={() => void run("open")} className="grid size-10 place-items-center" aria-label={t(labels.reload)}>
        {busy ? <Loader2 className="size-4 animate-spin" /> : <RefreshCw className="size-4" />}
      </button>
      <button type="button" onClick={close} className="grid size-10 place-items-center" aria-label={t(labels.closeExtension)}><X className="size-4" /></button>
    </div>
    {error && <p role="alert" className="px-2 py-4 text-sm">{(t as (key: string) => string)(error)}</p>}
    <div role="status" className="break-words px-2 py-4">
      {state ? <>
        {state.title !== extension.name && <h3 className="text-base font-semibold">{state.title}</h3>}
        <p className="mt-1 whitespace-pre-line text-sm text-wc-text-secondary">{state.message}</p>
      </> : busy && t(strings.app.loading)}
    </div>
    {state?.actions.map(({id, label}) => <button key={id} type="button" disabled={busy}
      className="mb-2 min-h-11 w-full break-words rounded-lg border border-wc-default bg-wc-accent/10 px-3 py-2 text-left text-sm font-medium hover:bg-wc-accent/20 disabled:opacity-50"
      onClick={() => void run(id)}>{label}</button>)}
  </section>;
}
