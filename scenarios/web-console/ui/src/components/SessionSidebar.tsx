import { IconBadge } from "./IconBadge";
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode, type RefObject } from "react";
import { Archive, ArrowLeft, ArrowRight, ArrowUpDown, Circle, GripVertical, MessageSquareText, Pencil, Pin, PanelLeftClose, Plus, Settings, ShieldCheck, TerminalSquare, X } from "lucide-react";
import { useTranslation } from "react-i18next";
import { useLocation, useNavigate } from "react-router-dom";
import { useShallow } from "zustand/react/shallow";
import { strings } from "../consts/strings";
import { cn } from "../lib/classnames";
import { contrastingTextColor, paneAccentStyle } from "../lib/paneColor";
import { buildOriginBucketedNavigation, countWorkspaceUnreadMessages, type BuildOriginBucketedNavigationOptions } from "../lib/workspaceNavigation";
import { useActivityTime, useConversationNavigation } from "../hooks/useConversationNavigation";
import type { OriginBucketNavigation } from "../lib/workspaceNavigation";
import type { PaneMetadata, RoleMeta, SidebarOriginTab, SidebarSortMode } from "../stores/useWorkspaceStore";
import { SwipeActions, type SwipeAction } from "@vrooli/react-component-library/SwipeActions/1";
import { Menu, MenuContent, MenuLabel, MenuRadioItem, MenuTrigger } from "@vrooli/react-component-library/Menu/2";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { Tabs } from "@vrooli/react-component-library/Tabs/1";
import { useLongPress } from "../hooks/useLongPress";
import { usePressGesture } from "../hooks/usePressGesture";
import { useWorkspaceStore } from "../stores/useWorkspaceStore";
import { useMessagesViewStore } from "../stores/useMessagesViewStore";
import { useWorkspaceSync } from "../hooks/useWorkspaceSync";
import { useGroupActions } from "../hooks/useGroupActions";
import { createFailureSequenceReporter } from "../lib/errors";
// Unversioned import: this scenario tracks the library's latest release of
// the shell rather than pinning a major. web-console is the shell's primary
// consumer and is still greenfield, so taking each release as it lands is
// cheaper than discovering the drift at the next deliberate upgrade.
import { SidebarShell } from "@vrooli/react-component-library/SidebarShell/2";
import { Presence } from "@vrooli/react-component-library/Presence/1";
import { SearchInput } from "@vrooli/react-component-library/SearchInput/1";
import { CollectionList } from "@vrooli/react-component-library/CollectionList/1";
import { Stack } from "@vrooli/react-component-library/Stack/1";
import { ScrollArea } from "@vrooli/react-component-library/ScrollArea/1";
import { Text } from "@vrooli/react-component-library/Text/1";
import { useResizeObserver } from "@vrooli/react-component-library/useResizeObserver/1";
import { identifyArchive, archiveFilter as matchesArchive } from "../lib/archiveInventory";
import { Button } from "@vrooli/react-component-library/Button/2";
import TabContextMenu from "./TabContextMenu";
import GroupContextMenu from "./GroupContextMenu";
import RoleRow from "./RoleRow";
import { GroupPickerOverlay } from "./launcher/GroupPicker";
import { countArchivedSessions, listArchivedSessions, type ArchivedSession } from "../api/sessions";
import { ArchiveSessionRow } from "./ArchiveSessionRow";
import { SessionAttentionIndicator } from "./SessionAttentionIndicator";
import { SessionAttentionRollup } from "./SessionAttentionRollup";
import { AttentionInboxButton } from "./AttentionInboxButton";
import { useAttentionInboxCounts } from "../hooks/useAttentionInboxCounts";
import { DEFAULT_SETTINGS_TAB, SETTINGS_TAB_GROUPS, SETTINGS_TAB_IDS, useSettingsTabs, type SettingsTabId } from "./settings/settingsTabRegistry";
import { attentionPath, archivePath, parseWorkspaceRoute, sessionPath, settingsPath } from "../lib/workspaceRoutes";
import { useApprovals } from "../hooks/useApprovals";
import { getSessionUnreadCount, useConversationStore } from "../stores/useConversationStore";
import { useSessionActivityStore } from "../stores/useSessionActivityStore";
import { buildSessionAttentionQueue } from "./approvals/attentionQueue";
import { decisionTitle, sourceLabel } from "./approvals/approvalsFormat";
import type { NotificationBadgeSegment } from "@vrooli/react-component-library/NotificationBadge/1";

const SIDEBAR_LONG_PRESS_MS = 500;
const SIDEBAR_PRESS_MOVE_THRESHOLD = 8;
const SIDEBAR_FOOTER_ROW_CLASS =
  "flex min-h-11 min-w-0 flex-1 items-center gap-2 px-3 py-2 text-start text-sm text-wc-text-secondary hover:bg-wc-surface-raised hover:text-wc-text-primary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-wc-accent/60";

interface SessionSidebarProps {
  /** Session navigation partitioned into origin buckets (UI-owned / Programmatic
   *  / Remote), non-empty buckets only, in display order. A single "ui" bucket
   *  means only UI-origin sessions exist — the tab strip stays unmounted and the
   *  list renders exactly as it did before origin tabs. */
  buckets: OriginBucketNavigation[];
  containerRef: RefObject<HTMLElement | null>;
  isMobile: boolean;
  mobileOpen: boolean;
  isCreating?: boolean;
  onCloseMobile: () => void;
  /** Opens the drawer from an edge drag. Without it the gesture stays off. */
  onOpenMobile?: () => void;
  onOpenBeside?: (sessionId: string) => void;
  onActivatePane: (sessionId: string) => void;
  onPromoteScratchRun?: (sessionId: string) => void;
  onClosePane: (sessionId: string) => void;
  onDeletePanePermanently: (sessionId: string) => void;
  onNewTerminal: () => void;
  launcherActive?: boolean;
  onCollapseSidebar?: () => void;
  onOpenLauncher: () => void;
  onNewSessionInGroup: (groupId: string) => void;
  /** Start a waiting role's command. The row becomes a pane once it exists. */
  onStartRole: (role: RoleMeta) => void;
  /** Open the handoff composer aimed at a waiting role. */
  onHandoffToRole: (role: RoleMeta) => void;
  /** Open a waiting role's overflow menu. */
  onOpenRoleMenu: (role: RoleMeta, position: { x: number; y: number }) => void;
  onOpenArchiveDrawer?: (sessionId?: string) => void;
  /** Sidebar access to the approvals inbox; the header and collapsed toggle share it. */
  onOpenApprovals?: () => void;
  approvalsPendingCount?: number;
}

function modeLabel(viewMode: string): string {
  return viewMode === "messages" ? "Messages" : "Terminal";
}

const ORIGIN_TAB_LABEL = {
  ui: strings.sessionSidebar.originTabUi,
  programmatic: strings.sessionSidebar.originTabProgrammatic,
  remote: strings.sessionSidebar.originTabRemote,
} as const satisfies Record<SidebarOriginTab, string>;

