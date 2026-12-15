/**
 * @libraryId react-component-library:CollectionPage
 * @displayName CollectionPage
 * @description The responsive collection workspace with page actions, filtering, a record collection, selected-item inspection, bulk actions, generic data states, and mobile collection-to-detail navigation.
 * @version 1.7.10
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { Button } from "@vrooli/react-component-library/Button/2";
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";

/** @vrooliComponentSource react-component-library:CollectionPage */
import { useStrings } from "@vrooli/react-component-library/useLocale/1";
import type { ReactNode, RefObject } from "react";
import { useLayoutEffect, useRef, useState } from "react";
import { useMediaQuery } from "@vrooli/react-component-library/useMediaQuery/1";

const splitLayout = "(min-width: 56rem)";
const singlePane = `not all and ${splitLayout}`;

/** Host toolbars and navigation must follow the same layout as the workspace. */
export function useCollectionSinglePane() {
  return useMediaQuery(singlePane);
}

export interface CollectionReaderProps {
  /** Optional supporting information, such as provenance or recovery status. */
  context?: ReactNode;
  /** Localized accessible name for the independently scrollable context. */
  contextLabel: string;
  /** With no reader the context can use the whole pane. */
  children?: ReactNode;
}

/** Use in a bounded detail pane. Key by record to reset scroll on selection.
 * Expanding context leaves the reader mounted with most of the available space. */
export function CollectionReader({ context, contextLabel, children }: CollectionReaderProps) {
  const hasReader = children != null && typeof children !== "boolean";
  return (
    <div
      data-rcl-collection-reader
      style={{
        display: "flex",
        flexDirection: "column",
        blockSize: "100%",
        minBlockSize: 0,
        minInlineSize: 0,
      }}
    >
      {context != null && typeof context !== "boolean" && (
        <div
          role="region"
          aria-label={contextLabel}
          tabIndex={0}
          style={{
            maxBlockSize: hasReader ? "40%" : "100%",
            flexShrink: 0,
            overflow: "auto",
            overflowWrap: "anywhere",
            overscrollBehavior: "contain",
          }}
        >
          {context}
        </div>
      )}
      {hasReader && <div style={{ flex: 1, minBlockSize: 0, minInlineSize: 0 }}>{children}</div>}
    </div>
  );
}

export interface CollectionPageRegions {
  /** Pass false to omit the default header and its spacing. */
  header?: ReactNode;
  /** Pass false to omit the default filter controls and their spacing. */
  filters?: ReactNode;
  collection?: ReactNode;
  /** Pagination or another action that continues the collection. */
  continuation?: ReactNode;
  bulkActions?: ReactNode;
  inspector?: ReactNode;
  /** Persistent actions belonging to the selected detail, such as a reply composer. */
  inspectorActions?: ReactNode;
  inspectorNotice?: ReactNode;
  overlays?: ReactNode;
}

