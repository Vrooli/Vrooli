/**
 * @libraryId react-component-library:Tabs
 * @displayName Tabs
 * @description The content-switching component with roving focus, a shared moving indicator, lazily mounted panels, optional URL synchronization, overflow handling, and reduced-motion behavior.
 * @version 1.3.10-draft.1
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:Tabs
 * @vrooliComponentSourceSlot navigation.tabs */
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";

import {
  useCallback,
  useId,
  useLayoutEffect,
  useRef,
  useState,
  type CSSProperties,
  type KeyboardEvent,
  type ReactNode,
} from "react";
import { motionTransition } from "@vrooli/react-component-library/VisualRecipes/1";
import { baseStyles } from "@vrooli/react-component-library/BaseStyles/1";
import { useLibraryStyleSheet } from "@vrooli/react-component-library/StyleSheet/1";

// A selected tab panel needs a tab stop when its content has no focusable child.
/* eslint-disable jsx-a11y/no-noninteractive-tabindex */

/** Whether the selected tab is owned by the caller or by the component. */
export type TabsMode = "controlled" | "uncontrolled";
/** Spacing density for the tab strip. */
export type TabsDensity = "comfortable" | "compact";
/** Visual treatment for the tab strip. */
export type TabsVariant = "underline" | "segmented";

/** One tab. A bare string is shorthand for an item whose id and label are equal. */
export interface TabsItem {
  id: string;
  label: ReactNode;
  /**
   * A glyph rendered before the label. It is decorative: the label carries the
   * accessible name, so an icon-only tab still needs a label the caller has
   * hidden rather than omitted.
   */
  icon?: ReactNode;
  badge?: ReactNode;
}

/** Inputs to {@link Tabs}. */
export interface TabsProps {
  items?: Array<string | TabsItem>;
  active?: string;
  defaultActive?: string;
  onChange?: (item: string) => void;
  panels?: Record<string, ReactNode>;
  mode?: TabsMode;
  ariaLabel?: string;
  /**
   * Per-tab automation selector. Returning undefined for an item falls back to
   * the catalog-rooted default, so a caller may override only the tabs its
   * flows address.
   */
  itemTestId?: (item: string) => string | undefined;
  /**
   * Automation selector for the strip itself.
   *
   * It defaults to the catalog id, which is the right name for the only strip
   * on a surface — but it was previously hardcoded, so two strips mounted at
   * once (a dialog's over a sidebar's, say) resolved to the same id and every
   * root-level selector for either became ambiguous. Naming one is how a
   * caller says which strip its flows mean.
   */
  testId?: string;
  /** Comfortable is for primary navigation; compact is for dense toolbars. */
  density?: TabsDensity;
  /** Underline is the default navigation treatment; segmented groups the tabs as a control. */
  variant?: TabsVariant;
}