function SidebarArchive({ sessions, total, loading, failed, retry, filter, onFilter, onBack, onOpen }: {
  sessions: ArchivedSession[];
  total: number;
  loading: boolean;
  failed: boolean;
  retry: () => void;
  filter: string;
  onFilter: (value: string) => void;
  onBack: () => void;
  onOpen?: (id?: string) => void;
}) {
  const { t, i18n } = useTranslation();
  const viewport = useResizeObserver<HTMLDivElement>();
  // Keep a burst of crashes from burying saved history. Preserve recency within each group.
  const inventory = useMemo(() => {
    const history: ArchivedSession[] = [];
    const interrupted: ArchivedSession[] = [];
    for (const row of sessions) (row.awaiting_recovery ? interrupted : history).push(row);
    return identifyArchive(history.concat(interrupted), i18n.resolvedLanguage);
  }, [sessions, i18n.resolvedLanguage]);
  const rows = useMemo(() => inventory.filter(matchesArchive(filter)), [inventory, filter]);

  return (
    <Stack data-testid="sidebar-archive-view" className="min-h-0 flex-1" gap="none">
      <div className="flex items-center gap-2 px-2 pt-2">
        <IconButton
          data-testid="sidebar-archive-back"
          aria-label={t(strings.sessionSidebar.archiveBack)}
          title={t(strings.sessionSidebar.archiveBack)}
          surface="ghost"
          shape="rounded"
          size="sm"
          onClick={onBack}
        >
          {document.documentElement.dir === "rtl" ? <ArrowRight aria-hidden /> : <ArrowLeft aria-hidden />}
        </IconButton>
        <div className="min-w-0 flex-1">
          <SearchInput shape="pill" appearance="toolbar" testId="sidebar-archive-filter" groupTestId="sidebar-archive-filter-group"
            value={filter} onValueChange={onFilter} placeholder={t(strings.sessionSidebar.archiveFilterPlaceholder)}
            aria-label={t(strings.archiveDrawer.sessionSearch)} />
        </div>
      </div>
      <ScrollArea ref={viewport.ref} className="min-h-0 flex-1">
        <CollectionList
          appearance="rows"
          label={t(strings.sessionSidebar.archive)}
          items={rows}
          renderItem={row => (
            <ArchiveSessionRow compact row={row} testId={`sidebar-archive-session-${row.id}`}
              status={row.live_session_id ? t(strings.archiveDrawer.alreadyOpen)
                : row.restore_state === "read_only" ? t(strings.sessionSidebar.archiveStateReadOnly)
                : row.restore_state === "nothing_to_restore" ? t(strings.sessionSidebar.archiveStateNothing) : undefined} />
          )}
          height={viewport.rect?.height || "45dvh"}
          virtualize={rows.length > 20 ? { estimateItemHeight: 84, overscan: 3 } : false}
          onOpen={row => onOpen?.(row.id)}
          error={failed ? { message: t(strings.sessionSidebar.archiveLoadError), onRetry: retry } : undefined}
          empty={<Stack inset="sm"><Text tone="muted" textStyle="body">{t(loading ? strings.sessionSidebar.archiveLoading : strings.sessionSidebar.archiveEmpty)}</Text></Stack>}
        />
      </ScrollArea>
      <Stack inset="sm">
        <Button variant="secondary" data-testid="sidebar-archive-search-all" onClick={() => onOpen?.()}>
          {t(strings.sessionSidebar.archiveSearchAll, { count: total })}
        </Button>
      </Stack>
    </Stack>
  );
}

function returnToActiveSession(navigate: ReturnType<typeof useNavigate>) {
  const active = useWorkspaceStore.getState().activePane;
  const mode = active ? (useMessagesViewStore.getState().viewModes[active] ?? "terminal") : "terminal";
  navigate(active ? sessionPath(active, mode) : "/new");
}

function SidebarPageHeader({ backTestId, searchTestId, placeholder, query, onQueryChange, onBack }: {
  backTestId: string;
  searchTestId: string;
  placeholder: string;
  query: string;
  onQueryChange: (value: string) => void;
  onBack: () => void;
}) {
  const { t } = useTranslation();
  return (
    <div className="flex shrink-0 items-center gap-2 px-2 pt-2">
      <IconButton
        data-testid={backTestId}
        aria-label={t(strings.sessionSidebar.archiveBack)}
        title={t(strings.sessionSidebar.archiveBack)}
        surface="ghost"
        shape="rounded"
        size="sm"
        className="shrink-0"
        onClick={onBack}
      >
        {document.documentElement.dir === "rtl" ? <ArrowRight aria-hidden /> : <ArrowLeft aria-hidden />}
      </IconButton>
      <div className="min-w-0 flex-1">
        <SearchInput
          shape="pill"
          appearance="toolbar"
          testId={searchTestId}
          groupTestId={`${searchTestId}-group`}
          value={query}
          onValueChange={onQueryChange}
          placeholder={placeholder}
          aria-label={placeholder}
        />
      </div>
    </div>
  );
}

function SidebarSettings({ section, onNavigate }: { section?: string; onNavigate?: () => void }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [query, setQuery] = useState("");
  const tabs = useSettingsTabs();
  const activeId = (SETTINGS_TAB_IDS as readonly string[]).includes(section ?? "")
    ? section as SettingsTabId
    : DEFAULT_SETTINGS_TAB;
  const needle = query.trim().toLowerCase();
  const filtered = needle
    ? tabs.filter((tab) => `${tab.label} ${tab.shortLabel} ${tab.description} ${tab.keywords} ${tab.id}`.toLowerCase().includes(needle))
    : tabs;
  const groups = SETTINGS_TAB_GROUPS.map((group) => ({
    ...group,
    label: t(group.labelKey),
    tabs: group.tabIds.flatMap((id) => {
      const tab = filtered.find((candidate) => candidate.id === id);
      return tab ? [tab] : [];
    }),
  })).filter((group) => group.tabs.length > 0);
  return (
    <div data-testid="sidebar-settings-view" className="flex min-h-0 flex-1 flex-col">
      <SidebarPageHeader
        backTestId="sidebar-settings-back"
        searchTestId="sidebar-settings-search"
        placeholder={t("settings.searchPlaceholder", { defaultValue: "Search settings" })}
        query={query}
        onQueryChange={setQuery}
        onBack={() => { returnToActiveSession(navigate); }}
      />
      {groups.length === 0 ? (
        <div data-testid="sidebar-settings-empty" className="px-4 py-6 text-center text-xs text-wc-text-muted">
          No settings match “{query.trim()}”.
        </div>
      ) : (
        <nav className="min-h-0 flex-1 overflow-y-auto px-2 pb-3 pt-1" role="tablist" aria-label={t(strings.settings.sidebarAria)}>
          {groups.map((group) => (
            <div key={group.id} role="group" aria-label={group.label} data-testid={`settings-group-${group.id}`}>
              <h3 className="mb-1 mt-4 px-3 text-[10px] font-semibold uppercase tracking-[0.12em] text-wc-text-muted first:mt-2">
                {group.label}
              </h3>
              <div className="space-y-0.5">
                {group.tabs.map((tab) => {
                  const isActive = tab.id === activeId;
                  const Icon = tab.icon;
                  return (
                    <button
                      key={tab.id}
                      data-testid={`settings-tab-${tab.id}`}
                      type="button"
                      role="tab"
                      aria-selected={isActive}
                      className={cn(
                        "flex min-h-10 w-full items-center gap-2.5 rounded-md px-3 py-1.5 text-start text-[13px] transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-wc-accent/60",
                        isActive
                          ? "bg-wc-surface-raised font-medium text-wc-text-primary"
                          : "text-wc-text-secondary/85 hover:bg-wc-surface-raised/60 hover:text-wc-text-primary",
                      )}
                      onClick={() => { navigate(settingsPath(tab.id)); onNavigate?.(); }}
                    >
                      <Icon className={cn("h-4 w-4 shrink-0", isActive ? "text-wc-accent" : "text-wc-text-muted")} aria-hidden="true" />
                      <span className="min-w-0 flex-1 truncate">{tab.label}</span>
                    </button>
                  );
                })}
              </div>
            </div>
          ))}
        </nav>
      )}
    </div>
  );
}

