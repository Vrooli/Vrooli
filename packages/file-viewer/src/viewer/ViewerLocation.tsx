import { useEffect, useMemo, useRef, useState, type KeyboardEvent as ReactKeyboardEvent, type ReactNode } from "react";
import { ChevronDown, ChevronRight, FileText, FolderOpen, Search, X } from "lucide-react";
import { Popover, PopoverParts, usePopover } from "@vrooli/react-component-library/Popover/1";

import { useFileViewerText } from "../i18n/context.js";
import { strings } from "../i18n/strings.js";
import { cn } from "../lib/classnames.js";
import { basename, dirname, joinPath, pathTrail, separatorFor, type PathCrumb } from "../lib/paths.js";
import type { PreviewListing } from "../source/types.js";
import { ViewerCopyButton, ViewerIconButton, viewerBreadcrumbClass, viewerBreadcrumbCurrentClass } from "../preview/renderers/ViewerControls.js";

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
  return (
    <div className="flex flex-col gap-1">
      <p className="m-0 break-all px-2 pb-1 pt-1 font-mono text-[11px] leading-relaxed text-fv-text-muted" dir="auto">{path}</p>
      <ViewerCopyButton label={t(strings.viewer.copyPath)} value={path} data-testid="file-preview-copy-path" row />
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
          <span className="min-w-0 max-w-[40%] truncate font-mono text-[11px] text-fv-text-muted" dir="auto">
            {trail.prefix}{trail.parent}{trail.parent ? sep : ""}
          </span>
          <span className="min-w-0 truncate text-xs font-semibold text-fv-text-primary" dir="auto">{trail.name}</span>
          <ChevronDown aria-hidden="true" className="h-3 w-3 shrink-0 text-fv-text-faint" />
        </button>
      </PathMenu>
    </span>
  );
}

/** A standalone trigger for a directory or archive whose location is breadcrumbs. */
export function PathMenuButton({ path, recentFiles, testId, compact = false }: { path: string; recentFiles?: RecentViewerFile[]; testId?: string; compact?: boolean }) {
  const { t } = useFileViewerText();
  const label = t(strings.viewer.pathMenu, { path });
  return (
    <PathMenu path={path} recentFiles={recentFiles}>
      {compact ? (
        <button
          type="button"
          data-testid={testId}
          aria-label={label}
          title={label}
          className="inline-flex size-7 shrink-0 items-center justify-center rounded-full text-fv-text-muted outline-none transition hover:bg-fv-surface-input hover:text-fv-text-primary focus-visible:ring-2 focus-visible:ring-fv-accent"
        >
          <ChevronDown aria-hidden="true" className="h-3.5 w-3.5" />
        </button>
      ) : (
        <ViewerIconButton type="button" data-testid={testId} aria-label={label} title={label}>
          <ChevronDown />
        </ViewerIconButton>
      )}
    </PathMenu>
  );
}

export interface PathHistoryItem {
  path: string;
  label?: string;
  isDirectory?: boolean;
}

export interface PathPillProps {
  path: string;
  directory: boolean;
  crumbs: PathCrumb[];
  listing?: PreviewListing | null;
  recentFiles?: RecentViewerFile[];
  history?: PathHistoryItem[];
  parentPath?: string | null;
  onNavigate: (path: string) => void;
  pathMenuTestId?: string;
}

interface PillOption {
  id: string;
  label: string;
  meta?: string;
  path: string;
  group: "suggestions" | "matches" | "history";
  isDirectory: boolean;
  onSelect: () => void;
  testId?: string;
}

/**
 * The one navigation pill used by the viewer header. At rest it presents the
 * current breadcrumb/path inside a single rounded container with a search
 * trigger at the leading edge. Pressing the trigger swaps the same pill for a
 * path field with a grouped dropdown of suggested, matching and historical
 * destinations.
 */