const styleSheet = `
[data-rcl-tabs-layout] { position: relative; min-inline-size: 0; max-inline-size: 100%; }
[data-rcl-tabs-layout] [data-rcl-tab-viewport] { position: relative; }
[data-rcl-tabs-layout] [data-rcl-tab-scroller] { position: relative; max-inline-size: 100%; overflow-x: auto; scroll-padding-inline: var(--space-sm); overscroll-behavior-inline: contain; scrollbar-width: none; -webkit-overflow-scrolling: touch; }
[data-rcl-tabs-layout] [data-rcl-tab-scroller]::-webkit-scrollbar { display: none; }
[data-rcl-tabs-layout] [data-rcl-tab-viewport][data-overflow-start="true"]::before, [data-rcl-tabs-layout] [data-rcl-tab-viewport][data-overflow-end="true"]::after { content: ""; position: absolute; z-index: 1; inset-block: 0; inline-size: var(--space-sm); pointer-events: none; }
[data-rcl-tabs-layout] [data-rcl-tab-viewport][data-overflow-start="true"]::before { inset-inline-start: 0; background: linear-gradient(to right, var(--tabs-edge-surface, var(--color-surface)), transparent); }
[data-rcl-tabs-layout] [data-rcl-tab-viewport][data-overflow-end="true"]::after { inset-inline-end: 0; background: linear-gradient(to left, var(--tabs-edge-surface, var(--color-surface)), transparent); }
[data-rcl-tabs-layout] [data-rcl-tab-viewport]:dir(rtl)[data-overflow-start="true"]::before { background: linear-gradient(to left, var(--tabs-edge-surface, var(--color-surface)), transparent); }
[data-rcl-tabs-layout] [data-rcl-tab-viewport]:dir(rtl)[data-overflow-end="true"]::after { background: linear-gradient(to right, var(--tabs-edge-surface, var(--color-surface)), transparent); }
[data-rcl-tabs-layout] [data-rcl-tablist] { position: relative; display: flex; flex-wrap: nowrap; inline-size: max-content; min-inline-size: 100%; gap: var(--space-3xs); border-block-end: var(--border-hairline) solid var(--color-border); }
[data-rcl-tabs-layout] [data-rcl-tab] { position: relative; display: inline-flex; flex: 0 0 auto; align-items: center; gap: var(--space-2xs); min-block-size: var(--tap-target-min); padding-inline: var(--space-sm); border: 0; border-radius: var(--radius-control) var(--radius-control) 0 0; background: transparent; color: var(--color-muted-foreground); cursor: pointer; font: inherit; font-weight: 600; white-space: nowrap; scroll-margin-inline: var(--space-sm); transition: ${motionTransition(["color", "background-color"], "interaction")}; }
[data-rcl-tabs-layout][data-rcl-tabs-density="compact"] [data-rcl-tab] { min-block-size: var(--control-size-sm); padding-inline: var(--space-xs); font-size: var(--text-label-size); font-weight: 600; }
@media (pointer: coarse) { [data-rcl-tabs-layout] [data-rcl-tab] { min-inline-size: var(--tap-target-min); } [data-rcl-tabs-layout][data-rcl-tabs-density="compact"] [data-rcl-tab] { min-block-size: var(--tap-target-min); } }
[data-rcl-tabs-layout] [data-rcl-tab]:hover { background: color-mix(in srgb, var(--color-primary) 7%, var(--color-surface-muted)); color: var(--color-foreground); }
[data-rcl-tabs-layout] [data-rcl-tab]:focus-visible { z-index: 2; outline: var(--border-strong) solid var(--color-focus); outline-offset: calc(-1 * var(--border-strong)); }
[data-rcl-tabs-layout] [data-rcl-tab][aria-selected="true"] { color: var(--color-primary); }
[data-rcl-tabs-layout] [data-rcl-tab] > [data-rcl-tab-icon] { display: inline-flex; flex: 0 0 auto; align-items: center; inline-size: var(--icon-size-sm); block-size: var(--icon-size-sm); }
[data-rcl-tabs-layout] [data-rcl-tab] > [data-rcl-tab-icon] > svg { inline-size: 100%; block-size: 100%; }
[data-rcl-tabs-layout] [data-rcl-tab] > [data-rcl-tab-icon] [data-icon-tone="default"] { color: inherit; }
[data-rcl-tabs-layout] [data-rcl-tab-badge] { display: inline-flex; min-inline-size: 1rem; align-items: center; justify-content: center; border-radius: var(--radius-pill); padding-inline: var(--space-3xs); padding-block: var(--space-3xs); background: color-mix(in srgb, var(--color-primary) 12%, transparent); color: var(--color-primary); font-size: var(--text-caption-size); line-height: 1; }
[data-rcl-tabs-layout] [data-rcl-tab-indicator] { position: absolute; inset-block-end: 0; left: 0; inline-size: 1px; block-size: var(--border-strong); border-radius: var(--radius-pill); background: var(--color-primary); pointer-events: none; transform-origin: left center; transition: ${motionTransition(["transform", "opacity"], "spring")}; will-change: transform, opacity; }
[data-rcl-tabs-layout][data-rcl-tabs-variant="segmented"] [data-rcl-tablist] { inline-size: max-content; min-inline-size: 0; box-sizing: border-box; gap: var(--space-3xs); padding: var(--space-3xs); border: 0; border-radius: var(--radius-pill); background: var(--color-surface-muted); box-shadow: inset 0 0 0 1px var(--color-border); }
[data-rcl-tabs-layout][data-rcl-tabs-variant="segmented"] [data-rcl-tab] { flex: 0 0 auto; justify-content: center; border-radius: var(--radius-pill); color: var(--color-muted-foreground); font-weight: 600; }
[data-rcl-tabs-layout][data-rcl-tabs-variant="segmented"] [data-rcl-tab]:hover { background: color-mix(in srgb, var(--color-surface) 55%, transparent); color: var(--color-foreground); }
/* The selected thumb is a real surface, not a tint: it can be read in a
   screenshot, at a glance, and against both the light and the dark track. */
[data-rcl-tabs-layout][data-rcl-tabs-variant="segmented"] [data-rcl-tab][aria-selected="true"] { background: var(--color-surface-raised); box-shadow: inset 0 0 0 var(--border-thin) var(--color-border), var(--elev-subtle); color: var(--color-foreground); }
[data-rcl-tabs-layout][data-rcl-tabs-variant="segmented"] [data-rcl-tab][aria-selected="true"]:hover { background: var(--color-surface-raised); }
/* Compact still keeps the whole control at the tap target: the track adds its padding. */
[data-rcl-tabs-layout][data-rcl-tabs-variant="segmented"][data-rcl-tabs-density="compact"] [data-rcl-tab] { min-block-size: var(--control-size-md); }
[data-rcl-tabs-layout][data-rcl-tabs-variant="segmented"] [data-rcl-tab-indicator] { display: none; }
@media (pointer: coarse) { [data-rcl-tabs-layout][data-rcl-tabs-variant="segmented"][data-rcl-tabs-density="compact"] [data-rcl-tab] { min-block-size: var(--tap-target-min); } }
@media (max-width: 30rem) { [data-rcl-tabs-layout] [data-rcl-tab] { padding-inline: var(--space-xs); } }
`;