function SidebarAttention({ filter: filterProp, itemId, onNavigate }: { filter?: string; itemId?: string; onNavigate?: () => void }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [query, setQuery] = useState("");
  const filter = filterProp ?? "pending";
  const panes = useWorkspaceStore((s) => s.panes);
  const groups = useWorkspaceStore((s) => s.groups);
  const activities = useSessionActivityStore((s) => s.activities);
  const unreadCounts = useConversationStore(useShallow((state) => Object.fromEntries(
    panes.map((pane) => [pane.sessionId, getSessionUnreadCount(state, pane.sessionId)]),
  )));
  const groupNames = useMemo(
    () => Object.fromEntries(groups.map((group) => [group.id, group.name])),
    [groups],
  );
  const attentionSessions = useMemo(
    () => buildSessionAttentionQueue(panes, activities, unreadCounts, groupNames),
    [activities, groupNames, panes, unreadCounts],
  );
  const wantsHistory = filter === "resolved" || filter === "all" || filter === "expired";
  const { data: approvals = [], isLoading } = useApprovals({ openOnly: !wantsHistory, enabled: true });
  const rows = useMemo(() => {
    const needle = query.trim().toLowerCase();
    const includes = (value: string | undefined) => !needle || (value ?? "").toLowerCase().includes(needle);
    const sessionRows = (filter === "resolved" || filter === "expired")
      ? []
      : attentionSessions
        .filter((entry) => filter !== "needs-you" || entry.category === "needs-you")
        .filter((entry) => includes(entry.name) || includes(entry.groupName) || includes(entry.activity?.prompt?.text))
        .map((entry) => ({
          id: `session:${entry.sessionId}`,
          kind: "session" as const,
          title: entry.name,
          meta: [
            entry.groupName,
            entry.category === "needs-you"
              ? t(strings.sessionAttention.needsYou)
              : entry.category === "done"
                ? t(strings.sessionAttention.done)
                : entry.unreadCount > 0
                  ? t(strings.sessionAttention.unreadReplies, { count: entry.unreadCount })
                  : t(strings.sessionAttention.manualUnread),
          ].filter(Boolean).join(" · "),
        }));
    const approvalRows = (approvals ?? [])
      .filter((decision) => {
        if (filter === "pending" || filter === "needs-you") return decision.state === "pending";
        if (filter === "resolved") return decision.state === "answered";
        if (filter === "expired") return decision.state === "expired";
        return true;
      })
      .filter((decision) => includes(decisionTitle(decision)) || includes(decision.question) || includes(sourceLabel(decision.source)))
      .map((decision) => ({
        id: `approval:${decision.id}`,
        kind: "approval" as const,
        title: decisionTitle(decision),
        meta: [
          sourceLabel(decision.source),
          decision.state === "pending" ? t(strings.approvals.filterPending)
            : decision.state === "expired" ? t(strings.approvals.filterExpired)
              : t(strings.approvals.answered, { label: decision.answerLabel || decision.answer }),
        ].filter(Boolean).join(" · "),
      }));
    return [...sessionRows, ...approvalRows];
  }, [approvals, attentionSessions, filter, query, t]);

  return (
    <div data-testid="sidebar-attention-view" className="flex min-h-0 flex-1 flex-col">
      <SidebarPageHeader
        backTestId="sidebar-attention-back"
        searchTestId="sidebar-attention-search"
        placeholder={t(strings.sessionAttention.searchPlaceholder)}
        query={query}
        onQueryChange={setQuery}
        onBack={() => { returnToActiveSession(navigate); }}
      />
      <nav className="min-h-0 flex-1 overflow-y-auto p-2" aria-label={t(strings.sessionAttention.queueTitle)}>
        {rows.length === 0 ? (
          <div data-testid="sidebar-attention-empty" className="px-3 py-6 text-center text-xs text-wc-text-muted">
            {isLoading ? "Loading attention…" : t(query.trim() ? strings.sessionAttention.noMatches : strings.approvals.empty)}
          </div>
        ) : rows.map((item) => {
          const active = itemId === item.id;
          const Icon = item.kind === "session" ? MessageSquareText : ShieldCheck;
          return (
            <button
              key={item.id}
              type="button"
              data-testid={`sidebar-attention-item-${item.id}`}
              aria-current={active ? "page" : undefined}
              className={cn(
                "mb-0.5 flex min-h-11 w-full items-start gap-2.5 rounded-md px-2.5 py-2 text-start transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-wc-accent/60",
                active
                  ? "bg-wc-surface-raised text-wc-text-primary"
                  : "text-wc-text-secondary hover:bg-wc-surface-raised/60 hover:text-wc-text-primary",
              )}
              onClick={() => { navigate(attentionPath(filter, item.id)); onNavigate?.(); }}
            >
              <Icon className={cn("mt-0.5 h-4 w-4 shrink-0", active ? "text-wc-accent" : "text-wc-text-muted")} aria-hidden="true" />
              <span className="min-w-0 flex-1">
                <span className="block truncate text-[13px] font-medium">{item.title}</span>
                {item.meta && <span className="mt-0.5 block truncate text-[11px] text-wc-text-muted">{item.meta}</span>}
              </span>
            </button>
          );
        })}
      </nav>
    </div>
  );
}