export type CollectionPageMode = "controlled" | "uncontrolled";
const panel = {
  boxSizing: "border-box" as const,
  border: "1px solid var(--color-border)",
  borderRadius: "var(--radius-panel)",
  background: "var(--color-surface)",
  color: "var(--color-foreground)",
  padding: "var(--space-md)",
  minWidth: 0,
  boxShadow: "var(--elev-raised)",
};
const muted = { color: "var(--color-muted-foreground)" };
const collectionWorkspaceStyles = `
[data-rcl-collection-inspector] > [data-rcl-collection-back] { display: none; }
@media ${singlePane} {
  [data-rcl-collection-page][data-mobile-pane="inspector"] > [data-rcl-collection-filters],
  [data-rcl-collection-page][data-mobile-pane="inspector"] > [data-rcl-collection-workspace] > [data-rcl-collection-primary],
  [data-rcl-collection-page][data-mobile-pane="collection"] > [data-rcl-collection-workspace] > [data-rcl-collection-inspector] { display: none; }
  [data-rcl-collection-page][data-mobile-pane="inspector"] > [data-rcl-collection-workspace] > [data-rcl-collection-inspector] > [data-rcl-collection-back] { display: inline-flex; justify-self: start; }
}
[data-rcl-collection-workspace] { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-md); min-inline-size: 0; align-items: start; }
[data-rcl-collection-primary], [data-rcl-collection-inspector] { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-sm); min-inline-size: 0; }
[data-rcl-collection-inspector-actions] { min-inline-size: 0; padding-block-start: var(--space-xs); border-block-start: var(--border-hairline) solid var(--color-border); }
@media ${splitLayout} {
  [data-rcl-collection-workspace][data-has-inspector="true"] { grid-template-columns: minmax(16rem, 0.8fr) minmax(0, 1.6fr); }
}
/* A host that owns the header and filters can give its results the
   remaining block size. Keep the two scroll positions independent. */
[data-rcl-collection-embedded] {
  block-size: 100%;
  min-block-size: 0;
  grid-template-rows: minmax(0, 1fr);
  --rcl-collection-viewport-height: 100%;
}
[data-rcl-collection-embedded] > [data-rcl-collection-workspace] {
  align-items: stretch;
  grid-template-rows: minmax(0, 1fr);
  min-block-size: 0;
}
[data-rcl-collection-embedded] > [data-rcl-collection-workspace] > * {
  min-block-size: 0;
  overflow: auto;
  overscroll-behavior: contain;
}
[data-rcl-collection-embedded] > [data-rcl-collection-workspace] > [data-rcl-collection-inspector] {
  align-content: start;
}
/* Give readers and embedded documents the remaining space after navigation
   and actions. An iframe in an auto-sized grid row falls back to 150px. */
:where([data-rcl-collection-embedded] > [data-rcl-collection-workspace]) > [data-rcl-collection-inspector]:has(> :where([data-rcl-collection-reader], iframe:not([hidden]))) {
  display: flex;
  flex-direction: column;
}
[data-rcl-collection-embedded] > [data-rcl-collection-workspace] > [data-rcl-collection-inspector] > :is([data-rcl-collection-reader], iframe:not([hidden])) {
  flex: 1 1 0;
  min-block-size: 0;
}
[data-rcl-collection-embedded] > [data-rcl-collection-workspace] > [data-rcl-collection-primary] {
  grid-template-rows: minmax(0, 1fr);
}
[data-rcl-collection-embedded] > [data-rcl-collection-workspace] > [data-rcl-collection-primary] > [data-rcl-collection-results] {
  display: flex;
  flex-direction: column;
  min-block-size: 0;
}
[data-rcl-collection-embedded] > [data-rcl-collection-workspace] > [data-rcl-collection-primary] > [data-rcl-collection-results] > * {
  flex: none;
}
[data-rcl-collection-embedded] > [data-rcl-collection-workspace] > [data-rcl-collection-primary] > [data-rcl-collection-results] > [data-rcl-virtualized],
[data-rcl-collection-embedded] > [data-rcl-collection-workspace] > [data-rcl-collection-primary] > [data-rcl-collection-results] > :has(> [data-rcl-virtualized]) {
  flex: 1 1 auto;
  min-block-size: 0;
}
@media ${splitLayout} {
  [data-rcl-collection-embedded] > [data-has-inspector="true"] > [data-rcl-collection-primary] {
    border-inline-end: var(--border-hairline) solid var(--color-border);
  }
}
/* display:none collapses a virtual viewport to zero, evicting the opener.
   Keep its geometry while removing it from interaction and accessibility. */
@media ${singlePane} {
  [data-rcl-collection-embedded][data-mobile-pane="inspector"] > [data-rcl-collection-workspace] {
    position: relative;
  }
  [data-rcl-collection-embedded][data-mobile-pane="inspector"] > [data-rcl-collection-workspace] > [data-rcl-collection-primary] {
    display: grid;
    position: absolute;
    inset: 0;
    block-size: var(--rcl-retained-primary-height, auto);
    visibility: hidden;
    pointer-events: none;
  }
}
`;
const collectionFilterStyles = `.rcl-collection-filter{box-sizing:border-box;display:flex;flex-wrap:wrap}.rcl-collection-filter input{box-sizing:border-box}.rcl-collection-filter button{box-sizing:border-box}@media (max-width:520px){.rcl-collection-filter{flex-direction:column;flex-wrap:nowrap}.rcl-collection-filter input{flex:0 1 auto !important;width:100%}.rcl-collection-filter button{width:100%}}`;
type State =
  | "loading"
  | "refreshing"
  | "stale"
  | "empty"
  | "partial-error"
  | "fatal-error"
  | "offline"
  | "ready";