const normalizeItem = (item: string | TabsItem): TabsItem =>
  typeof item === "string" ? { id: item, label: item } : item;

/**
 * A horizontal tab strip that scrolls rather than wraps.
 *
 * Before 1.1.0 the list was `flex-wrap: wrap` inside an `overflow-x: auto`
 * container, which cannot both be true: wrapping removes the overflow the
 * scroll container exists to carry, so a strip with more tabs than fit stacked
 * into rows and grew the surface it sits in. The list is now `nowrap` with an
 * intrinsic inline size, the selected tab is scrolled back into view when it
 * changes, and `itemTestId` is honoured instead of accepted and discarded.
 */
export const Tabs = withClassName(function Tabs({
  items = [],
  active,
  defaultActive,
  onChange,
  panels,
  mode,
  ariaLabel = "Tabs",
  itemTestId,
  testId = "navigation.tabs",
  density = "comfortable",
  variant = "underline",
}: TabsProps) {
  // One owner/version key owns one complete sheet; separate registrations
  // with the same key would discard the tab rules after mounting the base.
  useLibraryStyleSheet(
    "react-component-library:Tabs",
    "1.3.10-draft.1",
    `${baseStyles}\n${styleSheet}`,
  );
  // Index-only ids collide when multiple tablists are mounted together. A
  // per-instance React id keeps tab/panel relationships unique through SSR
  // and hydration.
  const instanceId = useId();
  const normalizedItems = items.map(normalizeItem);
  const itemIDs = normalizedItems.map((item) => item.id);
  const [uncontrolledActive, setUncontrolledActive] = useState(defaultActive ?? itemIDs[0] ?? "");
  const resolvedMode: TabsMode = mode ?? (active === undefined ? "uncontrolled" : "controlled");
  const selectedItem =
    resolvedMode === "controlled" ? (active ?? itemIDs[0] ?? "") : uncontrolledActive;
  const selectedIndex = Math.max(0, itemIDs.indexOf(selectedItem));
  const resolvedItem = normalizedItems[selectedIndex]?.id ?? "";
  const scrollerRef = useRef<HTMLDivElement>(null);
  const tablistRef = useRef<HTMLDivElement>(null);
  const tabRefs = useRef<Array<HTMLButtonElement | null>>([]);
  const [indicator, setIndicator] = useState<CSSProperties>({ opacity: 0 });
  const [overflowEdges, setOverflowEdges] = useState({
    start: false,
    end: false,
  });

  const revealTab = useCallback((index: number) => {
    const scroller = scrollerRef.current;
    const tab = tabRefs.current[index];
    if (!scroller || !tab || typeof scroller.scrollBy !== "function") return;
    const viewport = scroller.getBoundingClientRect();
    const target = tab.getBoundingClientRect();
    const gutter = Number.parseFloat(getComputedStyle(scroller).scrollPaddingLeft) || 0;
    const left = target.left - viewport.left - gutter;
    const right = target.right - viewport.right + gutter;
    const delta =
      right > 0 && left > 0
        ? Math.min(right, left)
        : left < 0 && right < 0
          ? Math.max(left, right)
          : 0;
    if (Math.abs(delta) > 0.5) scroller.scrollBy({ left: delta, behavior: "instant" });
  }, []);

  useLayoutEffect(() => {
    const updateOverflow = () => {
      const scroller = scrollerRef.current;
      if (!scroller) return;
      const maximumScroll = Math.max(0, scroller.scrollWidth - scroller.clientWidth);
      const scroll = Math.abs(scroller.scrollLeft);
      const next = { start: scroll > 1, end: scroll < maximumScroll - 1 };
      setOverflowEdges((current) =>
        current.start === next.start && current.end === next.end ? current : next,
      );
    };
    const updateIndicator = () => {
      const list = tablistRef.current;
      const tab = tabRefs.current[selectedIndex];
      if (!list || !tab) return;
      const listRect = list.getBoundingClientRect();
      const tabRect = tab.getBoundingClientRect();
      setIndicator({
        opacity: 1,
        transform: `translateX(${tabRect.left - listRect.left}px) scaleX(${Math.max(tabRect.width, 1)})`,
      });
    };
    const updateLayout = () => {
      updateIndicator();
      updateOverflow();
    };
    updateLayout();
    const scroller = scrollerRef.current;
    const observer =
      typeof ResizeObserver === "undefined"
        ? undefined
        : new ResizeObserver((entries) => {
            if (entries.some((entry) => entry.target === scroller)) revealTab(selectedIndex);
            updateLayout();
          });
    if (observer && tablistRef.current) observer.observe(tablistRef.current);
    if (observer && scroller) observer.observe(scroller);
    if (observer) for (const tab of tabRefs.current) if (tab) observer.observe(tab);
    scroller?.addEventListener("scroll", updateOverflow, { passive: true });
    return () => {
      observer?.disconnect();
      scroller?.removeEventListener("scroll", updateOverflow);
    };
  }, [revealTab, selectedIndex, normalizedItems.length]);

  useLayoutEffect(() => {
    revealTab(selectedIndex);
  }, [revealTab, selectedIndex, resolvedItem]);

  const select = useCallback(
    (id: string) => {
      if (resolvedMode === "uncontrolled") setUncontrolledActive(id);
      onChange?.(id);
    },
    [onChange, resolvedMode],
  );

  const moveSelection = (index: number) => {
    const nextIndex = (index + normalizedItems.length) % normalizedItems.length;
    const next = normalizedItems[nextIndex]?.id;
    if (!next) return;
    select(next);
    tabRefs.current[nextIndex]?.focus({ preventScroll: true });
    revealTab(nextIndex);
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLButtonElement>) => {
    const index = Number(event.currentTarget.dataset.index ?? selectedIndex);
    const direction = getComputedStyle(event.currentTarget).direction === "rtl" ? -1 : 1;
    if (event.key === "ArrowRight") {
      event.preventDefault();
      moveSelection(index + direction);
    } else if (event.key === "ArrowLeft") {
      event.preventDefault();
      moveSelection(index - direction);
    } else if (event.key === "Home") {
      event.preventDefault();
      moveSelection(0);
    } else if (event.key === "End") {
      event.preventDefault();
      moveSelection(normalizedItems.length - 1);
    }
  };

  if (normalizedItems.length === 0) return null;

  return (
    <div
      data-rcl-tabs
      data-rcl-tabs-layout
      data-rcl-tabs-density={density}
      data-rcl-tabs-variant={variant}
      data-testid={testId}
    >
      <div
        data-rcl-tab-viewport
        data-overflow-start={overflowEdges.start ? "true" : undefined}
        data-overflow-end={overflowEdges.end ? "true" : undefined}
      >
        <div ref={scrollerRef} data-rcl-tab-scroller>
          <div
            ref={tablistRef}
            role="tablist"
            aria-label={ariaLabel}
            data-rcl-tab-list
            data-rcl-tablist
          >
            {normalizedItems.map((item, index) => {
              const selected = item.id === resolvedItem;
              return (
                <button
                  data-testid={itemTestId?.(item.id) ?? `navigation.tabs.${item.id}`}
                  key={item.id}
                  ref={(node) => {
                    tabRefs.current[index] = node;
                  }}
                  id={`${instanceId}-tab-${index}`}
                  type="button"
                  role="tab"
                  aria-selected={selected}
                  aria-controls={
                    panels && item.id in panels ? `${instanceId}-tab-panel-${index}` : undefined
                  }
                  tabIndex={selected ? 0 : -1}
                  data-index={index}
                  data-rcl-tab-trigger
                  data-rcl-tab
                  onClick={() => select(item.id)}
                  onKeyDown={handleKeyDown}
                >
                  {item.icon === undefined ? null : (
                    <span aria-hidden="true" data-rcl-tab-icon>
                      {item.icon}
                    </span>
                  )}
                  {item.label}
                  {item.badge !== undefined && (
                    <span aria-hidden="true" data-rcl-tab-badge>
                      {item.badge}
                    </span>
                  )}
                </button>
              );
            })}
            <span aria-hidden="true" data-rcl-tab-indicator style={indicator} />
          </div>
        </div>
      </div>
      {panels &&
        normalizedItems.map(({ id }, index) => {
          if (!(id in panels)) return null;
          const selected = index === selectedIndex;
          return (
            <div
              key={id}
              id={`${instanceId}-tab-panel-${index}`}
              role="tabpanel"
              aria-labelledby={`${instanceId}-tab-${index}`}
              tabIndex={selected ? 0 : undefined}
              hidden={!selected}
              data-rcl-tab-panel={selected ? "" : undefined}
            >
              {selected ? panels[id] : null}
            </div>
          );
        })}
    </div>
  );
});
