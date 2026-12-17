import { ArrowLeft, ArrowRight, Globe, Loader2, RotateCw } from "lucide-react";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { createContext, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { strings } from "../../consts/strings";

export const BrowserNavigationSlot = createContext<HTMLDivElement | null>(null);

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
  onReset?: () => void;
  startActions?: ReactNode;
  onForward?: () => void;
  canGoForwardFromStart?: boolean;
}

export type BrowserHistoryOperation = "go-back" | "go-forward" | "reload";

export function ManagedBrowserNavigation({
  start, profileName, value, busy, opening, starting, readOnly, error, onChange, onNavigate, history, edited, onReset, startActions, onForward, canGoForwardFromStart,
}: ManagedBrowserNavigationProps) {
  const { t: translateRaw } = useTranslation();
  const t = translateRaw as (key: string) => string;
  const toolbar = !start;
  const destination = browserDestination(value);
  const field = (
    <form aria-label={t(strings.workspaceBrowserNavigation.form)}
      className={toolbar ? "m-0 flex min-w-0 flex-1 items-center pe-0.5" : "flex shrink-0 items-center gap-1 rounded-xl border border-wc-default bg-wc-surface-raised px-1 focus-within:border-wc-accent sm:gap-2"}
      onKeyDown={event => {
        if (event.key !== "Escape" || !toolbar) return;
        event.preventDefault();
        onReset?.();
        event.currentTarget.querySelector("input")?.blur();
      }}
      onSubmit={(event) => {
        event.preventDefault();
        if (destination && !busy && !readOnly && (start || edited)) onNavigate(destination);
      }}>
      {!toolbar && <Globe className="ms-2 size-4 shrink-0 text-wc-text-secondary" aria-hidden="true" />}
      <input type="text" enterKeyHint="go" inputMode="url" autoCapitalize="none" autoCorrect="off" autoComplete="off" spellCheck={false}
        value={value} readOnly={readOnly} onFocus={(event) => { if (!readOnly && !start) event.currentTarget.select(); }}
        onChange={(event) => onChange(event.currentTarget.value)}
        aria-label={t(strings.workspaceBrowserNavigation.url)} placeholder={toolbar || readOnly ? t(strings.workspaceBrowserNavigation.browserAddress) : t(strings.workspaceBrowserNavigation.enterAddress)} dir="ltr"
        className={`w-0 min-w-0 flex-1 appearance-none border-0 bg-transparent px-1 text-wc-text-primary outline-none placeholder:text-wc-text-secondary ${toolbar ? "h-8 text-sm [@media(pointer:coarse)]:text-base" : "h-10 text-base sm:text-sm"}`} />
      {!readOnly && (start || edited || opening) && <IconButton type="submit" size={toolbar ? "xs" : "sm"} denseTapTarget={toolbar} variant={start ? "primary" : "ghost"} aria-label={t(strings.workspaceBrowserNavigation.go)}
        title={t(strings.workspaceBrowserNavigation.go)} disabled={busy || !destination}>
        {opening ? <Loader2 className="animate-spin motion-reduce:animate-none" aria-hidden="true" /> : <ArrowRight aria-hidden="true" />}
      </IconButton>}
      {toolbar && <nav aria-label={t(strings.workspaceBrowserNavigation.history)} className="wc-page-buttons flex shrink-0 items-center border-s border-wc-default ps-0.5">
        {([
          ["go-back", strings.workspaceBrowserNavigation.back, ArrowLeft],
          ["go-forward", strings.workspaceTargetCommand.forward, ArrowRight],
          ["reload", strings.workspaceBrowserNavigation.reload, RotateCw],
        ] as const).map(([operation, label, Icon]) => (
          <button key={operation} type="button" aria-label={t(label)} title={t(label)}
            className="grid size-8 place-items-center rounded-full text-wc-text-secondary transition-colors hover:bg-wc-accent/10 hover:text-wc-text-primary focus-visible:outline-wc-accent disabled:opacity-40"
            disabled={busy || !history || readOnly} onClick={() => { onReset?.(); history?.(operation); }}>
            <Icon className="size-4" aria-hidden="true" />
          </button>
        ))}
      </nav>}
    </form>
  );

  if (toolbar) return (
    <div className="flex min-w-0 flex-1 items-center">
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