function StateView({ state, children }: { state: State; children: ReactNode }) {
  const strings = useStrings();
  if (state === "loading")
    return (
      <div role="status" style={{ ...panel, textAlign: "center" }}>
        {strings("templates.collection-page.loading", "Loading…")}
      </div>
    );
  if (state === "refreshing")
    return (
      <div role="status" style={panel}>
        <strong>{strings("templates.collection-page.refreshing", "Refreshing")}</strong>
        {children}
      </div>
    );
  if (state === "stale")
    return (
      <div style={{ display: "grid", gap: 12 }}>
        <span style={{ color: "var(--color-primary-text)" }}>
          {strings("templates.collection-page.showing-stale-data", "Showing stale data")}
        </span>
        {children}
      </div>
    );
  if (state === "empty")
    return (
      <div data-state="empty" style={{ ...panel, textAlign: "center" }}>
        {strings("templates.collection-page.nothing-here", "Nothing here")}
      </div>
    );
  if (state === "partial-error")
    return (
      <div role="status">
        {strings("templates.collection-page.partial-error", "Some sections need attention")}
        {children}
      </div>
    );
  if (state === "fatal-error")
    return (
      <div role="alert" style={{ ...panel, borderColor: "var(--color-danger)" }}>
        {strings("templates.collection-page.unable-to-load-this-page", "Unable to load this page")}
      </div>
    );
  if (state === "offline")
    return (
      <div role="status">
        {strings("templates.collection-page.offline", "Offline")}
        {children}
      </div>
    );
  return <>{children}</>;
}
export interface CollectionPageProps {
  gutter?: "none" | "page";
  state?: State;
  regions?: CollectionPageRegions;
  data?: { items?: string[]; bulkActions?: ReactNode; inspector?: ReactNode };
  mode?: CollectionPageMode;
  query?: string;
  defaultQuery?: string;
  onQueryChange?: (query: string) => void;
  onFilterSubmit?: (query: string) => void;
  /** Controlled mobile navigation; omit to retain the stacked layout. */
  mobilePane?: "collection" | "inspector";
  onMobilePaneChange?: (pane: "collection" | "inspector") => void;
  /** Preferred entry focus when the host provides navigation outside the inspector. */
  inspectorFocusRef?: RefObject<HTMLElement | null>;
  backLabel?: string;
  detailLabel?: string;
  /** Visible selected-item context above the inspector on every viewport. */
  detailTitle?: string;
  /** Keep search beside its results in a split workspace. */
  filterPlacement?: "page" | "collection";
}

