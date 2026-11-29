import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { Check, ChevronDown, ChevronRight, Clipboard, FileText, FolderOpen } from "lucide-react";
import { Popover, PopoverParts, usePopover } from "@vrooli/react-component-library/Popover/1";

import { useFileViewerText } from "../i18n/context.js";
import { strings } from "../i18n/strings.js";
import { cn } from "../lib/classnames.js";
import { copyText } from "../lib/clipboard.js";
import { pathTrail, separatorFor, type PathCrumb } from "../lib/paths.js";
import { ViewerButton, ViewerIconButton, viewerBreadcrumbClass, viewerBreadcrumbCurrentClass } from "../preview/renderers/ViewerControls.js";

/** One file the host remembers opening, offered from the path menu. */
export interface RecentViewerFile {
  id: string;
  path: string;
  /** The file name, already reduced for display. */
  name: string;
  /** Where it lives, e.g. the parent folder or session label. */
  meta?: string;
  active?: boolean;
  onSelect: () => void;
}

interface PathMenuProps {
  path: string;
  recentFiles?: RecentViewerFile[];
  children: ReactNode;
}

/**
 * The path trigger and its menu: the one place a person can copy the full
 * path or jump back to a recently opened file.
 *
 * Anchored rather than modal — the menu belongs to the path it describes, so
 * it opens below it instead of covering the preview. On a phone the library
 * presents the same content as a bottom sheet.
 */
function PathMenu({ path, recentFiles, children }: PathMenuProps) {
  const { t } = useFileViewerText();
  return (
    <Popover placement="bottom-start" inline>
      <PopoverParts.Trigger asChild>{children}</PopoverParts.Trigger>
      <PopoverParts.Content role="dialog" aria-label={t(strings.viewer.pathMenu, { path })} className="fv-viewer w-[min(22rem,calc(100vw-2rem))] p-2" data-testid="file-preview-path-menu">
        <PathMenuBody path={path} recentFiles={recentFiles} />
      </PopoverParts.Content>
    </Popover>
  );
}