export default function SessionSidebar({
  buckets,
  containerRef,
  isMobile,
  mobileOpen,
  isCreating,
  onCloseMobile,
  onOpenMobile,
  onOpenBeside,
  onActivatePane,
  onPromoteScratchRun,
  onClosePane,
  onDeletePanePermanently,
  onNewTerminal,
  launcherActive,
  onCollapseSidebar,
  onOpenLauncher,
  onNewSessionInGroup,
  onStartRole,
  onHandoffToRole,
  onOpenRoleMenu,
  onOpenArchiveDrawer,
  onOpenApprovals,
  approvalsPendingCount = 0,
}: SessionSidebarProps) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const location = useLocation();
  const route = parseWorkspaceRoute(location.pathname, location.search);
  const sidebarRef = useRef<HTMLDivElement>(null);
  const tabContextMenu = useWorkspaceStore((s) => s.tabContextMenu);
  const setTabContextMenu = useWorkspaceStore((s) => s.setTabContextMenu);
  const groups = useWorkspaceStore((s) => s.groups);

  // A handoff needs somewhere to go. Offering the control on a role whose
  // group holds nothing else would open a composer with no targets.
  const groupHasOtherMembers = useCallback((role: RoleMeta) => {
    const state = useWorkspaceStore.getState();
    const panesInGroup = state.panes.filter((p) => p.groupId === role.groupId).length;
    const rolesInGroup = state.roles.filter((r) => r.groupId === role.groupId).length;
    return panesInGroup + rolesInGroup > 1;
  }, []);
  const renamePaneById = useWorkspaceStore((s) => s.renamePaneById);
  const movePaneToIndex = useWorkspaceStore((s) => s.movePaneToIndex);
  const setManageGroupsOpen = useWorkspaceStore((s) => s.setManageGroupsOpen);
  const setCloseGroupTarget = useWorkspaceStore((s) => s.setCloseGroupTarget);
  // Which session the group overlay is open for, if any.
  const [assignPicker, setAssignPicker] = useState<{ sessionId: string } | null>(null);
  const setAppearanceModalPane = useWorkspaceStore((s) => s.setAppearanceModalPane);
  const sidebarSortMode = useWorkspaceStore((s) => s.sidebarSortMode);
  const setSidebarSortMode = useWorkspaceStore((s) => s.setSidebarSortMode);
  const sidebarOriginTab = useWorkspaceStore((s) => s.sidebarOriginTab);
  const setSidebarOriginTab = useWorkspaceStore((s) => s.setSidebarOriginTab);
  const sidebarView = useWorkspaceStore((s) => s.sidebarView);
  const setSidebarView = useWorkspaceStore((s) => s.setSidebarView);
  const plusButtonBehavior = useWorkspaceStore((s) => s.plusButtonBehavior);
	const viewerCounts = useWorkspaceStore((s) => s.viewerCounts);
  const { syncPaneUpdate, syncPaneMove } = useWorkspaceSync();
  const { removePaneFromGroup, assignPaneToGroup, createNamedGroup, toggleGroupCollapsed } = useGroupActions();
  const setPaneManuallyUnread = useWorkspaceStore((s) => s.setPaneManuallyUnread);

  /** Flip a pane's manual unread flag and persist it. */
  const toggleManualUnread = useCallback((sessionId: string) => {
    const pane = useWorkspaceStore.getState().panes.find((p) => p.sessionId === sessionId);
    if (!pane) return;
    const next = !pane.manuallyUnread;
    setPaneManuallyUnread(sessionId, next);
    syncPaneUpdate(sessionId, { manually_unread: next });
  }, [setPaneManuallyUnread, syncPaneUpdate]);
  // Only one row rests open at a time; opening another closes the last.
  const [swipeOpenPaneId, setSwipeOpenPaneId] = useState<string | null>(null);
  /**
   * The swipe track, drawn from the same set the long-press menu offers.
   *
   * Three at most: the track stops being readable past that, and every entry
   * here must also be reachable without the gesture — a swipe is an accelerator
   * over the menu, never the only route to an action. Ordered nearest-first, so
   * the cheapest reversible action arms soonest and Close sits furthest away.
   *
   * Close is not guarded by a confirmation. It archives the session, and the
   * archive view reopens it, so the destructive-looking action is already
   * reversible through a first-class path; permanent deletion stays menu-only.
   */
  const swipeActionsFor = useCallback(
    (pane: PaneMetadata): SwipeAction[] => [
      {
        id: "unread",
        label: t(
          pane.manuallyUnread
            ? strings.sessionSidebar.swipeMarkRead
            : strings.sessionSidebar.swipeMarkUnread,
        ),
        icon: <Circle className="h-4 w-4" aria-hidden />,
        onSelect: () => { toggleManualUnread(pane.sessionId); },
      },
      {
        id: "rename",
        label: t(strings.tabContextMenu.rename),
        icon: <Pencil className="h-4 w-4" aria-hidden />,
        onSelect: () => {
          setEditingPaneId(pane.sessionId);
          setEditingPaneName(pane.name);
        },
      },
      {
        id: "close",
        label: t(strings.tabContextMenu.closeTab),
        icon: <X className="h-4 w-4" aria-hidden />,
        tone: "destructive",
        onSelect: () => { onClosePane(pane.sessionId); },
      },
    ],
    [onClosePane, t, toggleManualUnread],
  );

  const [editingPaneId, setEditingPaneId] = useState<string | null>(null);
  const [editingPaneName, setEditingPaneName] = useState("");
  const editingInputRef = useRef<HTMLInputElement>(null);
  // Group context menu state.
  const [groupMenu, setGroupMenu] = useState<{ groupId: string; position: { x: number; y: number } } | null>(null);
  const [clipboardFeedback, setClipboardFeedback] = useState("");
  // Manual-mode drag-reorder (driven by an explicit grip handle so it never
  // collides with the row tap / long-press gestures).
  const [dragState, setDragState] = useState<{ paneId: string; dropIndex: number } | null>(null);
  const [archivedSessions, setArchivedSessions] = useState<ArchivedSession[]>([]);
  const [archivedTotal, setArchivedTotal] = useState(0);
  const [archiveFilter, setArchiveFilter] = useState("");
  const [archiveFailed, setArchiveFailed] = useState(false);
  const [archiveLoading, setArchiveLoading] = useState(true);
  const archiveFailureReporter = useRef(createFailureSequenceReporter("sessions.archive.list"));
  const archiveRequest = useRef<AbortController | null>(null);
  const isManualSort = sidebarSortMode === "manual";

  const refreshArchive = useCallback(async () => {
    archiveRequest.current?.abort();
    const request = new AbortController();
    archiveRequest.current = request;
    const { signal } = request;
    if (sidebarView === "archive") {
      setArchiveLoading(true);
      setArchiveFailed(false);
    }
    try {
      if (sidebarView === "archive") {
        const result = await listArchivedSessions(signal);
        if (signal.aborted) return;
        setArchivedSessions(result.sessions);
        setArchivedTotal(result.total);
      } else {
        const total = await countArchivedSessions(signal);
        if (signal.aborted) return;
        setArchivedTotal(total);
      }
      archiveFailureReporter.current.reset();
    } catch (cause) {
      if (signal.aborted) return;
      archiveFailureReporter.current.report(cause);
      setArchiveFailed(true);
    } finally {
      if (!signal.aborted) setArchiveLoading(false);
    }
  }, [sidebarView]);

  useEffect(() => {
    void refreshArchive();
    const onArchiveChanged = () => { void refreshArchive(); };
    window.addEventListener("web-console:archive-changed", onArchiveChanged);
    return () => {
      archiveRequest.current?.abort();
      window.removeEventListener("web-console:archive-changed", onArchiveChanged);
    };
  }, [refreshArchive]);

  const handleSidebarNewTerminal = useCallback(() => {
    onNewTerminal();
    if (isMobile) onCloseMobile();
  }, [isMobile, onCloseMobile, onNewTerminal]);

  const handleSidebarOpenLauncher = useCallback(() => {
    if (isMobile) onCloseMobile();
    onOpenLauncher();
  }, [isMobile, onCloseMobile, onOpenLauncher]);

  const plusHandlers = useLongPress({
    onPress: plusButtonBehavior === "launcher" ? handleSidebarOpenLauncher : handleSidebarNewTerminal,
    onLongPress: plusButtonBehavior === "launcher" ? handleSidebarNewTerminal : handleSidebarOpenLauncher,
  });

  // Origin tabs appear only when a non-UI-origin session exists; with just UI
  // sessions `buckets` holds a single "ui" entry and the list renders exactly
  // as it did before origin tabs. `activeBucket` resolves the persisted tab
  // against the buckets actually present, so a tab whose bucket has emptied
  // falls back to the first present bucket without mutating the persisted
  // choice (it stays valid for when that origin reappears).
  const showOriginTabs = buckets.some((bucket) => bucket.bucket !== "ui");
  const activeBucket = buckets.find((bucket) => bucket.bucket === sidebarOriginTab) ?? buckets[0];
  const items = activeBucket?.items ?? [];

  const paneItems = items.filter((item) => item.kind === "pane");
  const sortOptions: { value: SidebarSortMode; label: keyof typeof strings.sessionSidebar }[] = [
    { value: "manual", label: "sortManual" },
    { value: "name", label: "sortName" },
    { value: "activity", label: "sortActivity" },
    { value: "unread", label: "sortUnread" },
  ];
  const currentSortLabel = t(strings.sessionSidebar[sortOptions.find((option) => option.value === sidebarSortMode)?.label ?? "sortManual"]);
  const sortMenu = (
    <Menu>
      <MenuTrigger {...{ asChild: true }}>
        <IconButton
          data-testid="sidebar-sort-menu"
          aria-label={`${t(strings.sessionSidebar.sortLabel)}: ${currentSortLabel}`}
          title={`${t(strings.sessionSidebar.sortLabel)}: ${currentSortLabel}`}
          surface="ghost"
          shape="rounded"
          size="xs"
          className="size-8 shrink-0"
        >
          <ArrowUpDown className="size-4" />
        </IconButton>
      </MenuTrigger>
      <MenuContent>
        <MenuLabel>{t(strings.sessionSidebar.sortLabel)}</MenuLabel>
        {sortOptions.map((option) => (
          <MenuRadioItem
            key={option.value}
            checked={sidebarSortMode === option.value}
            onCheckedChange={() => { setSidebarSortMode(option.value); }}
          >
            {t(strings.sessionSidebar[option.label])}
          </MenuRadioItem>
        ))}
      </MenuContent>
    </Menu>
  );

  useEffect(() => {
    if (!editingPaneId) return;
    editingInputRef.current?.focus();
    editingInputRef.current?.select();
  }, [editingPaneId]);

  const startRename = useCallback((sessionId: string, currentName: string) => {
    setEditingPaneId(sessionId);
    setEditingPaneName(currentName);
  }, []);

  const commitRename = useCallback(() => {
    if (editingPaneId && editingPaneName.trim()) {
      const trimmed = editingPaneName.trim();
      renamePaneById(editingPaneId, trimmed);
      syncPaneUpdate(editingPaneId, { name: trimmed });
    }
    setEditingPaneId(null);
    setEditingPaneName("");
  }, [editingPaneId, editingPaneName, renamePaneById, syncPaneUpdate]);

  const activate = useCallback((sessionId: string) => {
    onActivatePane(sessionId);
    if (isMobile) onCloseMobile();
  }, [isMobile, onActivatePane, onCloseMobile]);

  const openContextMenu = useCallback((sessionId: string, x: number, y: number) => {
    setTabContextMenu({ sessionId, position: { x, y } });
  }, [setTabContextMenu]);

  // --- Group context menu ---------------------------------------------------
  const openGroupMenu = useCallback((groupId: string, x: number, y: number) => {
    setGroupMenu({ groupId, position: { x, y } });
  }, []);

  const groupPressGesture = usePressGesture<string>({
    longPressMs: SIDEBAR_LONG_PRESS_MS,
    moveThresholdPx: SIDEBAR_PRESS_MOVE_THRESHOLD,
    onTap: (groupId) => { toggleGroupCollapsed(groupId); },
    onLongPress: (groupId, point) => { openGroupMenu(groupId, point.x, point.y); },
  });

  const startSidebarDrag = useCallback((paneId: string, index: number, event: React.PointerEvent<HTMLElement>) => {
    if (!isManualSort) return;
    event.currentTarget.setPointerCapture(event.pointerId);
    setDragState({ paneId, dropIndex: index });
  }, [isManualSort]);

  // Global pointer tracking while a sidebar drag is active.
  useEffect(() => {
    if (!dragState) return;
    const handleMove = (e: PointerEvent) => {
      const el = document.elementFromPoint(e.clientX, e.clientY);
      const row = el?.closest("[data-pane-index]");
      if (!row) return;
      const idx = Number(row.getAttribute("data-pane-index"));
      if (Number.isFinite(idx)) {
        setDragState((prev) => (prev ? { ...prev, dropIndex: idx } : null));
      }
    };
    const handleUp = () => {
      setDragState((prev) => {
        if (prev) {
          movePaneToIndex(prev.paneId, prev.dropIndex);
          syncPaneMove(prev.paneId);
        }
        return null;
      });
    };
    window.addEventListener("pointermove", handleMove);
    window.addEventListener("pointerup", handleUp);
    window.addEventListener("pointercancel", handleUp);
    return () => {
      window.removeEventListener("pointermove", handleMove);
      window.removeEventListener("pointerup", handleUp);
      window.removeEventListener("pointercancel", handleUp);
    };
  }, [dragState, movePaneToIndex, syncPaneMove]);

  const panePressGesture = usePressGesture<string>({
    longPressMs: SIDEBAR_LONG_PRESS_MS,
    moveThresholdPx: SIDEBAR_PRESS_MOVE_THRESHOLD,
    onTap: (sessionId) => {
      activate(sessionId);
    },
    onLongPress: (sessionId, point) => {
      openContextMenu(sessionId, point.x, point.y);
    },
  });

  const sidebarContent = (
    <>
      <div className="flex h-11 shrink-0 select-none items-center gap-1 border-b border-wc-default px-2">
        {/* Aquila's applied mark. Sourced from the brand-manager-written
            /public/logo.svg so it follows any future brand change. */}
        <button type="button" data-testid="sidebar-home" aria-label={t(strings.terminalLauncher.newSession)} onClick={() => { setSidebarView("list"); handleSidebarOpenLauncher(); }} className="grid size-9 shrink-0 place-items-center"><img src="/public/logo.svg" alt="" className="size-6" /></button>
        <div className="min-w-0 flex-1" />
        {!showOriginTabs && sidebarView === "list" && sortMenu}
        <Button
          data-testid="workspace-sidebar-new"
          variant="ghost"
          size="icon"
          shape="square"
          className="h-11 w-11 shrink-0 md:h-8 md:w-8"
          disabled={isCreating}
          title={plusButtonBehavior === "launcher" ? t(strings.floatingToolbar.launcherFirstTitle) : t(strings.floatingToolbar.terminalFirstTitle)}
          onPointerDown={plusHandlers.onPointerDown}
          onPointerUp={plusHandlers.onPointerUp}
          onPointerCancel={plusHandlers.onPointerCancel}
          onContextMenu={plusHandlers.onContextMenu}
        >
          <Plus className="h-4 w-4" />
        </Button>
        {onOpenApprovals && (
          <AttentionInboxButton
            testId="sidebar-approvals"
            approvalsPendingCount={approvalsPendingCount}
            onOpen={onOpenApprovals}
            className="h-11 w-11 shrink-0 md:h-8 md:w-8"
            shape="square"
          />
        )}
        {isMobile ? (
          <Button
            data-testid="workspace-sidebar-close"
            variant="ghost"
            size="icon"
            shape="square"
            className="h-11 w-11 shrink-0"
            onClick={onCloseMobile}
            title={t(strings.sessionSidebar.close)}
          >
            <X className="h-4 w-4" />
          </Button>
        ) : onCollapseSidebar && (
          <Button
            data-testid="sidebar-collapse"
            variant="ghost"
            size="icon"
            shape="square"
            className="h-8 w-8 shrink-0"
            onClick={onCollapseSidebar}
            title={t(strings.sessionSidebar.close)}
          >
            <PanelLeftClose className="size-4 shrink-0" aria-hidden="true" />
          </Button>
        )}
      </div>

      {launcherActive && sidebarView === "list" && <button type="button" aria-current="page" className="mx-2 mt-3 flex min-h-11 items-center gap-3 rounded-xl bg-wc-accent/10 px-3 text-sm font-semibold text-wc-accent" onClick={handleSidebarOpenLauncher}>
        <TerminalSquare className="size-4" />{t(strings.terminalLauncher.newSession)}
      </button>}
      {sidebarView === "list" && showOriginTabs && (
        <div className="flex select-none items-center gap-1 border-b border-wc-default pe-1">
          <div className="min-w-0 flex-1 px-2">
            <Tabs
              mode="controlled"
              density="compact"
              testId="sidebar-origin-tabs"
              ariaLabel={t(strings.sessionSidebar.originTabsAria)}
              active={activeBucket?.bucket}
              onChange={(next) => { setSidebarOriginTab(next as SidebarOriginTab); }}
              itemTestId={(id) => `sidebar-origin-tab-${id}`}
              items={buckets.map((bucket) => ({
                id: bucket.bucket,
                label: t(ORIGIN_TAB_LABEL[bucket.bucket]),
                badge: bucket.items.reduce((sum, item) => sum + (item.kind === "pane" ? 1 : 0), 0),
              }))}
            />
          </div>
          {sortMenu}
        </div>
      )}

      {sidebarView === "settings" ? (
        <SidebarSettings section={route.kind === "settings" ? route.section : undefined} onNavigate={() => { if (isMobile) onCloseMobile(); }} />
      ) : sidebarView === "attention" ? (
        <SidebarAttention filter={route.kind === "attention" ? route.filter : undefined} itemId={route.kind === "attention" ? route.itemId : undefined} onNavigate={() => { if (isMobile) onCloseMobile(); }} />
      ) : sidebarView === "list" ? <div className="flex-1 select-none overflow-y-auto p-2">
        {items.map((item) => {
          if (item.kind === "group-label") {
            const { group, tabCount, waitingCount, attentionSessions } = item;
            const groupForeground = contrastingTextColor(group.color);
            return (
              <div
                key={`group-${group.id}`}
                data-testid={`sidebar-group-header-${group.id}`}
                className={cn(
                  "mt-1 flex min-h-11 w-full items-center gap-2 border border-wc-default border-b-0 px-2 py-0 text-xs",
                  group.isCollapsed ? "mb-1 rounded" : "rounded-t",
                )}
                style={{
                  backgroundColor: group.color,
                  borderColor: group.color,
                  color: groupForeground,
                  boxShadow: "inset 0 1px rgb(255 255 255 / 0.18), inset 0 -2px rgb(0 0 0 / 0.22)",
                }}
                onContextMenu={(event) => {
                  event.preventDefault();
                  openGroupMenu(group.id, event.clientX, event.clientY);
                }}
              >
                <button
                  type="button"
                  data-testid={`sidebar-group-${group.id}`}
                  aria-expanded={!group.isCollapsed}
                  className="flex min-h-11 min-w-0 flex-1 items-center gap-2 text-start"
                  {...groupPressGesture.getGestureHandlers(group.id)}
                  onClick={() => {
                    if (groupPressGesture.shouldSuppressClick(group.id)) return;
                    toggleGroupCollapsed(group.id);
                  }}
                  title={group.isCollapsed ? t(strings.tabBar.expandGroup, { name: group.name }) : t(strings.tabBar.collapseGroup, { name: group.name })}
                >
                  <span className="min-w-0 flex-1 truncate font-medium">{group.name}</span>
                </button>
                <SessionAttentionRollup sessions={attentionSessions} />
                {waitingCount > 0 && (
                  <span
                    data-testid={`sidebar-group-waiting-${group.id}`}
                    className="shrink-0 rounded border border-dashed border-current/50 px-1 text-[10px] opacity-90"
                    title={t(strings.roles.waitingCount, { count: waitingCount })}
                  >
                    {t(strings.roles.waitingCount, { count: waitingCount })}
                  </span>
                )}
                <span className="shrink-0 rounded bg-black/15 px-1 text-[10px]">{tabCount}</span>
              </div>
            );
          }

          // A waiting role is a member of its group with no pane behind it.
          // It renders between the group's running sessions and the next
          // group, so the block reads as "running here, then not yet".
          if (item.kind === "waiting-role") {
            return (
              <Presence key={`role-${item.role.id}`} present={!item.group.isCollapsed} initial={false} duration="quick">
              <RoleRow
                role={item.role}
                group={item.group}
                isLastInGroup={item.isLastInGroup}
                onStart={onStartRole}
                onHandoff={groupHasOtherMembers(item.role) ? onHandoffToRole : undefined}
                onOpenMenu={onOpenRoleMenu}
              />
              </Presence>
            );
          }

          const { pane, activityLabel, previewText, unreadCount, viewMode, isActive, group, groupPosition, globalIndex } = item;
          const isBeingDragged = dragState?.paneId === pane.sessionId;
          const isDropTarget = dragState !== null && !isBeingDragged && dragState.dropIndex === globalIndex;
          const accentStyle = paneAccentStyle(pane.headerColor, group?.color, "bar");
          const isEditing = editingPaneId === pane.sessionId;
		  const viewerCount = viewerCounts[pane.sessionId] ?? 1;
          const rowBody = (
            <>
              <span className="min-w-0 flex-1">
                <span className="flex min-w-0 items-center gap-2">
                  {isEditing ? (
                    <input
                      ref={editingInputRef}
                      data-testid={`sidebar-rename-input-${pane.sessionId}`}
                      className="min-w-0 flex-1 select-text rounded bg-wc-surface-input px-1 text-sm font-medium text-wc-text-primary outline-none ring-1 ring-wc-accent"
                      value={editingPaneName}
                      onChange={(event) => { setEditingPaneName(event.target.value); }}
                      onKeyDown={(event) => {
                        if (event.key === "Enter") commitRename();
                        if (event.key === "Escape") {
                          setEditingPaneId(null);
                          setEditingPaneName("");
                        }
                        event.stopPropagation();
                      }}
                      onBlur={commitRename}
                      onClick={(event) => { event.stopPropagation(); }}
                    />
                  ) : (
                    <span className="min-w-0 flex-1 truncate text-sm font-medium" title={pane.name}>
                      {pane.name}
                    </span>
                  )}
                  {unreadCount > 0 && (
                    <span className="rounded-full bg-wc-accent px-1.5 py-0.5 text-[10px] font-semibold text-wc-accent-fg">
                      {unreadCount}
                    </span>
                  )}
                  <SessionAttentionIndicator sessionId={pane.sessionId} unreadCount={unreadCount} />
                  {/* Manual flag. Suppressed when real unread messages are
                      already shown — the count is strictly more informative,
                      and two badges on one row reads as two separate alerts. */}
                  {unreadCount === 0 && pane.manuallyUnread && (
                    <span
                      data-testid={`sidebar-manual-unread-${pane.sessionId}`}
                      className="h-2 w-2 shrink-0 rounded-full bg-wc-accent"
                      role="img"
                      aria-label={t(strings.sessionSidebar.manuallyUnreadAria, { name: pane.name })}
                    />
                  )}
				  {viewerCount > 1 && <span data-testid={`sidebar-viewers-${pane.sessionId}`} className="rounded-full border border-wc-default px-1.5 py-0.5 text-[10px]">{viewerCount}</span>}
                </span>
                <span className="mt-0.5 flex items-center gap-1 text-[11px] text-wc-text-muted">
                  {viewMode === "messages" ? <MessageSquareText className="h-3 w-3" /> : <TerminalSquare className="h-3 w-3" />}
                  <span className="truncate">
                    {[activityLabel, modeLabel(viewMode)].filter(Boolean).join(" · ")}
                  </span>
                </span>
                <span className="mt-1 block h-4 truncate text-[11px] leading-4 text-wc-text-muted" aria-hidden={!previewText || undefined}>
                  {previewText || " "}
                </span>
              </span>
            </>
          );
          const rowNode = (
            <div
              data-pane-index={globalIndex}
              data-group-id={group?.id}
              className={cn(
                "group relative flex w-full items-start rounded border text-start transition-colors",
                group && "border-s-0 bg-wc-surface-base/55",
                !group && "mb-1",
                groupPosition === "first" && "rounded-t-none",
                groupPosition === "middle" && "rounded-none border-y-transparent",
                groupPosition === "last" && "mb-2 rounded-t-none",
                groupPosition === "single" && "mb-2 rounded-t-none",
                isActive
                  ? "border-wc-accent bg-wc-surface-raised text-wc-text-primary"
                  : "border-transparent text-wc-text-secondary hover:border-wc-default hover:bg-wc-surface-raised",
                isBeingDragged && "opacity-40",
                isDropTarget && "ring-2 ring-wc-accent ring-inset",
              )}
              onContextMenu={(event) => {
                event.preventDefault();
                setTabContextMenu({ sessionId: pane.sessionId, position: { x: event.clientX, y: event.clientY } });
              }}
            >
              {group?.color && (
                <span className="pointer-events-none absolute -inset-y-px start-0 z-10 w-1" style={{ backgroundColor: group.color }} aria-hidden />
              )}
              {accentStyle && (
                <span
                  data-testid={`sidebar-session-accent-${pane.sessionId}`}
                  className={cn("pointer-events-none absolute -inset-y-px z-10 w-1", group ? "start-1" : "start-0")}
                  style={accentStyle}
                  aria-hidden
                />
              )}
              {isEditing ? (
                <div
                  data-testid={`sidebar-session-${pane.sessionId}`}
                  className={cn("flex min-w-0 flex-1 items-start gap-2 rounded py-2 text-start", group ? "ps-4" : "px-2")}
                >
                  {rowBody}
                </div>
              ) : (
                <button
                  type="button"
                  data-testid={`sidebar-session-${pane.sessionId}`}
                  className={cn(
                    "flex min-w-0 flex-1 items-start gap-2 rounded py-2 text-start focus:outline-none focus-visible:ring-1 focus-visible:ring-wc-accent",
                    group ? "ps-4" : "px-2",
                  )}
                  {...panePressGesture.getGestureHandlers(pane.sessionId)}
                  onClick={() => {
                    if (panePressGesture.shouldSuppressClick(pane.sessionId)) {
                      return;
                    }
                    activate(pane.sessionId);
                  }}
                >
                  {rowBody}
                </button>
              )}
              {/* Hover action cluster — fine pointers only. On touch these
                  actions live in the long-press context menu (Move Up/Down,
                  Close), so nothing is reserved here and the title gets the
                  row's full width at rest. The left-fading gradient masks the
                  title edge behind the controls while they're shown. */}
              <div
                className={cn(
                  "pointer-events-none absolute inset-y-0 end-0 hidden items-center gap-0.5 rounded-e pe-1.5 ps-8 opacity-0 transition-opacity",
                  pane.ephemeral && "flex opacity-100",
                  "bg-gradient-to-l from-wc-surface-raised via-wc-surface-raised to-transparent",
                  "[@media(hover:hover)]:flex group-hover:opacity-100 focus-within:opacity-100",
                )}
              >
                {pane.ephemeral && onPromoteScratchRun && (
                  <button
                    type="button"
                    data-testid={`sidebar-session-promote-${pane.sessionId}`}
                    className="pointer-events-auto flex h-7 shrink-0 items-center gap-1 rounded px-1.5 text-xs text-wc-text-secondary hover:bg-wc-surface-input hover:text-wc-text-primary"
                    onClick={() => { onPromoteScratchRun(pane.sessionId); }}
                    title="Keep in sidebar"
                    aria-label="Keep in sidebar"
                  >
                    <Pin className="h-3.5 w-3.5" aria-hidden />
                    <span>Keep in sidebar</span>
                  </button>
                )}
                {isManualSort && (
                  <button
                    type="button"
                    data-testid={`sidebar-drag-handle-${pane.sessionId}`}
                    className="pointer-events-auto flex h-6 w-5 shrink-0 cursor-grab touch-none items-center justify-center rounded text-wc-text-faint hover:text-wc-text-secondary active:cursor-grabbing"
                    onPointerDown={(event) => { startSidebarDrag(pane.sessionId, globalIndex, event); }}
                    title={t(strings.sessionSidebar.reorderAria, { name: pane.name })}
                    aria-label={t(strings.sessionSidebar.reorderAria, { name: pane.name })}
                    aria-roledescription="drag handle"
                  >
                    <GripVertical className="h-3.5 w-3.5" />
                  </button>
                )}
                <button
                  type="button"
                  className="pointer-events-auto flex h-6 w-6 shrink-0 items-center justify-center rounded text-wc-text-muted hover:bg-wc-surface-input hover:text-wc-text-primary"
                  onClick={() => { onClosePane(pane.sessionId); }}
                  title={t(strings.tabBar.closeTabTitle)}
                  aria-label={t(strings.tabBar.closeTabAria, { name: pane.name })}
                >
                  <X className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                </button>
              </div>
            </div>
          );

          // Touch only. On a fine pointer the hover cluster already offers
          // these, and a drag there would compete with text selection.
          const presence = (key: string, children: ReactNode) => (
            <Presence key={key} present={!group?.isCollapsed} initial={false} duration="quick">
              {children}
            </Presence>
          );

          if (!isMobile) return presence(pane.sessionId, <div>{rowNode}</div>);

          return presence(
            pane.sessionId,
            <SwipeActions
              testId={`sidebar-swipe-${pane.sessionId}`}
              // The wrapper clips the action track, so its corners must match
              // the row's. A grouped row squares off the edges it shares with
              // its neighbours, and a flat `rounded` here would let the track
              // show through the corners the row does not actually round.
              actions={swipeActionsFor(pane)}
              // Marks, not words. Three labelled slabs made the revealed track
              // read as a paragraph the operator had to parse mid-gesture; each
              // label is still its button's accessible name, so nothing is lost
              // to a screen reader.
              actionLabels="hidden"
              label={t(strings.sessionSidebar.swipeActionsAria, { name: pane.name })}
              open={swipeOpenPaneId === pane.sessionId}
              onOpenChange={(next: boolean) => {
                setSwipeOpenPaneId(next ? pane.sessionId : null);
              }}
              className={cn(
                "rounded",
                groupPosition === "first" && "rounded-t-none",
                groupPosition === "middle" && "rounded-none",
                (groupPosition === "last" || groupPosition === "single") && "rounded-t-none",
              )}
            >
              {rowNode}
            </SwipeActions>
          );
        })}
      </div> : (
        <SidebarArchive sessions={archivedSessions} total={archivedTotal} loading={archiveLoading}
          failed={archiveFailed} retry={() => void refreshArchive()} filter={archiveFilter} onFilter={setArchiveFilter}
          onBack={() => {
            useWorkspaceStore.getState().setSidebarView("list");
            const active = useWorkspaceStore.getState().activePane;
            navigate(active ? sessionPath(active, "terminal") : "/new");
          }} onOpen={onOpenArchiveDrawer} />
      )}

      <div className="flex shrink-0 items-stretch border-t border-wc-default">
        <button
          type="button"
          data-testid="sidebar-archive-footer"
          className={SIDEBAR_FOOTER_ROW_CLASS}
          onClick={() => { useWorkspaceStore.getState().setSidebarView("archive"); navigate(archivePath()); }}
        >
          <Archive className="h-4 w-4 shrink-0" aria-hidden="true" />
          <span className="flex-1">{t(strings.sessionSidebar.archive)}</span>
          <span className="rounded bg-wc-surface-input px-1.5 text-xs">{archivedTotal}</span>
        </button>
        <button
          type="button"
          data-testid="nav-settings"
          aria-label={t(strings.workspace.settingsTitle)}
          title={t(strings.workspace.settingsTitle)}
          className="flex min-h-11 w-12 shrink-0 items-center justify-center border-s border-wc-default text-wc-text-secondary hover:bg-wc-surface-raised hover:text-wc-text-primary focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-wc-accent/60"
          onClick={() => { useWorkspaceStore.getState().setSidebarView("settings"); navigate(settingsPath()); if (isMobile) onCloseMobile(); }}
        >
          <Settings className="h-4 w-4" aria-hidden="true" />
        </button>
      </div>
    </>
  );

  return (
    <>
      {/* One shell for both the desktop panel and the mobile drawer. The
          drawer chrome stays in `sidebarContent` — its close control lives in
          the topbar row rather than in a header of its own — so the shell is
          asked for positioning, backdrop, dialog semantics and Escape only. */}
      <SidebarShell
        ref={sidebarRef}
        mode={isMobile ? "overlay" : "persistent"}
        mobileChrome="content"
        testId="workspace-sidebar"
        mobileOpen={mobileOpen}
        onMobileClose={onCloseMobile}
        onMobileOpen={onOpenMobile}
        mobileLabel={t(strings.sessionSidebar.title)}
        // The uncovered strip is the tap-to-dismiss target, so it has to be
        // wide enough to read as one — the previous 2rem gutter looked like a
        // rendering artifact rather than a way out.
        mobileWidth="min(22rem, calc(100% - 3.5rem))"
        desktopLabel={t(strings.sessionSidebar.title)}
        closeLabel={t(strings.sessionSidebar.close)}
        className={cn(
          "wc-chrome-surface wc-chrome-fg flex flex-col border-e border-wc-default pt-[var(--wc-safe-top,0px)] ps-[var(--wc-safe-left,0px)]",
          isMobile ? "z-wc-drawer shadow-xl" : "shrink-0",
        )}
        contentClassName="flex flex-col"
        backdropClassName="fixed inset-0 z-wc-drawer bg-black/55"
        resizable={
          isMobile
            ? undefined
            : {
                containerRef,
                min: 240,
                max: 520,
                defaultSize: 300,
                adjacentMin: 420,
                storageKey: "web-console.sidebar.width.v1",
                panelName: t(strings.sessionSidebar.title),
              }
        }
      >
        {sidebarContent}
      </SidebarShell>

      {tabContextMenu && (() => {
        const paneItem = paneItems.find((item) => item.pane.sessionId === tabContextMenu.sessionId);
        if (!paneItem) return null;
        // Touch-friendly reorder: the drag handle is hover-only, so on touch
        // the menu exposes Move Up/Down. Only meaningful in manual sort, and
        // only when the pane isn't already at that boundary of the manual order.
        const orderedPanes = useWorkspaceStore.getState().panes;
        const orderIdx = orderedPanes.findIndex((p) => p.sessionId === tabContextMenu.sessionId);
        const moveTo = (target: number) => {
          movePaneToIndex(tabContextMenu.sessionId, target);
          syncPaneMove(tabContextMenu.sessionId);
        };
        const canMoveUp = isManualSort && orderIdx > 0;
        const canMoveDown = isManualSort && orderIdx >= 0 && orderIdx < orderedPanes.length - 1;
        return (
          <TabContextMenu
            position={tabContextMenu.position}
            sessionId={tabContextMenu.sessionId}
            currentGroupId={paneItem.pane.groupId}
            onOpenBeside={!paneItem.isActive && onOpenBeside ? () => {
              onOpenBeside(tabContextMenu.sessionId);
              setTabContextMenu(null);
              if (isMobile) onCloseMobile();
            } : undefined}
            isManuallyUnread={paneItem.pane.manuallyUnread}
            onToggleManuallyUnread={() => { toggleManualUnread(tabContextMenu.sessionId); }}
            onRename={() => {
              startRename(paneItem.pane.sessionId, paneItem.pane.name);
              setTabContextMenu(null);
            }}
            onCustomize={() => { setAppearanceModalPane(tabContextMenu.sessionId); }}
            onRemoveFromGroup={() => { removePaneFromGroup(tabContextMenu.sessionId); }}
            onAssignToGroup={() => {
              setAssignPicker({ sessionId: tabContextMenu.sessionId });
              setTabContextMenu(null);
            }}
            onMoveUp={canMoveUp ? () => { moveTo(orderIdx - 1); } : undefined}
            onMoveDown={canMoveDown ? () => { moveTo(orderIdx + 1); } : undefined}
            onClose={onClosePane}
            onDeletePermanently={onDeletePanePermanently}
            onClipboardFeedback={setClipboardFeedback}
            onDismiss={() => { setTabContextMenu(null); }}
          />
        );
      })()}

      {/* The group overlay lives at the top level, NOT inside a sidebar view
          branch: it is opened from the session menu, which is reachable from
          every view, and a picker mounted inside one branch simply never
          appeared in the other. */}
      {assignPicker && (() => {
        const pane = useWorkspaceStore.getState().panes.find((p) => p.sessionId === assignPicker.sessionId);
        return (
          <GroupPickerOverlay
            open
            onClose={() => { setAssignPicker(null); }}
            groups={groups}
            value={pane?.groupId ?? null}
            onChange={(groupId) => {
              if (groupId) assignPaneToGroup(assignPicker.sessionId, groupId);
              else removePaneFromGroup(assignPicker.sessionId);
              setAssignPicker(null);
            }}
            onCreate={(name) => {
              // Server-first, then assign: the group must exist before a pane
              // can point at it.
              void createNamedGroup(name).then((group) => {
                assignPaneToGroup(assignPicker.sessionId, group.id);
                setAssignPicker(null);
              }).catch(() => {
                // createNamedGroup publishes the structured failure notice.
              });
            }}
          />
        );
      })()}

      {groupMenu && (() => {
        const group = groups.find((g) => g.id === groupMenu.groupId);
        if (!group) return null;
        return (
          <GroupContextMenu
            position={groupMenu.position}
            group={group}
            onNewSession={() => { onNewSessionInGroup(group.id); }}
            onToggleCollapse={() => { toggleGroupCollapsed(group.id); }}
            onManageGroups={() => { setManageGroupsOpen(true); }}
            onCloseGroup={() => { setCloseGroupTarget(group.id); }}
            onDismiss={() => { setGroupMenu(null); }}
          />
        );
      })()}
      <div role="status" aria-live="polite" className="sr-only">{clipboardFeedback}</div>
    </>
  );
}