export const CollectionPage = withClassName(function CollectionPage({
  state = "ready",
  regions,
  data,
  mode,
  query,
  defaultQuery = "",
  onQueryChange,
  onFilterSubmit,
  mobilePane,
  onMobilePaneChange,
  inspectorFocusRef,
  backLabel,
  detailLabel,
  detailTitle,
  filterPlacement = "page",
  gutter = "none",
}: CollectionPageProps) {
  const strings = useStrings();
  const primaryRef = useRef<HTMLDivElement>(null);
  const inspectorRef = useRef<HTMLDivElement>(null);
  const returnFocusRef = useRef<HTMLElement | null>(null);
  const listEnd = useRef<HTMLElement | null>(null);
  // Removing a mobile toolbar expands the hidden virtual viewport. Extra
  // measured rows above the opener would shift it when the toolbar returns.
  function retainGeometry() {
    const primary = primaryRef.current;
    if (narrow && resolvedPane === "collection" && primary?.clientHeight) {
      primary.style.setProperty("--rcl-retained-primary-height", primary.clientHeight + "px");
    }
  }
  const previousPane = useRef<string>();
  const narrow = useCollectionSinglePane();
  const hasInspector = (regions?.inspector ?? data?.inspector) != null;
  const resolvedPane = hasInspector ? mobilePane : mobilePane ? "collection" : undefined;
  useLayoutEffect(() => {
    const before = previousPane.current;
    previousPane.current = narrow ? resolvedPane : undefined;
    if (!narrow || !resolvedPane || before === resolvedPane) return;
    if (resolvedPane === "inspector") {
      const active = document.activeElement;
      if (active instanceof HTMLElement && primaryRef.current?.contains(active))
        returnFocusRef.current = active;
      const target = inspectorFocusRef?.current;
      if (target?.isConnected && target.getClientRects().length)
        target.focus({ preventScroll: true });
      if (!target || document.activeElement !== target) inspectorRef.current?.focus();
    } else if (before === "inspector") {
      const target = returnFocusRef.current;
      // The hidden list can expand when host navigation removes the toolbar.
      // Re-measuring virtual rows changes absolute offsets. Keep an opener
      // at the end anchored to the end when the toolbar returns.
      const viewport = listEnd.current;
      if (viewport?.isConnected && viewport.contains(target))
        viewport.scrollTop = viewport.scrollHeight;
      if (target?.isConnected && target.getClientRects().length)
        target.focus({ preventScroll: true });
      // A visible opener can become disabled or inert while details are open.
      if (target && document.activeElement === target) return;
      const primary = primaryRef.current;
      primary?.focus({ preventScroll: true });
      // Returning to a virtual list can remount the same record with a new
      // DOM node. Wait for its layout, without stealing focus from the user.
      const key = target?.closest<HTMLElement>("[data-rcl-collection-key]")?.dataset
        .rclCollectionKey;
      if (primary && key && !target?.isConnected) {
        const frame = requestAnimationFrame(() => {
          if (document.activeElement !== primary) return;
          const rows = primary.querySelectorAll<HTMLElement>("[data-rcl-collection-key]");
          const row = Array.from(rows).find((item) => item.dataset.rclCollectionKey === key);
          if (row?.getClientRects().length) row.focus({ preventScroll: true });
        });
        return () => cancelAnimationFrame(frame);
      }
    }
  }, [narrow, resolvedPane, inspectorFocusRef]);
  const [uncontrolledQuery, setUncontrolledQuery] = useState(defaultQuery);
  const resolvedMode: CollectionPageMode =
    mode ?? (query === undefined ? "uncontrolled" : "controlled");
  const resolvedQuery = resolvedMode === "controlled" ? (query ?? "") : uncontrolledQuery;
  const updateQuery = (next: string) => {
    if (resolvedMode === "uncontrolled") setUncontrolledQuery(next);
    onQueryChange?.(next);
  };
  const filterContent =
    regions?.filters === false ? null : (
      <div data-rcl-collection-filters>
        {regions?.filters ?? (
          <form
            className="rcl-collection-filter"
            role="search"
            style={{
              ...panel,
              boxSizing: "border-box",
              gap: 12,
              width: "100%",
            }}
            onSubmit={(event) => {
              event.preventDefault();
              onFilterSubmit?.(resolvedQuery);
            }}
            data-collection-page-mode={resolvedMode}
          >
            <input
              data-testid="templates.collection-page.query"
              aria-label={strings("templates.collection-page.filter-query", "Filter query")}
              placeholder={strings(
                "templates.collection-page.search-by-name-or-status-value-resolvedquery-onc",
                "Search by name or status",
              )}
              value={resolvedQuery}
              onChange={(event) => updateQuery(event.currentTarget.value)}
              style={{
                minHeight: 44,
                flex: "1 1 220px",
                minWidth: 0,
                border: "1px solid var(--color-border)",
                borderRadius: 8,
                paddingInline: 12,
                font: "inherit",
              }}
            />
            <Button data-testid="templates.collection-page.apply" type="submit" variant="primary">
              {strings("templates.collection-page.apply-filters", "Apply filters")}
            </Button>
          </form>
        )}
      </div>
    );
  return (
    <StateView state={state}>
      <StyleSheet
        libraryId="react-component-library:CollectionPage"
        version="1.7.10"
        css={collectionFilterStyles + collectionWorkspaceStyles}
      />
      <div
        data-rcl-collection-page
        data-rcl-library-id="react-component-library:CollectionPage"
        data-rcl-library-version="1.7.10"
        data-testid="templates.collection-page"
        data-rcl-collection-embedded={
          (regions?.header === false &&
            regions.filters === false &&
            (!hasInspector || mobilePane != null)) ||
          undefined
        }
        data-mobile-pane={resolvedPane}
        style={{
          display: "grid",
          gridTemplateColumns: "minmax(0, 1fr)",
          gap: "var(--space-md)",
          minWidth: 0,
          overflowWrap: "break-word",
          width: "100%",
          boxSizing: "border-box",
          padding: gutter === "page" ? "clamp(var(--space-sm), 2vw, var(--space-xl))" : undefined,
        }}
      >
        {regions?.header !== false && (
          <div data-rcl-collection-header>
            {regions?.header ?? (
              <header>
                <h1 style={{ margin: 0, fontSize: 24 }}>
                  {strings("templates.collection-page.collection", "Collection")}
                </h1>
                <p style={muted}>
                  {strings(
                    "templates.collection-page.browse-filter-and-act-on-your-resources-p-header",
                    "Browse, filter, and act on your resources.",
                  )}
                </p>
              </header>
            )}
          </div>
        )}
        {filterPlacement === "page" && filterContent}
        <div
          data-rcl-collection-workspace
          data-has-inspector={(regions?.inspector ?? data?.inspector) != null || undefined}
        >
          <div
            data-rcl-collection-primary
            ref={primaryRef}
            tabIndex={-1}
            onScrollCapture={(event) => {
              const el = event.target;
              if (
                narrow &&
                resolvedPane === "collection" &&
                el instanceof HTMLElement &&
                el.hasAttribute("data-rcl-virtual-list-viewport")
              ) {
                listEnd.current = el.scrollHeight - el.clientHeight - el.scrollTop <= 1 ? el : null;
              }
            }}
            onClickCapture={retainGeometry}
            onFocusCapture={(event) => {
              retainGeometry();
              if (resolvedPane === "collection") returnFocusRef.current = event.target;
            }}
          >
            {filterPlacement === "collection" && filterContent}
            <div data-rcl-collection-results>
              {regions?.collection ?? (
                <ul
                  aria-label={strings(
                    "templates.collection-page.collection-results",
                    "Collection results",
                  )}
                  style={{
                    ...panel,
                    display: "grid",
                    gap: 8,
                    listStyle: "none",
                    margin: 0,
                    minWidth: 0,
                  }}
                >
                  {(data?.items ?? []).map((item, index) => (
                    <li
                      key={item + String(index)}
                      style={{
                        background: "var(--color-surface-muted)",
                        borderRadius: 8,
                        padding: 12,
                        overflowWrap: "break-word",
                      }}
                    >
                      {item}
                    </li>
                  ))}
                </ul>
              )}
            </div>
            {regions?.continuation != null && (
              <div data-rcl-collection-continuation>{regions.continuation}</div>
            )}
            {regions?.bulkActions ?? data?.bulkActions}
          </div>
          {(regions?.inspector ?? data?.inspector) != null && (
            <div
              data-rcl-collection-inspector
              ref={inspectorRef}
              tabIndex={-1}
              role="region"
              aria-label={
                detailLabel ??
                detailTitle ??
                strings("templates.collection-page.detail", "Selected item details")
              }
            >
              {onMobilePaneChange && (
                <Button
                  type="button"
                  data-testid="templates.collection-page.back"
                  data-rcl-collection-back
                  variant="ghost"
                  onClick={() => onMobilePaneChange("collection")}
                >
                  {backLabel || strings("templates.collection-page.back", "Back to collection")}
                </Button>
              )}
              {detailTitle && (
                <h2
                  data-rcl-collection-detail-title
                  style={{ margin: 0, fontSize: 20, overflowWrap: "break-word" }}
                >
                  {detailTitle}
                </h2>
              )}
              {regions?.inspector ?? data?.inspector}
              {regions?.inspectorNotice != null && (
                <div data-rcl-collection-inspector-notice>{regions.inspectorNotice}</div>
              )}
              {regions?.inspectorActions != null && (
                <div data-rcl-collection-inspector-actions>{regions.inspectorActions}</div>
              )}
            </div>
          )}
        </div>
      </div>
      {regions?.overlays}
    </StateView>
  );
});
