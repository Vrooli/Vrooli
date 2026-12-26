/**
 * @libraryId react-component-library:CollectionList
 * @displayName CollectionList
 * @description Field-driven collection rows with token-native hierarchy and accessible semantic statuses.
 * @version 1.3.13
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/* eslint-disable jsx-a11y/no-static-element-interactions */
/** @vrooliComponentSource react-component-library:CollectionList
 * @vrooliComponentSourceSlot data-display.collection-list */
import {
  Fragment,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactElement,
  type ReactNode,
} from "react";
import {
  useCollection,
  type UseCollectionOptions,
  type CollectionRowState,
} from "@vrooli/react-component-library/useCollection/1";
import { VirtualList, type VirtualListHandle } from "@vrooli/react-component-library/VirtualList/1";
import { ContextMenu, type ContextMenuItem } from "@vrooli/react-component-library/ContextMenu/1";
import { BulkActionBar } from "@vrooli/react-component-library/BulkActionBar/1";
import { CardShell } from "@vrooli/react-component-library/CardShell/1";
import { SwipeActions } from "@vrooli/react-component-library/SwipeActions/1";
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";
import { useStrings } from "@vrooli/react-component-library/useLocale/1";
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import { StatusBadge, type StatusTone } from "@vrooli/react-component-library/StatusBadge/1";
/** Keep a decorative leading visual separate from the reader's text column. */
export function CollectionRowBody({
  leading,
  children,
}: {
  leading?: ReactNode;
  children: ReactNode;
}) {
  if (!leading) return <>{children}</>;
  return (
    <div data-rcl-collection-body="leading">
      {leading}
      <div>{children}</div>
    </div>
  );
}

/** Literal, top-level record fields for serializable collection compositions. */
export interface CollectionListFields {
  key: string;
  title: string;
  description?: string;
  meta?: string;
  status?: string;
  statusTone?: string;
  testId?: string;
}
const defaultFields: CollectionListFields = {
  key: "id",
  title: "title",
  description: "description",
  meta: "meta",
};
function fieldValue(item: unknown, field: string | undefined): unknown {
  if (
    !field ||
    !item ||
    typeof item !== "object" ||
    !Object.prototype.hasOwnProperty.call(item, field)
  )
    return undefined;
  return (item as Record<string, unknown>)[field];
}
function isStatusTone(value: string): value is StatusTone {
  return ["neutral", "primary", "success", "warning", "danger", "info"].includes(value);
}
function fieldText(item: unknown, field: string | undefined): string {
  const value = fieldValue(item, field);
  return typeof value === "string" || typeof value === "number" ? String(value) : "";
}
export interface CollectionGroup {
  key: string;
  label: string;
  /** Longer identifying label used only when distinct groups share the same short label. */
  qualifiedLabel?: string;
}