/** Own conversation subscriptions here so background events do not render Workspace. */
export function WorkspaceSessionSidebar({ navigation, ...props }: Omit<SessionSidebarProps, "buckets"> & {
  navigation: Omit<BuildOriginBucketedNavigationOptions, "conversationSessions" | "now">;
}) {
  const sessions = useConversationNavigation(navigation.panes.map(pane => pane.sessionId));
  const minute = useActivityTime();
  const buckets = useMemo(() => buildOriginBucketedNavigation({
    ...navigation,
    conversationSessions: sessions,
    now: minute,
    includeCollapsedItemsForPresence: true,
  }), [navigation, sessions, minute]);
  return <SessionSidebar {...props} buckets={buckets} />;
}

export function WorkspaceUnreadBadge({ panes, flagged = false, approvalsPendingCount = 0, children }: {
  children: ReactNode;
  panes: PaneMetadata[];
  flagged?: boolean;
  approvalsPendingCount?: number;
}) {
  const { t } = useTranslation();
  const sessions = useConversationNavigation(panes.map(pane => pane.sessionId));
  const unreadCount = countWorkspaceUnreadMessages(panes, sessions);
  const { totalCount: attentionCount } = useAttentionInboxCounts(approvalsPendingCount);
  const segments: NotificationBadgeSegment[] = [];
  if (attentionCount > 0) {
    segments.push({
      value: attentionCount,
      tone: "primary",
      badgeLabel: `${t(strings.sessionAttention.queueTitle)}: ${attentionCount}`,
    });
  }
  if (unreadCount > 0) {
    segments.push({
      value: unreadCount,
      tone: "neutral",
      badgeLabel: t(strings.sessionSidebar.unreadSummary, { count: unreadCount }),
    });
  }
  if (segments.length === 0) {
    if (!flagged) return children;
    return <IconBadge testId="workspace-sidebar-toggle-flagged">{children}</IconBadge>;
  }
  return (
    <IconBadge
      testId={unreadCount > 0 ? "workspace-sidebar-toggle-unread" : "workspace-sidebar-toggle-attention"}
      segments={segments}
      badgeLabel={segments.map((segment) => segment.badgeLabel).filter(Boolean).join(", ")}
    >
      {children}
    </IconBadge>
  );
}