function PathMenuBody({ path, recentFiles }: { path: string; recentFiles?: RecentViewerFile[] }) {
  const { t } = useFileViewerText();
  const { setOpen } = usePopover();
  const [copied, setCopied] = useState(false);
  const timer = useRef<number | undefined>(undefined);
  useEffect(() => () => { if (timer.current !== undefined) window.clearTimeout(timer.current); }, []);

  const copy = async () => {
    if (await copyText(path)) {
      setCopied(true);
      if (timer.current !== undefined) window.clearTimeout(timer.current);
      timer.current = window.setTimeout(() => { setCopied(false); }, 1600);
    }
  };

  return (
    <div className="flex flex-col gap-1">
      <p className="m-0 break-all px-2 pb-1 pt-1 font-mono text-[11px] leading-relaxed text-fv-text-muted" dir="auto">{path}</p>
      <ViewerButton type="button" variant="secondary" onClick={() => { void copy(); }} data-testid="file-preview-copy-path" className="w-full justify-start">
        {copied ? <Check className="h-4 w-4 text-fv-success" aria-hidden="true" /> : <Clipboard className="h-4 w-4" aria-hidden="true" />}
        {copied ? t(strings.viewer.copied) : t(strings.viewer.copyPath)}
      </ViewerButton>
      {recentFiles && recentFiles.length > 0 && (
        <section className="mt-1 border-t border-fv-default pt-1" aria-label={t(strings.viewer.recentFiles)}>
          <p className="px-2 pb-1 pt-1.5 text-[11px] font-semibold uppercase tracking-wide text-fv-text-faint">{t(strings.viewer.recentFiles)}</p>
          <ul className="m-0 flex list-none flex-col gap-0.5 p-0">
            {recentFiles.map((file) => (
              <li key={file.id}>
                <button
                  type="button"
                  data-testid="file-preview-recent"
                  aria-current={file.active ? "page" : undefined}
                  onClick={() => { file.onSelect(); setOpen(false); }}
                  className={cn(
                    "flex w-full min-w-0 items-center gap-2 rounded-md px-2 py-1.5 text-start outline-none transition hover:bg-fv-surface-input focus-visible:ring-2 focus-visible:ring-fv-accent",
                    file.active ? "bg-fv-accent/10" : undefined,
                  )}
                >
                  <FileText aria-hidden="true" className={cn("h-4 w-4 shrink-0", file.active ? "text-fv-accent" : "text-fv-text-muted")} />
                  <span className="min-w-0 flex-1">
                    <span className={cn("block truncate text-xs", file.active ? "font-semibold text-fv-accent" : "font-medium text-fv-text-primary")}>{file.name}</span>
                    {file.meta && <span className="block truncate text-[11px] text-fv-text-muted" dir="auto">{file.meta}</span>}
                  </span>
                </button>
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  );
}

/**
 * A file's path in one line. The name never truncates; the retained parent
 * segments are the only part allowed to shrink, and distant ancestors become
 * a leading ellipsis. The whole line is the menu trigger.
 */
export function CompactPath({ path, recentFiles, className }: { path: string; recentFiles?: RecentViewerFile[]; className?: string }) {
  const { t } = useFileViewerText();
  const trail = useMemo(() => pathTrail(path), [path]);
  const sep = separatorFor(path);
  return (
    <span className="fv-popover-host">
      <PathMenu path={path} recentFiles={recentFiles}>
        <button
          type="button"
          data-testid="file-preview-path"
          title={path || undefined}
          aria-label={t(strings.viewer.pathMenu, { path })}
          className={cn(
            "group flex min-h-8 min-w-0 flex-1 items-center gap-1 rounded-md px-1.5 text-start outline-none transition hover:bg-fv-surface-input focus-visible:ring-2 focus-visible:ring-fv-accent",
            className,
          )}
        >
          <FolderOpen aria-hidden="true" className="h-3.5 w-3.5 shrink-0 text-fv-text-faint" />
          <span className="min-w-0 truncate font-mono text-[11px] text-fv-text-muted" dir="auto">
            {trail.prefix}{trail.parent}{trail.parent ? sep : ""}
          </span>
          <span className="shrink-0 truncate text-xs font-semibold text-fv-text-primary" dir="auto">{trail.name}</span>
          <ChevronDown aria-hidden="true" className="h-3 w-3 shrink-0 text-fv-text-faint" />
        </button>
      </PathMenu>
    </span>
  );
}

/** A standalone trigger for a directory or archive whose location is breadcrumbs. */
export function PathMenuButton({ path, recentFiles, testId }: { path: string; recentFiles?: RecentViewerFile[]; testId?: string }) {
  const { t } = useFileViewerText();
  return (
    <PathMenu path={path} recentFiles={recentFiles}>
      <ViewerIconButton type="button" data-testid={testId} aria-label={t(strings.viewer.pathMenu, { path })} title={t(strings.viewer.pathMenu, { path })}>
        <ChevronDown />
      </ViewerIconButton>
    </PathMenu>
  );
}

/**
 * Breadcrumbs for a directory. Deep trees collapse their middle into one
 * menu rather than shrinking every segment; the current folder is plain text
 * so it never looks like another destination.
 */
export function PreviewBreadcrumbs({ crumbs, onNavigate }: { crumbs: PathCrumb[]; onNavigate: (path: string) => void }) {
  const { t } = useFileViewerText();
  const collapsed = useMemo(() => {
    if (crumbs.length <= 5) return { hidden: [] as PathCrumb[], shown: crumbs };
    const root = crumbs[0];
    return root
      ? { hidden: crumbs.slice(1, -3), shown: [root, ...crumbs.slice(-3)] }
      : { hidden: [] as PathCrumb[], shown: crumbs };
  }, [crumbs]);
  const current = collapsed.shown.at(-1)?.path ?? "";
  return (
    <nav
      aria-label={t(strings.documentPreview.navigation)}
      data-testid="file-preview-breadcrumbs"
      className="flex min-h-8 min-w-0 flex-1 items-center gap-0.5 overflow-x-auto whitespace-nowrap [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
    >
      {collapsed.shown.map((crumb, index) => {
        const last = index === collapsed.shown.length - 1;
        const showEllipsis = index === 1 && collapsed.hidden.length > 0;
        return (
          <span key={crumb.path} className="flex min-w-0 shrink-0 items-center gap-0.5">
            {index > 0 && <ChevronRight aria-hidden="true" className="h-3 w-3 shrink-0 text-fv-text-faint rtl:rotate-180" />}
            {showEllipsis && <>
              <HiddenCrumbs crumbs={collapsed.hidden} onNavigate={onNavigate} />
              <ChevronRight aria-hidden="true" className="h-3 w-3 shrink-0 text-fv-text-faint rtl:rotate-180" />
            </>}
            {last ? (
              <span aria-current="location" className={cn(viewerBreadcrumbCurrentClass, "max-w-52")} title={current} dir="auto"><bdi>{crumb.label}</bdi></span>
            ) : (
              <button type="button" onClick={() => { onNavigate(crumb.path); }} className={cn(viewerBreadcrumbClass, "max-w-44 truncate")} title={crumb.path}><bdi>{crumb.label}</bdi></button>
            )}
          </span>
        );
      })}
    </nav>
  );
}

function HiddenCrumbs({ crumbs, onNavigate }: { crumbs: PathCrumb[]; onNavigate: (path: string) => void }) {
  const { t } = useFileViewerText();
  return (
    <Popover placement="bottom-start" inline>
      <PopoverParts.Trigger asChild>
        <button type="button" className={viewerBreadcrumbClass} aria-label={t(strings.viewer.hiddenFolders, { count: crumbs.length })}>
          …
        </button>
      </PopoverParts.Trigger>
      <PopoverParts.Content role="dialog" aria-label={t(strings.viewer.hiddenFolders, { count: crumbs.length })} className="fv-viewer w-64 p-2">
        <HiddenCrumbList crumbs={crumbs} onNavigate={onNavigate} />
      </PopoverParts.Content>
    </Popover>
  );
}

function HiddenCrumbList({ crumbs, onNavigate }: { crumbs: PathCrumb[]; onNavigate: (path: string) => void }) {
  const { setOpen } = usePopover();
  return (
    <ul className="m-0 flex list-none flex-col gap-0.5 p-0">
      {crumbs.map((crumb) => (
        <li key={crumb.path}>
          <button
            type="button"
            onClick={() => { onNavigate(crumb.path); setOpen(false); }}
            className="flex w-full min-w-0 items-center gap-2 rounded-md px-2 py-1.5 text-start text-xs text-fv-text-secondary outline-none transition hover:bg-fv-surface-input hover:text-fv-text-primary focus-visible:ring-2 focus-visible:ring-fv-accent"
          >
            <FolderOpen aria-hidden="true" className="h-3.5 w-3.5 shrink-0 text-fv-text-faint" />
            <span className="min-w-0 flex-1 truncate" dir="auto">{crumb.label}</span>
          </button>
        </li>
      ))}
    </ul>
  );
}
