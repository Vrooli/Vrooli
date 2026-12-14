import { ArrowLeft, ArrowRight, Globe, Loader2, RotateCw } from "lucide-react";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { strings } from "../../consts/strings";

export function browserDestination(value: string): string | undefined {
  const address = value.trim();
  if (!address || /\s/.test(address)) return undefined;
  // Bare hosts, including host:port, are convenient on a phone keyboard.
  const bare = !address.includes("://");
  try {
    const url = new URL(bare ? `https://${address}` : address);
    if (!["http:", "https:"].includes(url.protocol) || url.username || url.password) return undefined;
    if (bare && !url.hostname.includes(".") && !url.hostname.startsWith("[") && url.hostname !== "localhost") return undefined;
    return url.href;
  } catch {
    return undefined;
  }
}

interface ManagedBrowserNavigationProps {
  start: boolean;
  profileName?: string;
  value: string;
  busy: boolean;
  opening: boolean;
  starting?: boolean;
  readOnly: boolean;
  error?: string;
  onChange: (value: string) => void;
  onNavigate: (destination: string) => void;
  history?: (operation: BrowserHistoryOperation) => void;
  edited?: boolean;
  startActions?: ReactNode;
  onForward?: () => void;
  canGoForwardFromStart?: boolean;
}

export type BrowserHistoryOperation = "go-back" | "go-forward" | "reload";

export function ManagedBrowserNavigation({
  start, profileName, value, busy, opening, starting, readOnly, error, onChange, onNavigate, history, edited, startActions, onForward, canGoForwardFromStart,
}: ManagedBrowserNavigationProps) {
  const { t: translateRaw } = useTranslation();
  const t = translateRaw as (key: string) => string;
  const toolbar = !start;
  const destination = browserDestination(value);
  const field = (
    <form aria-label={t(strings.workspaceBrowserNavigation.form)}
      className={`flex min-w-0 items-center gap-1 border border-wc-default px-1 focus-within:border-wc-accent ${toolbar ? "flex-1 rounded-lg bg-wc-surface-base" : "shrink-0 rounded-xl bg-wc-surface-raised sm:gap-2"}`}
      onSubmit={(event) => {
        event.preventDefault();
        if (destination && !busy && !readOnly && (start || edited)) onNavigate(destination);
      }}>
      {!toolbar && <Globe className="ms-2 size-4 shrink-0 text-wc-text-secondary" aria-hidden="true" />}
      <input type="text" inputMode="url" autoCapitalize="none" autoCorrect="off" autoComplete="off" spellCheck={false}
        value={value} readOnly={readOnly} onFocus={(event) => { if (!readOnly && !start) event.currentTarget.select(); }}
        onChange={(event) => onChange(event.currentTarget.value)}
        aria-label={t(strings.workspaceBrowserNavigation.url)} placeholder={toolbar || readOnly ? t(strings.workspaceBrowserNavigation.browserAddress) : t(strings.workspaceBrowserNavigation.enterAddress)} dir="ltr"
        className={`min-w-0 flex-1 bg-transparent px-1 text-wc-text-primary outline-none placeholder:text-wc-text-secondary ${toolbar ? "h-8 text-sm [@media(pointer:coarse)]:text-base" : "h-10 text-base sm:text-sm"}`} />
      {!readOnly && (start || edited || opening) ? <IconButton type="submit" size={toolbar ? "xs" : "sm"} denseTapTarget={toolbar} variant={start ? "primary" : "ghost"} aria-label={t(strings.workspaceBrowserNavigation.go)}
        title={t(strings.workspaceBrowserNavigation.go)} disabled={busy || !destination}>
        {opening ? <Loader2 className="animate-spin motion-reduce:animate-none" aria-hidden="true" /> : <ArrowRight aria-hidden="true" />}
      </IconButton> : history && <IconButton type="button" size="xs" denseTapTarget className="wc-browser-toolbar-page-action" surface="ghost" aria-label={t(strings.workspaceBrowserNavigation.reload)} title={t(strings.workspaceBrowserNavigation.reload)}
        disabled={busy} onClick={() => history("reload")}><RotateCw aria-hidden="true" /></IconButton>}
    </form>
  );

  if (toolbar) return (
    <div className="flex min-w-0 flex-1 items-center gap-1">
      {history && <nav aria-label={t(strings.workspaceBrowserNavigation.history)} className="wc-browser-toolbar-page-action shrink-0">
        <IconButton type="button" size="sm" surface="ghost" aria-label={t(strings.workspaceBrowserNavigation.back)} title={t(strings.workspaceBrowserNavigation.pageBack)}
          disabled={busy} onClick={() => history("go-back")}><ArrowLeft aria-hidden="true" /></IconButton>
      </nav>}
      {field}
      {opening && <span role="status" className="sr-only">{t(strings.workspaceBrowserNavigation.opening)}</span>}
    </div>
  );

  return (
    <div className="min-h-0 flex-1 overflow-auto rounded-xl border border-wc-default bg-wc-surface-raised">
      <div className="mx-auto flex min-h-full w-full max-w-lg flex-col justify-start px-4 py-7 sm:justify-center sm:px-8">
        {start && <div className="mb-4 flex items-center gap-3 sm:mb-5">
          <span className="grid size-10 shrink-0 place-items-center rounded-xl bg-wc-accent/10 text-wc-accent">
            <Globe className="size-5" aria-hidden="true" />
          </span>
          <div className="min-w-0">
            <h2 className="text-lg font-semibold leading-tight text-wc-text-primary">{t(strings.workspaceBrowserNavigation.openTitle)}</h2>
            <p className="mt-1 text-xs text-wc-text-secondary sm:text-sm">Browser Automation Studio{profileName ? ` · ${profileName}` : ""}</p>
          </div>
        </div>}
        {field}
        {start && <p role={error ? "alert" : "status"} className="mt-2 text-xs leading-relaxed text-wc-text-secondary">
          {error || (opening ? t(strings.workspaceBrowserNavigation.opening) : starting ? t(strings.workspaceBrowserNavigation.starting) : readOnly ? t(strings.workspaceBrowserNavigation.driverCanOpen) : t(strings.workspaceBrowserNavigation.getStarted))}
        </p>}
        {start && onForward && canGoForwardFromStart && <IconButton type="button" size="sm" aria-label={t(strings.workspaceTargetCommand.forward)} title={t(strings.workspaceTargetCommand.forward)} disabled={busy} onClick={onForward}>
          <ArrowRight aria-hidden="true" />
        </IconButton>}
        {start && startActions && <div className="mt-3 flex flex-wrap items-center gap-2 border-t border-wc-default pt-2">{startActions}</div>}
      </div>
    </div>
  );
}