export function PathPill({
  path,
  directory,
  crumbs,
  listing,
  recentFiles,
  history,
  parentPath,
  onNavigate,
  pathMenuTestId,
}: PathPillProps) {
  const { t } = useFileViewerText();
  const [editing, setEditing] = useState(false);
  const [query, setQuery] = useState("");
  const [activeIndex, setActiveIndex] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);
  const rootRef = useRef<HTMLDivElement>(null);
  const baseDirectory = directory ? (listing?.resolvedPath ?? path) : (parentPath ?? dirname(path) ?? "");
  const trimmed = query.trim();

  useEffect(() => {
    setEditing(false);
    setQuery("");
  }, [path]);
  useEffect(() => {
    if (!editing) return;
    inputRef.current?.focus();
    inputRef.current?.select();
  }, [editing]);
  useEffect(() => {
    if (!editing) return;
    const closeOutside = (event: MouseEvent) => {
      if (!rootRef.current?.contains(event.target as Node)) setEditing(false);
    };
    document.addEventListener("mousedown", closeOutside);
    return () => { document.removeEventListener("mousedown", closeOutside); };
  }, [editing]);
  useEffect(() => { setActiveIndex(0); }, [query, editing]);

  const options = useMemo<PillOption[]>(() => {
    // The field opens prefilled with the current path so it can be edited in
    // place. While it still holds exactly that path the lists stay unfiltered;
    // typing replaces the selection and then narrows the suggestions.
    const prefilled = trimmed !== "" && trimmed === path.trim();
    const needle = prefilled ? "" : trimmed.toLowerCase();
    const matchesNeedle = (label: string, meta?: string) => !needle || label.toLowerCase().includes(needle) || (meta ?? "").toLowerCase().includes(needle);
    const result: PillOption[] = [];
    const seen = new Set<string>();
    const add = (option: PillOption) => {
      if (seen.has(option.path)) return;
      seen.add(option.path);
      result.push(option);
    };
    const navigate = (target: string) => () => { onNavigate(target); };
    const absolute = /^(?:\/|~\/|\\\\|[A-Za-z]:[\\/])/.test(trimmed);
    const target = trimmed ? (absolute || !baseDirectory ? trimmed : joinPath(baseDirectory, trimmed)) : "";

    const entries = listing?.entries ?? [];
    const entryMatches = trimmed && !prefilled
      ? entries.filter((entry) => entry.name.toLowerCase().includes(needle)).slice(0, 8).map((entry) => {
        const entryPath = joinPath(baseDirectory, entry.name);
        const isDirectory = entry.entryType === "directory" || entry.kind === "directory";
        return {
          id: `entry:${entryPath}`,
          label: entry.name,
          meta: entryPath,
          path: entryPath,
          group: "matches" as const,
          isDirectory,
          onSelect: navigate(entryPath),
          testId: "file-preview-path-match",
        };
      })
      : [];

    const parentSuggestion = parentPath && parentPath !== path ? {
      id: `parent:${parentPath}`,
      label: t(directory ? strings.viewer.pathSearchParentFolder : strings.viewer.pathSearchContainingFolder),
      meta: parentPath,
      path: parentPath,
      group: "suggestions" as const,
      isDirectory: true,
      onSelect: navigate(parentPath),
      testId: directory ? "file-preview-path-parent" : "file-preview-open-folder",
    } : null;

    const historyOptions = [
      ...(recentFiles ?? []).map((file) => ({
        id: `recent:${file.path}`,
        label: file.name,
        meta: file.meta ?? file.path,
        path: file.path,
        group: "history" as const,
        isDirectory: false,
        onSelect: () => { file.onSelect(); setEditing(false); setQuery(""); },
        testId: "file-preview-path-history",
      })),
      ...(history ?? []).map((item) => ({
        id: `history:${item.path}`,
        label: item.label || basename(item.path),
        meta: item.path,
        path: item.path,
        group: "history" as const,
        isDirectory: item.isDirectory === true,
        onSelect: navigate(item.path),
        testId: "file-preview-path-history",
      })),
    ].filter((item) => matchesNeedle(item.label, item.meta));

    if (parentSuggestion && matchesNeedle(parentSuggestion.label, parentSuggestion.meta)) add(parentSuggestion);
    const hasExactEntry = entryMatches.some((match) => match.path === target);
    if (trimmed && !prefilled && target && !hasExactEntry) {
      add({
        id: `typed:${target}`,
        label: t(strings.viewer.pathSearchOpenPath, { path: target }),
        meta: target,
        path: target,
        group: "suggestions",
        isDirectory: false,
        onSelect: () => { onNavigate(target); setEditing(false); setQuery(""); },
        testId: "file-preview-path-open-query",
      });
    }
    for (const match of entryMatches) add(match);
    for (const item of historyOptions) add(item);
    return result;
  }, [baseDirectory, directory, history, listing?.entries, onNavigate, parentPath, path, recentFiles, t, trimmed]);

  const choose = (option: PillOption) => {
    option.onSelect();
    setEditing(false);
    setQuery("");
  };
  const submitTyped = () => {
    const absolute = /^(?:\/|~\/|\\\\|[A-Za-z]:[\\/])/.test(trimmed);
    const target = trimmed ? (absolute || !baseDirectory ? trimmed : joinPath(baseDirectory, trimmed)) : "";
    if (!target) return;
    onNavigate(target);
    setEditing(false);
    setQuery("");
  };
  const onInputKeyDown = (event: ReactKeyboardEvent<HTMLInputElement>) => {
    if (event.key === "ArrowDown") {
      event.preventDefault();
      setActiveIndex((index) => options.length ? (index + 1) % options.length : 0);
      return;
    }
    if (event.key === "ArrowUp") {
      event.preventDefault();
      setActiveIndex((index) => options.length ? (index - 1 + options.length) % options.length : 0);
      return;
    }
    if (event.key === "Enter") {
      event.preventDefault();
      // While the field still holds the current path, Enter keeps the operator
      // on that path (submit) instead of accepting a suggestion they did not pick.
      const prefilled = trimmed !== "" && trimmed === path.trim();
      const active = options[activeIndex];
      if (!prefilled && active) choose(active);
      else submitTyped();
      return;
    }
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      setEditing(false);
      setQuery("");
    }
  };

  let lastGroup: PillOption["group"] | null = null;
  return (
    <div ref={rootRef} className="relative min-w-0 flex-1">
      <div
        data-testid="file-preview-location-pill"
        className={cn(
          "flex min-h-9 min-w-0 items-center gap-0.5 rounded-full border bg-fv-surface-input/45 pe-1 ps-1 transition-colors",
          editing ? "border-fv-accent" : "border-fv-default",
        )}
      >
        {editing ? (
          <>
            <span aria-hidden="true" className="inline-flex size-7 shrink-0 items-center justify-center text-fv-text-muted">
              <Search className="h-3.5 w-3.5" />
            </span>
            <input
              ref={inputRef}
              data-testid="file-preview-path-input"
              role="combobox"
              aria-expanded="true"
              aria-controls="file-preview-path-options"
              aria-autocomplete="list"
              aria-label={t(strings.viewer.pathSearchAria)}
              placeholder={t(strings.viewer.pathSearchPlaceholder)}
              value={query}
              onChange={(event) => { setQuery(event.target.value); }}
              onKeyDown={onInputKeyDown}
              className="min-w-0 flex-1 bg-transparent px-0.5 text-base text-fv-text-primary outline-none placeholder:text-fv-text-faint sm:text-xs"
              dir="auto"
            />
            <button
              type="button"
              data-testid="file-preview-path-close"
              aria-label={t(strings.viewer.pathSearchClose)}
              title={t(strings.viewer.pathSearchClose)}
              onClick={() => { setEditing(false); setQuery(""); }}
              className="inline-flex size-7 shrink-0 items-center justify-center rounded-full text-fv-text-muted outline-none transition hover:bg-fv-surface-input hover:text-fv-text-primary focus-visible:ring-2 focus-visible:ring-fv-accent"
            >
              <X aria-hidden="true" className="h-3.5 w-3.5" />
            </button>
          </>
        ) : (
          <>
            <button
              type="button"
              data-testid="file-preview-path-search-toggle"
              aria-label={t(strings.viewer.pathSearchAria)}
              title={t(strings.viewer.pathSearchAria)}
              onClick={() => { setEditing(true); setQuery(path); }}
              className="inline-flex size-7 shrink-0 items-center justify-center rounded-full text-fv-text-muted outline-none transition hover:bg-fv-surface-input hover:text-fv-text-primary focus-visible:ring-2 focus-visible:ring-fv-accent"
            >
              <Search aria-hidden="true" className="h-3.5 w-3.5" />
            </button>
            {directory ? (
              <>
                <div className="min-w-0 flex-1 overflow-hidden">
                  {crumbs.length
                    ? <PreviewBreadcrumbs crumbs={crumbs} onNavigate={onNavigate} embedded />
                    : <span className="block truncate px-1.5 text-xs font-semibold text-fv-text-primary" dir="auto">{path}</span>}
                </div>
                <PathMenuButton path={path} recentFiles={recentFiles} testId={pathMenuTestId} compact />
              </>
            ) : (
              <CompactPath path={path} recentFiles={recentFiles} />
            )}
          </>
        )}
      </div>
      {editing && (
        <div
          id="file-preview-path-options"
          data-testid="file-preview-path-options"
          role="listbox"
          aria-label={t(strings.viewer.pathSearchAria)}
          className="absolute inset-x-0 top-full z-40 mt-1 max-h-80 overflow-y-auto rounded-xl border border-fv-default bg-fv-surface-raised p-1.5 shadow-xl"
        >
          {options.length === 0 ? (
            <p className="px-2 py-3 text-center text-xs text-fv-text-muted">{t(strings.viewer.pathSearchSuggestions)}</p>
          ) : options.map((option, index) => {
            const heading = option.group !== lastGroup
              ? option.group === "suggestions" ? t(strings.viewer.pathSearchSuggestions)
                : option.group === "matches" ? t(strings.viewer.pathSearchMatches)
                  : t(strings.viewer.pathSearchHistory)
              : null;
            lastGroup = option.group;
            const active = index === activeIndex;
            return (
              <div key={option.id}>
                {heading && (
                  <p className="px-2 pb-1 pt-2 text-[10px] font-semibold uppercase tracking-[0.08em] text-fv-text-faint first:pt-1">
                    {heading}
                  </p>
                )}
                <button
                  type="button"
                  role="option"
                  aria-selected={active}
                  data-testid={option.testId}
                  onMouseEnter={() => { setActiveIndex(index); }}
                  onClick={() => { choose(option); }}
                  className={cn(
                    "flex w-full min-w-0 items-center gap-2 rounded-lg px-2 py-1.5 text-start outline-none transition",
                    active ? "bg-fv-surface-input text-fv-text-primary" : "text-fv-text-secondary hover:bg-fv-surface-input",
                  )}
                >
                  {option.isDirectory
                    ? <FolderOpen aria-hidden="true" className="h-3.5 w-3.5 shrink-0 text-fv-accent" />
                    : <FileText aria-hidden="true" className="h-3.5 w-3.5 shrink-0 text-fv-text-muted" />}
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-xs font-medium">{option.label}</span>
                    {option.meta && <span className="block truncate text-[11px] text-fv-text-muted" dir="auto">{option.meta}</span>}
                  </span>
                </button>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}

/**
 * Breadcrumbs for a directory. Deep trees collapse their middle into one
 * menu rather than shrinking every segment; the current folder is plain text
 * so it never looks like another destination.
 */
export function PreviewBreadcrumbs({ crumbs, onNavigate, embedded = false }: { crumbs: PathCrumb[]; onNavigate: (path: string) => void; embedded?: boolean }) {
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
      className={cn(
        "flex min-w-0 flex-1 items-center gap-0.5 overflow-x-auto whitespace-nowrap [scrollbar-width:none] [&::-webkit-scrollbar]:hidden",
        embedded ? "min-h-7 gap-0" : "min-h-8",
      )}
    >
      {collapsed.shown.map((crumb, index) => {
        const last = index === collapsed.shown.length - 1;
        const showEllipsis = index === 1 && collapsed.hidden.length > 0;
        const rootCrumb = index === 0;
        return (
          <span
            key={crumb.path}
            className={cn(
              "flex min-w-0 items-center gap-0.5",
              embedded ? (rootCrumb || last ? "shrink-0" : "shrink") : "shrink-0",
            )}
          >
            {index > 0 && <ChevronRight aria-hidden="true" className="h-3 w-3 shrink-0 text-fv-text-faint rtl:rotate-180" />}
            {showEllipsis && <>
              <HiddenCrumbs crumbs={collapsed.hidden} onNavigate={onNavigate} />
              <ChevronRight aria-hidden="true" className="h-3 w-3 shrink-0 text-fv-text-faint rtl:rotate-180" />
            </>}
            {last ? (
              <span
                aria-current="location"
                className={cn(viewerBreadcrumbCurrentClass, embedded ? "min-h-7 min-w-0 max-w-48 shrink-0 truncate px-1" : "max-w-52")}
                title={current}
                dir="auto"
              ><bdi>{crumb.label}</bdi></span>
            ) : (
              <button
                type="button"
                onClick={() => { onNavigate(crumb.path); }}
                className={cn(
                  viewerBreadcrumbClass,
                  embedded ? cn("min-h-7 min-w-0 max-w-40 truncate px-1", !rootCrumb && "shrink") : "max-w-44 truncate",
                )}
                title={crumb.path}
              ><bdi>{crumb.label}</bdi></button>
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