export interface CollectionListProps<T, Items extends readonly T[] = readonly T[]>
  extends Omit<UseCollectionOptions<T>, "getKey"> {
  items: readonly T[] & Items;
  /** Use fields for JSON fixtures, or retain the custom key and renderer ports. */
  fields?: CollectionListFields;
  /** Literal record fields searched case-insensitively; custom search takes precedence. */
  searchFields?: string[];
  /** Group by a record field or a derived label. Groups follow first appearance.
   * Sorting stays within groups. Counts reflect the current filter and query. */
  groupBy?: string | ((item: T) => string | CollectionGroup);
  getKey?: (item: T) => string;
  renderItem?: (item: T, state: CollectionRowState) => ReactNode;
  virtualize?:
    | boolean
    | {
        estimateItemHeight?: number;
        overscan?: number;
        /** Restore the viewport when the virtual list remounts. */
        initialScrollTop?: number;
        onScrollPositionChange?: (scrollTop: number) => void;
      };
  height?: number | string;
  /** The open detail record, independent of keyboard cursor and bulk selection. */
  currentKey?: string;
  /** Flat, compact rows for queues and navigation beside a detail pane. */
  appearance?: "cards" | "rows";
  /** Openable rows preview three lines. Use full when opening does not reveal the complete text. */
  descriptionDisplay?: "preview" | "full";
  label: string;
  empty?: ReactNode;
  loading?: boolean;
  error?: { message: string; onRetry?: () => void };
  toolbar?: ReactNode;
  bulkBar?: "docked" | "floating" | "none";
  className?: string;
}
export const CollectionList = withClassName(function CollectionList<
  T,
  const Items extends readonly T[],
>({
  items,
  renderItem,
  groupBy,
  getKey: suppliedGetKey,
  fields = defaultFields,
  searchFields,
  virtualize = false,
  height = "100%",
  label,
  currentKey,
  appearance = "cards",
  descriptionDisplay,
  empty = "Nothing here yet.",
  loading = false,
  error,
  toolbar,
  bulkBar = "docked",
  className,
  ...options
}: CollectionListProps<T, Items>) {
  const strings = useStrings();
  const getKey = useCallback(
    (item: T) => {
      if (suppliedGetKey) return suppliedGetKey(item);
      const value = fieldValue(item, fields.key);
      if ((typeof value !== "string" && typeof value !== "number") || String(value).length === 0) {
        throw new Error(
          `CollectionList requires a nonempty string or numeric key in field "${fields.key}"`,
        );
      }
      return String(value);
    },
    [suppliedGetKey, fields.key],
  );
  const renderRow =
    renderItem ??
    ((item: T) => {
      const meta = fieldText(item, fields.meta);
      const status = fieldText(item, fields.status);
      const tone = fieldText(item, fields.statusTone);
      const testId = fieldText(item, fields.testId);
      return (
        <div data-rcl-collection-content data-testid={testId || undefined}>
          <strong data-rcl-collection-title>{fieldText(item, fields.title)}</strong>
          {fieldText(item, fields.description) && (
            <p data-rcl-collection-description>{fieldText(item, fields.description)}</p>
          )}
          {(meta || status) && (
            <div data-rcl-collection-annotations>
              {meta && <span data-rcl-collection-meta>{meta}</span>}
              {status && (
                <StatusBadge tone={isStatusTone(tone) ? tone : "neutral"}>{status}</StatusBadge>
              )}
            </div>
          )}
        </div>
      );
    });
  const defaultEnterOn = options.actions?.length
    ? (["shortcut"] as const)
    : (["long-press", "shortcut"] as const);
  const requestedEnterOn = options.selection?.enterOn ?? defaultEnterOn;
  const enterOn = options.actions?.length
    ? requestedEnterOn.filter((trigger) => trigger !== "long-press")
    : requestedEnterOn;
  const fieldSearch = useCallback(
    (item: T, query: string) => {
      const term = query.trim().toLocaleLowerCase();
      return (
        !term ||
        (searchFields ?? []).some((field) =>
          fieldText(item, field).toLocaleLowerCase().includes(term),
        )
      );
    },
    [searchFields],
  );
  const virtualController = useRef<VirtualListHandle>(null);
  // Keep headings out of the cursor, selection and action models. Reorder
  // records before the hook so virtual and keyboard order always agree.
  const grouped = useMemo(() => {
    if (!groupBy) return;
    const groups = new Map<string, { title: CollectionGroup; rows: T[] }>();
    const membership = new Map<T, CollectionGroup>();
    const labels = new Set<string>();
    const ambiguous = new Set<string>();
    for (const item of items) {
      const value = typeof groupBy === "string" ? fieldText(item, groupBy) : groupBy(item);
      const title = typeof value === "string" ? { key: value, label: value } : value;
      let group = groups.get(title.key);
      if (!group) {
        if (labels.has(title.label)) ambiguous.add(title.label);
        labels.add(title.label);
        group = { title, rows: [] };
        groups.set(title.key, group);
      }
      group.rows.push(item);
      membership.set(item, group.title);
    }
    const rows = Array.from(groups.values()).flatMap((group) =>
      options.sort ? group.rows.sort(options.sort) : group.rows,
    );
    return { rows, membership, ambiguous };
  }, [items, groupBy, options.sort]);
  const collection = useCollection(grouped?.rows ?? items, {
    ...options,
    sort: grouped ? undefined : options.sort,
    onRevealRow: virtualize
      ? (key) => {
          virtualController.current?.scrollToKey(key);
          options.onRevealRow?.(key);
        }
      : options.onRevealRow,
    search: options.search ?? (searchFields ? fieldSearch : undefined),
    getKey,
    // A virtualized list lays its rows out inside its own ul/li, so the hook adds no list roles.
    structure: options.structure ?? (virtualize ? "hosted" : "list"),
    selection: options.selection ? { ...options.selection, enterOn } : { mode: "none", enterOn },
  });
  const headings = useMemo(() => {
    if (!grouped) return;
    const starts = new Map<T, { label: string; count: number }>();
    let current: { group: CollectionGroup; label: string; count: number } | undefined;
    for (const item of collection.rows) {
      const group = grouped.membership.get(item);
      if (!group?.label) continue;
      if (current?.group !== group) {
        const label = grouped.ambiguous.has(group.label)
          ? group.qualifiedLabel || group.label
          : group.label;
        current = { group, label, count: 0 };
        starts.set(item, current);
      }
      current.count++;
    }
    return starts;
  }, [grouped, collection.rows]);
  const [menuRow, setMenuRow] = useState<T | null>(null);
  const pendingMenuRow = useRef<T | null>(null);
  const [menuPosition, setMenuPosition] = useState({ x: 8, y: 8 });
  const [bulkStatus, setBulkStatus] = useState<"default" | "submitting" | "success" | "partial">(
    "default",
  );
  const [failedItems, setFailedItems] = useState<string[]>([]);
  const runBulkAction = async () => {
    const action = collection.bulk.actions[0];
    if (!action) return;
    setBulkStatus("submitting");
    setFailedItems([]);
    const outcomes = await collection.bulk.run(action.id);
    const failed = outcomes
      .filter((outcome) => outcome.status !== "success")
      .map((outcome) => outcome.id);
    setFailedItems(failed);
    setBulkStatus(failed.length > 0 ? "partial" : "success");
  };
  const [coarsePointer, setCoarsePointer] = useState(false);
  useEffect(() => {
    if (typeof window === "undefined") return;
    const query = window.matchMedia("(pointer: coarse)");
    const update = () => setCoarsePointer(query.matches);
    update();
    query.addEventListener("change", update);
    return () => query.removeEventListener("change", update);
  }, []);
  const menuItems: ContextMenuItem[] = menuRow
    ? collection.actionsFor(menuRow).map((action) => ({
        id: action.id,
        label: action.label,
        disabled: !!action.disabledReason,
        onSelect: async () => {
          await action.run();
        },
        shortcut: action.shortcut,
      }))
    : [];
  const row = (item: T) => {
    const state = collection.rowStateFor(item);
    const actions = collection.actionsFor(item);
    const swipeActions = actions
      .filter((action) => action.swipe)
      .map((action) => ({
        id: action.id,
        label: action.label,
        tone: action.tone,
        onSelect: () => {
          void action.run();
        },
      }));
    const content = (
      <CardShell
        selection={state.selection}
        isCursor={state.isCursor}
        interactive={false}
        onPress={() => options.onOpen?.(item)}
        actionsSlot={
          actions.length > 0 ? (
            <button
              type="button"
              data-rcl-row-action
              aria-label={`${label} actions`}
              title={`${label} actions`}
              onClick={(event) => {
                event.stopPropagation();
                const rect = event.currentTarget.getBoundingClientRect();
                setMenuRow(item);
                setMenuPosition({ x: rect.right, y: rect.bottom });
              }}
            >
              ⋮
            </button>
          ) : undefined
        }
      >
        {renderRow(item, state)}
      </CardShell>
    );
    const heading = headings?.get(item);
    const rowProps = collection.getRowProps(item);
    const record = (
      <div
        {...rowProps}
        role={heading ? undefined : (rowProps.role as string | undefined)}
        style={{ inlineSize: "100%", minInlineSize: 0 }}
        data-rcl-collection-key={state.key}
        data-rcl-collection-last={item === collection.rows[collection.rows.length - 1] || undefined}
        aria-current={state.key === currentKey ? "true" : undefined}
        onPointerDown={() => {
          pendingMenuRow.current = item;
        }}
        onPointerUp={() => {
          pendingMenuRow.current = null;
        }}
        onPointerCancel={() => {
          pendingMenuRow.current = null;
        }}
        onClickCapture={(event) => {
          if ((event.target as HTMLElement).closest("[data-rcl-row-action]")) return;
          if (collection.selectionMode) {
            event.preventDefault();
            event.stopPropagation();
            state.selection.onToggleSelect?.();
          }
        }}
        onContextMenu={(event) => {
          event.preventDefault();
          setMenuRow(item);
          setMenuPosition({ x: event.clientX, y: event.clientY });
        }}
      >
        {coarsePointer && swipeActions.length > 0 ? (
          <SwipeActions actions={swipeActions} label={`${label} actions`}>
            {content}
          </SwipeActions>
        ) : (
          content
        )}
      </div>
    );
    if (!heading) return record;
    return (
      <div role={rowProps.role as string | undefined}>
        <div data-rcl-collection-group role="heading" aria-level={3}>
          <span>{heading.label}</span>
          <span>{heading.count.toLocaleString()}</span>
        </div>
        {record}
      </div>
    );
  };
  // Only rows belong inside the collection container: a status or error beside a list
  // of list items would leave the list with children that are not list items.
  const status = loading ? (
    <div role="status">{strings("data-display.collection-list.loading", "Loading…")}</div>
  ) : error ? (
    <div role="alert">
      {error.message}
      {error.onRetry ? (
        <button
          type="button"
          data-testid="data-display.collection-list.retry"
          onClick={error.onRetry}
        >
          {strings("data-display.collection-list.retry", "Retry")}
        </button>
      ) : null}
    </div>
  ) : collection.rows.length === 0 ? (
    <div role="status">{empty}</div>
  ) : null;
  const rows = virtualize ? (
    <VirtualList
      controllerRef={virtualController}
      // The memoized rows, not a copy: a fresh array each render made the
      // list recompute its keys and layout on every parent render.
      items={collection.rows as T[]}
      renderItem={(item) => row(item)}
      getItemKey={getKey}
      estimateItemHeight={
        typeof virtualize === "object" ? virtualize.estimateItemHeight : undefined
      }
      overscan={typeof virtualize === "object" ? virtualize.overscan : undefined}
      initialScrollTop={typeof virtualize === "object" ? virtualize.initialScrollTop : undefined}
      onScrollPositionChange={
        typeof virtualize === "object" ? virtualize.onScrollPositionChange : undefined
      }
      height={height}
      className="rcl-collection-list__virtual"
    />
  ) : (
    collection.rows.map((item) => <Fragment key={getKey(item)}>{row(item)}</Fragment>)
  );
  const body = status ?? (
    <div {...collection.getContainerProps()} data-rcl-collection-container>
      {rows}
    </div>
  );
  return (
    <section
      className={`rcl-collection-list ${className ?? ""}`}
      aria-label={label}
      data-rcl-collection-appearance={appearance}
      data-rcl-collection-description-display={
        descriptionDisplay ?? (appearance === "rows" && options.onOpen ? "preview" : "full")
      }
      data-rcl-virtualized={virtualize ? "" : undefined}
    >
      <StyleSheet
        libraryId="react-component-library:CollectionList"
        version="1.3.13"
        css={`
          /* Both the field renderer and custom renderers own their row spacing. */
          .rcl-collection-list [data-rcl-card-content] {
            padding: 0;
          }
          .rcl-collection-list [data-rcl-collection-group] {
            display: flex;
            align-items: baseline;
            justify-content: space-between;
            gap: var(--space-sm);
            padding: var(--space-xs) var(--space-sm);
            background: color-mix(in srgb, var(--color-foreground) 6%, var(--color-surface));
            color: var(--color-foreground);
            font: var(--text-label);
            overflow-wrap: anywhere;
          }
          .rcl-collection-list [data-rcl-collection-group] > :last-child {
            flex: none;
            font: var(--text-caption);
            font-variant-numeric: tabular-nums;
          }
          /* Inside the row box so virtualized rows measure the same gap. */
          .rcl-collection-list [data-rcl-collection-key] {
            padding-block-end: var(--space-3xs);
          }
          .rcl-collection-list [data-rcl-card-shell][data-cursor="true"] {
            outline: none;
          }
          .rcl-collection-list
            [data-rcl-collection-container]:focus-within
            [data-rcl-card-shell][data-cursor="true"] {
            outline: 2px solid var(--color-focus);
            outline-offset: -2px;
          }
          .rcl-collection-list
            [data-rcl-collection-key][aria-current="true"]
            > [data-rcl-card-shell] {
            background: color-mix(in srgb, var(--color-primary) 9%, var(--color-surface));
            box-shadow: inset 3px 0 0 var(--color-primary);
          }
          .rcl-collection-list[data-rcl-collection-appearance="cards"]
            [data-rcl-collection-key][aria-current="true"]
            [data-rcl-collection-title] {
            color: var(--color-foreground);
            text-decoration: underline;
            text-decoration-color: var(--color-primary);
            text-underline-offset: 0.2em;
          }
          .rcl-collection-list[data-rcl-collection-appearance="rows"] [data-rcl-collection-key] {
            padding-block-end: 0;
          }
          .rcl-collection-list[data-rcl-collection-appearance="rows"]
            [data-rcl-collection-key]:not([data-rcl-collection-last]) {
            border-block-end: var(--border-hairline) solid var(--color-border);
          }
          .rcl-collection-list[data-rcl-collection-appearance="rows"] [data-rcl-card-shell] {
            border: 0;
            border-radius: 0;
            background: transparent;
            min-block-size: var(--tap-target-min);
          }
          .rcl-collection-list[data-rcl-collection-appearance="rows"]
            [data-rcl-collection-content] {
            gap: var(--space-3xs);
            padding-block: var(--space-xs);
          }
          .rcl-collection-list[data-rcl-collection-appearance="rows"]
            [data-rcl-collection-key]:hover
            [data-rcl-card-shell] {
            background: var(--color-surface-muted);
          }
          .rcl-collection-list[data-rcl-collection-appearance="rows"]
            [data-rcl-collection-key][aria-current="true"]
            [data-rcl-card-shell] {
            background: var(--color-field);
            box-shadow: inset var(--rcl-collection-selection-offset) 0 0 var(--color-primary);
          }
          .rcl-collection-list[data-rcl-collection-appearance="rows"] {
            --rcl-collection-selection-offset: 3px;
          }
          .rcl-collection-list[data-rcl-collection-appearance="rows"]:dir(rtl) {
            --rcl-collection-selection-offset: -3px;
          }
          .rcl-collection-list[data-rcl-collection-appearance="rows"] [data-rcl-collection-title] {
            font: var(--text-subtitle);
          }
          .rcl-collection-list[data-rcl-collection-appearance="rows"]
            [data-rcl-collection-description] {
            font: var(--text-body-sm);
          }
          .rcl-collection-list[data-rcl-collection-appearance="rows"] [data-rcl-collection-meta] {
            font: var(--text-label);
          }
          [data-rcl-collection-bulk="floating"] {
            position: sticky;
            inset-block-end: var(--space-md);
            z-index: 1;
          }
          [data-rcl-collection-content] {
            display: grid;
            gap: var(--space-2xs);
            min-inline-size: 0;
            padding: var(--space-sm);
            overflow-wrap: anywhere;
          }
          [data-rcl-collection-body="leading"] {
            display: grid;
            grid-template-columns: auto minmax(0, 1fr);
            align-items: center;
            column-gap: var(--space-xs);
            row-gap: inherit;
          }
          [data-rcl-collection-body="leading"] > :last-child {
            display: grid;
            row-gap: inherit;
          }
          [data-rcl-collection-content] [data-rcl-collection-heading] {
            display: grid;
            grid-template-columns: minmax(0, 1fr) auto;
            min-inline-size: 0;
          }
          [data-rcl-collection-title] {
            color: var(--color-foreground);
            font: var(--text-label);
          }
          [data-rcl-collection-description] {
            margin: 0;
            color: var(--color-muted-foreground);
            overflow-wrap: anywhere;
          }
          [data-rcl-collection-meta] {
            color: var(--color-muted-foreground);
            font: var(--text-caption);
            overflow-wrap: anywhere;
          }
          .rcl-collection-list[data-rcl-collection-description-display="preview"]
            [data-rcl-collection-description] {
            display: -webkit-box;
            -webkit-box-orient: vertical;
            -webkit-line-clamp: 3;
            overflow: hidden;
            white-space: normal;
          }
          [data-rcl-collection-annotations] {
            display: flex;
            flex-wrap: wrap;
            align-items: center;
            gap: var(--space-2xs) var(--space-xs);
            min-inline-size: 0;
          }
          .rcl-collection-list {
            display: block;
            inline-size: 100%;
            min-block-size: 0;
          }
          /* A virtualized list fills its container so the viewport's
             percentage height resolves and only the visible rows mount.
             Without this every wrapper was auto-height, the viewport grew to
             the full content, and every row rendered. In an auto-height
             container the chain still sizes to its content. */
          .rcl-collection-list[data-rcl-virtualized] {
            display: flex;
            flex-direction: column;
            block-size: 100%;
          }
          /* ContextMenu inserts a display:contents host. It is still an
             ancestor for selectors, even though it creates no layout box. */
          .rcl-collection-list[data-rcl-virtualized] [data-rcl-collection-region],
          .rcl-collection-list[data-rcl-virtualized] [data-rcl-collection-container],
          .rcl-collection-list[data-rcl-virtualized]
            .rcl-collection-list__virtual[data-rcl-virtual-list] {
            display: flex;
            flex: 1 1 0%;
            flex-direction: column;
            min-block-size: 0;
          }
          .rcl-collection-list__virtual[data-rcl-virtual-list] {
            border: 0;
            border-radius: 0;
            background: transparent;
            box-shadow: none;
            inline-size: 100%;
          }
          .rcl-collection-list__virtual [data-rcl-virtual-list-viewport] {
            min-block-size: 0;
            inline-size: 100%;
          }
          .rcl-collection-list__virtual [data-rcl-virtual-list-status] {
            flex: none;
            padding: var(--space-2xs) var(--space-sm);
            border-block-start: var(--border-hairline) solid var(--color-border);
          }
          .rcl-collection-list__virtual [data-rcl-virtual-list-content],
          .rcl-collection-list__virtual [data-rcl-collection-key] {
            inline-size: 100%;
          }
          .rcl-collection-list__virtual [data-rcl-virtual-list-row] {
            inline-size: 100%;
            padding: 0;
            border: 0;
            background: transparent;
            overflow: visible;
          }
        `}
      />
      <ContextMenu
        open={menuRow !== null}
        onOpenChange={(open) => {
          if (!open) setMenuRow(null);
        }}
        onOpenAt={(origin) => {
          setMenuPosition({ x: origin.x, y: origin.y });
          const pending = pendingMenuRow.current;
          if (pending) {
            setMenuRow(pending);
            return;
          }
          if (typeof document.elementFromPoint !== "function") return;
          const element = document
            .elementFromPoint(origin.x, origin.y)
            ?.closest<HTMLElement>("[data-rcl-collection-key]");
          const key = element?.dataset.rclCollectionKey;
          const row = collection.rows.find((candidate) => getKey(candidate) === key);
          if (row) setMenuRow(row);
        }}
        position={menuPosition}
        title={label}
        items={menuItems}
        closeLabel="Close menu"
        triggers={options.actions?.length ? ["contextmenu", "long-press"] : []}
      >
        <div data-rcl-collection-region>
          {toolbar}
          {body}
        </div>
      </ContextMenu>
      {bulkBar !== "none" && collection.bulk.count > 0 ? (
        <div data-rcl-collection-bulk={bulkBar}>
          <BulkActionBar
            selectedCount={collection.bulk.count}
            status={bulkStatus}
            failedItems={failedItems}
            onClear={() => {
              collection.bulk.clear();
              setBulkStatus("default");
              setFailedItems([]);
            }}
            onAction={() => void runBulkAction()}
            actionLabel={collection.bulk.actions[0]?.label}
          />
        </div>
      ) : null}
    </section>
  );
}) as <const Items extends readonly unknown[]>(
  props: CollectionListProps<Items[number], Items>,
) => ReactElement;
