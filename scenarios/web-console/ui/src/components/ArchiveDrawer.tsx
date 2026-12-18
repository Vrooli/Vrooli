import { Inline } from "@vrooli/react-component-library/Inline/1";
import { newRequestId } from "../lib/requestId";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { PopoverTrigger } from "@vrooli/react-component-library/Popover/1";
import { Menu, MenuContent, MenuItem } from "@vrooli/react-component-library/Menu/2";
import { Checkbox } from "@vrooli/react-component-library/Checkbox/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { EmptyState } from "@vrooli/react-component-library/EmptyState/1";
import { Select } from "@vrooli/react-component-library/Select/2";
import { CollectionList } from "@vrooli/react-component-library/CollectionList/1";
import { ScrollArea } from "@vrooli/react-component-library/ScrollArea/1";
import { Separator } from "@vrooli/react-component-library/Separator/1";
import { Text } from "@vrooli/react-component-library/Text/1";
import { Stack } from "@vrooli/react-component-library/Stack/1";
import { Cluster } from "@vrooli/react-component-library/Cluster/1";
import { Button } from "@vrooli/react-component-library/Button/2";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { Archive, ArrowLeft, ArrowRight, ArrowUpRight, Ellipsis, Play, RotateCcw, SlidersHorizontal, Terminal } from "lucide-react";
import { SwipeActions } from "@vrooli/react-component-library/SwipeActions/1";
import { useMediaQuery } from "@vrooli/react-component-library/useMediaQuery/1";
import { useTranslation } from "react-i18next";

import {
  getConversationRange,
  searchNodeArchive,
  searchSemanticConversations,
  type ArchivedConversationSearchMatch,
  type ConversationEvent,
} from "../api/conversation";
import { getContinuityReceipt, searchLocalContinuity, type ContinuityReceipt, type ContinuitySearchMatch } from "../api/continuity";
import {
  deleteSession,
  dismissRecoverableSession,
  listArchivedSessions,
  recoverSession,
  reopenSession,
  type AgentType,
  type ArchivedSession,
  type RecoverResult,
} from "../api/sessions";
import { getContinuityHealth } from "../api/continuity";
import { strings } from "../consts/strings";
import { errorReference, interruptsBatch, logActionFailure, type ErrorInfo } from "../lib/errors";
import ErrorBanner from "./ErrorBanner";
import { formatRelativeTime } from "./MessageJumpList.helpers";
import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";
import { FullPageDrawer, drawerNavigation as readerHeader } from "@vrooli/react-component-library/FullPageDrawer/1";
import MessageExportDrawer from "./MessageExportDrawer";
import MessagesPane from "./MessagesPane";
import { SearchInput } from "@vrooli/react-component-library/SearchInput/1";
import { isConversationRow } from "../lib/conversationRows";

import { ArchiveSessionRow } from "./ArchiveSessionRow";
import { CollectionPage, CollectionReader, useCollectionSinglePane } from "@vrooli/react-component-library/CollectionPage/1";
import { archiveGrouping, archiveProviders, identifyArchive, archiveTitle, archiveFilter, type ArchiveGrouping } from "../lib/archiveInventory";

interface ArchiveDrawerProps {
  open: boolean;
  initialSessionId?: string | null;
  onClose: () => void;
  activeSessionId: string | null;
  onSendToComposer: (text: string) => void;
  onBackgroundResume?: (result: RecoverResult) => void;
  onReopened: (result: RecoverResult) => void;
  livePanes?: readonly { sessionId: string }[];
  onManageAgent?: (agentId: string, trigger: React.RefObject<HTMLButtonElement | null>, onReturn: () => void) => void;
  onActivateSession?: (sessionId: string) => void;
  preferOrphans?: boolean;
}

const noop = () => undefined;
const noError = () => null;
const activeVersion = () => "active" as const;
const RESTORE_STATE_LABEL = {
  reopenable: strings.archiveDrawer.state_reopenable,
  read_only: strings.archiveDrawer.state_read_only,
  nothing_to_restore: strings.archiveDrawer.state_nothing_to_restore,
} as const;

type ArchiveMatch = ArchivedConversationSearchMatch | ContinuitySearchMatch;
function nativeArchiveProvider(sessionId: string) {
  return archiveProviders.find(({ value }) => sessionId.startsWith(`wc-archive-${value}-`));
}

type RemoteArchiveMatch = {
  eventId: string;
  sessionId: string;
  role: string;
  createdAt: string;
  occurredAt?: string;
  excerpt: string;
  source: "semantic" | "node";
  harness?: string;
  nodeId?: string;
  weak?: boolean;
};

function hitKey(match: ArchiveMatch | RemoteArchiveMatch, source = "local") {
  return JSON.stringify([source, match.sessionId, match.eventId]);
}

function createdAfterFor(range: string): string | undefined {
  if (range === "any") return undefined;
  const days = range === "7d" ? 7 : range === "30d" ? 30 : 365;
  return new Date(Date.now() - days * 24 * 60 * 60 * 1000).toISOString();
}

function highlightedExcerpt(text: string, query: string) {
  const terms = query.trim().split(/\s+/).filter(Boolean);
  if (terms.length === 0) return text;
  const escaped = terms.map((term) => term.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"));
  const matcher = new RegExp(`(${escaped.join("|")})`, "gi");
  return text.split(matcher).map((part, index) =>
    terms.some((term) => term.toLocaleLowerCase() === part.toLocaleLowerCase())
      ? <mark key={`${part}-${String(index)}`} className="rounded bg-wc-accent/25 text-wc-text-primary">{part}</mark>
      : part,
  );
}

export default function ArchiveDrawer({ open, initialSessionId = null, onClose, activeSessionId, onSendToComposer, onReopened, onBackgroundResume, livePanes, onActivateSession, onManageAgent, preferOrphans = false }: ArchiveDrawerProps) {
  const { t, i18n } = useTranslation();
  const titleRef = useRef<HTMLSpanElement>(null);
  const searchRef = useRef<HTMLInputElement>(null);
  const recoveryKeys = useRef(new Map<string, string>());
  const destinationApplied = useRef(false);
  const isMobile = useCollectionSinglePane();
  // Only one row rests open at a time; opening another closes the last.
  const [swipeOpenArchiveId, setSwipeOpenArchiveId] = useState<string | null>(null);
  const [inventory, setArchive] = useState<ArchivedSession[]>([]);
  const archive = useMemo(() => identifyArchive(inventory, i18n.resolvedLanguage), [inventory, i18n.resolvedLanguage]);
  const [readerOpen, setReaderOpen] = useState(Boolean(initialSessionId));
  const [groupBy, setGroupBy] = useState<ArchiveGrouping>("project");
  const [filtersOpen, setFiltersOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [agentType, setAgentType] = useState("all");
  const [timeRange, setTimeRange] = useState("any");
  const [myMessages, setMyMessages] = useState(false);
  const [activeMode, setActiveMode] = useState<"interrupted" | "sessions" | "text" | "semantic" | "node">("sessions");
  const orphansOnly = activeMode === "interrupted";
  const searchMode = orphansOnly ? "sessions" : activeMode;
  const [nodeId, setNodeId] = useState("");
  const [remoteMatches, setRemoteMatches] = useState<RemoteArchiveMatch[]>([]);
  const [selectedRemote, setSelectedRemote] = useState<RemoteArchiveMatch | null>(null);
  const [searchNotice, setSearchNotice] = useState<string | null>(null);
  const [searchFailure, setSearchFailure] = useState<ErrorInfo | null>(null);
  const [allStates, setAllStates] = useState(false);
  const [matches, setMatches] = useState<ArchiveMatch[]>([]);
  const [totalMatches, setTotalMatches] = useState(0);
  const [distinctSessions, setDistinctSessions] = useState(0);
  const [selected, setSelected] = useState<ArchivedConversationSearchMatch | null>(null);
  const [selectedArchiveId, setSelectedArchiveId] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<ErrorInfo | null>(null);
  const [exportEvents, setExportEvents] = useState<ConversationEvent[]>([]);
  const [exportOpen, setExportOpen] = useState(false);
  const [batch, setBatch] = useState<{ action: "recover" | "dismiss"; ids: string[] } | null>(null);
  const [progress, setProgress] = useState<{ action: "recover" | "dismiss"; current: number; total: number; stopping: boolean } | null>(null);
  const recoveryRun = useRef<AbortController | null>(null);
  // The drawer stays mounted while hidden. Only Stop or leaving the workspace
  // cancels queued launches. Dismissals still stop when the drawer closes.
  useEffect(() => () => recoveryRun.current?.abort(), []);
  useEffect(() => {
    if (!open && progress?.action === "dismiss") recoveryRun.current?.abort();
  }, [open, progress?.action]);
  const [summary, setSummary] = useState<{ attached: number; opened: number; failed: number; skipped: number } | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<ArchivedSession | null>(null);
  const [deleteFailure, setDeleteFailure] = useState<ErrorInfo | null>(null);
  const [reopeningId, setReopeningId] = useState<string | null>(null);
  const [continuityWarning, setContinuityWarning] = useState<string | null>(null);
  const [receipt, setReceipt] = useState<ContinuityReceipt | null>(null);
  const [receiptLoading, setReceiptLoading] = useState(false);
  const receiptRequest = useRef(0);

  const archiveById = useMemo(() => new Map(archive.map((row) => [row.id, row])), [archive]);
  const sessionSearch = searchMode === "sessions";
  const searchingMessages = !sessionSearch && Boolean(query.trim());
  const sessionAgents = useMemo(() => new Set<string>(archive.map(row => row.agent_type)), [archive]);
  const filteredRows = useMemo(() => {
    const after = createdAfterFor(timeRange);
    const afterTimestamp = after ? Date.parse(after) : Number.NEGATIVE_INFINITY;
    return archive
      .filter(archiveFilter(sessionSearch ? query : ""))
      .filter((row) => agentType === "all" || row.agent_type === agentType)
      .filter((row) => !after || Date.parse(row.archived_at) >= afterTimestamp);
  }, [agentType, archive, timeRange, sessionSearch, query]);
  const orphanRows = useMemo(() => filteredRows.filter(row => row.awaiting_recovery), [filteredRows]);
  const browseRows = useMemo(() => filteredRows.filter(row => !row.awaiting_recovery), [filteredRows]);
  const selectedSession = useMemo(() => archiveById.get(selected?.sessionId ?? selectedArchiveId ?? "") ?? (selected ? {
    id: selected.sessionId,
    archived_at: selected.createdAt,
    created_at: selected.createdAt,
    agent_type: "none" as AgentType,
    pane_name: selected.sessionId.slice(0, 8),
    message_count: 1,
    restore_state: "read_only" as const,
    awaiting_recovery: false,
  } : undefined), [archiveById, selected, selectedArchiveId]);
  const selectedIsArchived = selectedSession ? archiveById.has(selectedSession.id) : false;
  const selectedNativeHarness = selectedSession && !selectedIsArchived ? nativeArchiveProvider(selectedSession.id)?.label : undefined;

  // Keep cached transcripts readable while refreshing ownership and recovery together.
  const archiveRequest = useRef<AbortController | null>(null);
  const [inventoryStale, setInventoryStale] = useState(false);
  const [inventoryFailure, setInventoryFailure] = useState<ErrorInfo | null>(null);
  const refreshTimer = useRef<number | undefined>(undefined);
  const refreshAfterBatch = useRef(false);
  const sender = useRef(Symbol("archive"));
  const notifyArchive = useCallback(() => {
    window.dispatchEvent(new CustomEvent("web-console:archive-changed", { detail: sender.current }));
  }, []);

  const refreshArchive = useCallback(async () => {
    window.clearTimeout(refreshTimer.current);
    setInventoryStale(true);
    setInventoryFailure(null);
    archiveRequest.current?.abort();
    const request = new AbortController();
    archiveRequest.current = request;
    let result;
    try {
      result = await listArchivedSessions(request.signal);
    } catch (cause) {
      if (!request.signal.aborted) {
        setInventoryStale(true);
        setInventoryFailure(logActionFailure("sessions.archive.list", cause));
      }
      return;
    }
    if (request.signal.aborted) return;
    setInventoryStale(false);
    setArchive(result.sessions);
    const interrupted = result.sessions.find(row => row.awaiting_recovery);
    if (!destinationApplied.current) {
      // Apply the sidebar destination once. Later refreshes preserve the reader's selection.
      const target = initialSessionId ? result.sessions.find(row => row.id === initialSessionId) : undefined;
      const showInterrupted = target ? target.awaiting_recovery : interrupted && (preferOrphans || !initialSessionId);
      if (showInterrupted) setActiveMode("interrupted");
      else if (initialSessionId) setActiveMode("sessions");
      setSelectedArchiveId(target?.id ?? (showInterrupted ? interrupted?.id ?? null : null));
      setReaderOpen(Boolean(target));
      destinationApplied.current = true;
    } else if (!interrupted) {
      setActiveMode(mode => mode === "interrupted" ? "sessions" : mode);
    }
  }, [initialSessionId, preferOrphans]);

  useEffect(() => {
    if (!open) {
      destinationApplied.current = false;
      setReaderOpen(false);
      setSelectedArchiveId(null);
      setSelected(null);
      setSelectedRemote(null);
      setFiltersOpen(false);
      setBatch(null);
      setQuery("");
      setActiveMode("sessions");
      return;
    }
    if (initialSessionId) {
      setAgentType("all");
      setTimeRange("any");
    }
    setError(null);
    setContinuityWarning(null);
    setReceipt(null);
    void refreshArchive();
    let cancelled = false;
    // Health answers from indexes; the full integrity audit hashes every
    // message body and is an explicit operator action, not a drawer probe.
    void getContinuityHealth().then((report) => {
      if (cancelled) return;
      // Catalog-only conversations are a distinct drift class. Include them
      // without double-counting rows already represented by the legacy orphan
      // conversation count.
      const orphanCount = Math.max(report.orphanConversations, report.uncatalogedConversations) + report.orphanCheckpoints + report.orphanWorkspacePanes;
      if (orphanCount > 0) setContinuityWarning(t(strings.archiveDrawer.continuityWarning, { count: orphanCount }));
    }).catch((cause: unknown) => {
      if (!cancelled) logActionFailure("sessions.continuity.health", cause);
    });
    return () => {
      cancelled = true;
      archiveRequest.current?.abort();
    };
  }, [open, initialSessionId, refreshArchive, t]);

  // Pane metadata and ordering change frequently. Only membership changes
  // can invalidate a live destination. Collapse bursts into one inventory read.
  const paneMembership = useMemo(() => JSON.stringify(livePanes?.map(pane => pane.sessionId).sort() ?? []), [livePanes]);
  const previousMembership = useRef<string | null>(null);
  useEffect(() => {
    if (!open) {
      previousMembership.current = null;
      return;
    }
    const schedule = (event?: Event) => {
      if (event instanceof CustomEvent && event.detail === sender.current) return;
      // The batch reconciles once after all its launches have settled.
      if (recoveryRun.current) { refreshAfterBatch.current = true; return; }
      archiveRequest.current?.abort();
      setInventoryStale(true);
      setBatch(null);
      setSwipeOpenArchiveId(null);
      window.clearTimeout(refreshTimer.current);
      refreshTimer.current = window.setTimeout(() => void refreshArchive(), 150);
    };
    if (previousMembership.current !== null && previousMembership.current !== paneMembership) schedule();
    previousMembership.current = paneMembership;
    window.addEventListener("web-console:archive-changed", schedule);
    return () => {
      window.clearTimeout(refreshTimer.current);
      window.removeEventListener("web-console:archive-changed", schedule);
    };
  }, [open, paneMembership, refreshArchive]);

  const searchQuery = searchingMessages ? query.trim() : "";
  useEffect(() => {
    setMatches([]);
    setRemoteMatches([]);
    setSelected(null);
    setSelectedRemote(null);
    setTotalMatches(0);
    setDistinctSessions(0);
    setSearchNotice(null);
    setSearchFailure(null);
    setLoading(false);
    if (!open || !searchQuery) return;
    setSelectedArchiveId(null);
    setReaderOpen(false);
    setError(null);
    const node = nodeId.trim();
    if (searchMode === "node" && !node) {
      setSearchNotice(t(strings.archiveDrawer.nodeIdRequired));
      return;
    }
    const controller = new AbortController();
    const { signal } = controller;
    const filters = {
      signal,
      role: myMessages ? "user" : undefined,
      agentType: agentType === "all" ? undefined : agentType,
    };
    const search = async () => {
      try {
        if (searchMode === "node") {
          const result = await searchNodeArchive(node, searchQuery, filters, 100);
          if (signal.aborted) return;
          setTotalMatches(result.search.totalMatches);
          setDistinctSessions(result.search.distinctSessions);
          setRemoteMatches(result.search.matches.map(match => ({ ...match, source: "node" as const, nodeId: result.nodeId })));
          setSearchNotice(result.available ? t(strings.archiveDrawer.nodeResults, { node: result.nodeId, count: result.search.totalMatches }) : result.degradation || t(strings.archiveDrawer.nodeUnavailable));
          return;
        }
        let local;
        if (searchMode === "semantic") {
          const result = await searchSemanticConversations(searchQuery, filters, 100);
          if (signal.aborted) return;
          local = result.local;
          const semantic = result.semanticHits.filter((hit) => !myMessages || hit.role === "user").map((hit) => ({
            eventId: hit.stableHitId || hit.eventId,
            sessionId: hit.sourceSessionId,
            role: hit.role,
            createdAt: hit.occurredAt,
            occurredAt: hit.occurredAt,
            excerpt: hit.snippet,
            source: "semantic" as const,
            harness: hit.harness,
            weak: hit.weak,
          }));
          setRemoteMatches(semantic);
          setSearchNotice(result.semanticAvailable
            ? t(strings.archiveDrawer.semanticCoverage, { ratio: result.coverage?.semanticRatio ?? 0, count: semantic.length, took: result.semanticTookMs })
            : result.semanticError || t(strings.archiveDrawer.semanticUnavailable));
        } else {
          local = await searchLocalContinuity(searchQuery, {
            ...filters, after: createdAfterFor(timeRange), state: allStates ? "any" : "archived",
          });
          if (signal.aborted) return;
        }
        const visible = local.matches.filter(match => !myMessages || match.role === "user");
        setMatches(visible);
        setTotalMatches(local.totalMatches);
        setDistinctSessions(local.distinctSessions);
        setSelected(visible[0] ?? null);
      } catch (cause) {
        if (signal.aborted) return;
        if (searchMode === "text") {
          setError(logActionFailure("conversation.archive.search.local", cause));
        } else {
          const failure = logActionFailure(`conversation.archive.search.${searchMode}`, cause,
            searchMode === "node" ? { node_id: node } : {});
          setSearchFailure(failure);
          setSearchNotice(failure.message);
        }
      } finally {
        if (!signal.aborted) setLoading(false);
      }
    };
    setLoading(true);
    const timer = window.setTimeout(() => void search(), 250);
    return () => {
      window.clearTimeout(timer);
      controller.abort();
    };
  }, [agentType, allStates, myMessages, nodeId, open, searchQuery, searchMode, t, timeRange]);

  const mobileReader = isMobile && readerOpen && Boolean(selectedSession || selectedRemote);
  const manageTrigger = useRef<HTMLButtonElement>(null);
  const backRef = useRef<HTMLButtonElement>(null);
  const [detailsOpen, setDetailsOpen] = useState(false);
  useLayoutEffect(() => {
    setDetailsOpen(false);
  }, [open, mobileReader, selectedSession?.id]);
  const searchRows = useMemo(() => [
    ...matches.map(match => ({ id: hitKey(match), local: match, remote: null })),
    ...remoteMatches.map(match => ({ id: hitKey(match, match.source), local: null, remote: match })),
  ], [matches, remoteMatches]);
  const currentHit = selectedRemote ? hitKey(selectedRemote, selectedRemote.source) : selected ? hitKey(selected) : undefined;
  const visibleRows = orphansOnly ? orphanRows : browseRows;
  const groupRows = useMemo(() => archiveGrouping(groupBy, i18n.resolvedLanguage ?? i18n.language,
    t(groupBy === "date" ? strings.archiveDrawer.unknownDate : strings.archiveDrawer.ungrouped)),
    [groupBy, i18n.resolvedLanguage, i18n.language, t]);
  // Selection and bulk operations must refer to the same filtered inventory.
  useEffect(() => {
    if (!open || searchingMessages || selectedRemote || selected) return;
    if (selectedArchiveId && visibleRows.some(row => row.id === selectedArchiveId)) return;
    setSelectedArchiveId(orphansOnly ? visibleRows[0]?.id ?? null : null);
  }, [open, searchingMessages, selectedRemote, selected, selectedArchiveId, visibleRows, orphansOnly]);
  const displayedMessageCount = searchingMessages
    ? totalMatches + (searchMode === "semantic" ? remoteMatches.length : 0)
    : visibleRows.reduce((total, row) => total + row.message_count, 0);
  const displayedSessionCount = useMemo(() => {
    if (!searchingMessages) return visibleRows.length;
    if (searchMode !== "semantic") return distinctSessions;
    const local = new Set(matches.map(hit => hit.sessionId));
    const additional = new Set(remoteMatches.map(hit => hit.sessionId).filter(id => id && !local.has(id)));
    return distinctSessions + additional.size;
  }, [searchingMessages, visibleRows.length, searchMode, distinctSessions, matches, remoteMatches]);

  const openExport = useCallback(async () => {
    if (!selectedSession) return;
    setError(null);
    try {
      const response = await getConversationRange(selectedSession.id, 1, Math.max(1, selectedSession.message_count));
      // Export the conversation, as the Messages view lists it, not the tool rows between.
      setExportEvents(response.events.filter(isConversationRow));
      setExportOpen(true);
    } catch (cause) {
      setError(logActionFailure("conversation.archive.export", cause, { session_id: selectedSession.id }));
    }
  }, [selectedSession]);

  const confirmDelete = useCallback(async () => {
    if (!deleteTarget) return;
    const id = deleteTarget.id;
    try {
      await deleteSession(id);
    } catch (cause) {
      setDeleteFailure(logActionFailure("sessions.delete", cause, { session_id: id }));
      return;
    }
    setDeleteTarget(null);
    setDeleteFailure(null);
    setError(null);
    setArchive((current) => current.filter((row) => row.id !== id));
    setMatches((current) => current.filter((match) => match.sessionId !== id));
    setSelected((current) => current?.sessionId === id ? null : current);
    setSelectedArchiveId((current) => current === id ? null : current);
    notifyArchive();
    await refreshArchive();
  }, [deleteTarget, refreshArchive, notifyArchive]);

  // A native launch outlives navigation. Its result belongs to the workspace,
  // but only the reader that started it may close or display launch errors.
  const reader = useRef<{ refresh: typeof refreshArchive } | null>(null);
  useLayoutEffect(() => {
    if (!open) return;
    reader.current = { refresh: refreshArchive };
    return () => { reader.current = null; };
  }, [open, refreshArchive, selectedSession?.id, selected?.eventId, readerOpen]);

  const resumeTrigger = useRef<HTMLButtonElement>(null);
  const returningTo = useRef<string | null>(null);
  useEffect(() => {
    if (!returningTo.current || (inventoryStale && !inventoryFailure)) return;
    const sameReader = open && returningTo.current === selectedSession?.id;
    returningTo.current = null;
    if (!sameReader) return;
    const target = manageTrigger.current ?? resumeTrigger.current;
    const frame = requestAnimationFrame(() => {
      if (document.activeElement === document.body || document.activeElement === backRef.current) {
        (target && !target.disabled ? target : backRef.current)?.focus();
      }
    });
    return () => cancelAnimationFrame(frame);
  }, [open, selectedSession?.id, inventoryStale, inventoryFailure, archive]);

  const [recoveryErrors, setRecoveryErrors] = useState(new Map<string, ErrorInfo>());
  const clearRecoveryError = (id: string) => setRecoveryErrors(current => {
    if (!current.has(id)) return current;
    const next = new Map(current);
    next.delete(id);
    return next;
  });

  // Keep process launches serial. Reconcile the lists and notify other
  // consumers once per batch, including when only some actions succeeded.
  const runRecovery = async (action: "recover" | "dismiss" | "reopen", ids: string[]) => {
    const origin = reader.current;
    if (!origin || inventoryStale || recoveryRun.current || !ids.length) return;
    const run = new AbortController();
    recoveryRun.current = run;
    setError(null);
    setSummary(null);
    let attached = 0;
    let opened = 0;
    let failed = 0;
    let changed = false;
    let closing = false;
    try {
      for (const [index, id] of ids.entries()) {
        if (run.signal.aborted) break;
        if (action !== "dismiss" || ids.length > 1) setProgress({ action: action === "reopen" ? "recover" : action, current: index + 1, total: ids.length, stopping: false });
        setReopeningId(id);
        clearRecoveryError(id);
        let result: RecoverResult | undefined;
        try {
          if (action === "dismiss") {
            await dismissRecoverableSession(id);
          } else {
            // Retry ambiguous transport failures with the original key. A
            // confirmed launch completes the intent and retires its key.
            const intent = action + ":" + id;
            const key = recoveryKeys.current.get(intent) ?? newRequestId();
            recoveryKeys.current.set(intent, key);
            result = await (action === "recover" ? recoverSession : reopenSession)(id, key);
            recoveryKeys.current.delete(intent);
          }
        } catch (cause) {
          const operation = action === "dismiss" ? "sessions.recoverable.dismiss" : "sessions." + action;
          const failure = logActionFailure(operation, cause, { session_id: id });
          failed++;
          if (action !== "reopen" && orphansOnly && !searchingMessages) setRecoveryErrors(current => new Map(current).set(id, failure));
          else if (reader.current === origin) setError(failure);
          if (interruptsBatch(cause)) {
            // A lost response may have committed. Keep its intent key and
            // reconcile once before allowing another batch.
            refreshAfterBatch.current = true;
            if (index + 1 < ids.length && reader.current) setError({
              ...failure, message: t(strings.archiveDrawer.batchInterrupted, { reason: failure.message }),
            });
            break;
          }
          continue;
        }
        changed = true;
        if (result) {
          if (result.new_session_id === id) attached++;
          else opened++;
          const background = action === "recover" && (ids.length > 1 || !reader.current);
          if (background && onBackgroundResume) onBackgroundResume(result);
          else onReopened(result);
        }
        if (action === "reopen") {
          closing = reader.current === origin;
          break;
        }
        setArchive(current => current.filter(row => row.id !== id));
        setSelectedArchiveId(current => current === id ? null : current);
        if (reader.current === origin && isMobile && selectedSession?.id === id) setReaderOpen(false);
      }
      if (changed) {
        notifyArchive();
        if (action !== "reopen") window.dispatchEvent(new CustomEvent("web-console:recoverable-changed"));
        if (closing) onClose();
      }
    } finally {
      recoveryRun.current = null;
      const refresh = changed || refreshAfterBatch.current;
      refreshAfterBatch.current = false;
      if (refresh && !closing) void reader.current?.refresh();
      if (action === "recover" && (ids.length > 1 || !reader.current)) {
        setSummary({ attached, opened, failed, skipped: ids.length - attached - opened - failed });
      }
      setProgress(null);
      setReopeningId(null);
    }
  };
  const reopenById = (id: string) => runRecovery("reopen", [id]);
  const recoverOne = (id: string) => runRecovery("recover", [id]);
  const dismissOne = (id: string) => runRecovery("dismiss", [id]);
  const canResume = (row: ArchivedSession) => row.restore_state === "reopenable" && !row.live_session_id;
  const recoveryIds = orphanRows.filter(canResume).map(row => row.id);
  const batchStatus = summary ? (
    <Cluster gap="xs">
      <Text role="status" textStyle="label">{t(strings.archiveDrawer.resumeSummary, summary)}</Text>
      <Button variant="ghost" onClick={() => setSummary(null)}>{t(strings.archiveDrawer.hideSummary)}</Button>
    </Cluster>
  ) : progress && (
    <Cluster gap="xs">
      <progress className="w-16 accent-current" aria-hidden value={progress.total === 1 ? undefined : progress.current - 1} max={progress.total} />
      <Text role="status" textStyle="label">
        {t(progress.action === "recover" ? strings.archiveDrawer.resumeProgress : strings.archiveDrawer.dismissProgress, { current: progress.current, total: progress.total })}
        <span className="inline-block max-w-40 truncate align-bottom ms-1">{archive.find(row => row.id === reopeningId)?.pane_name}</span>
      </Text>
      {progress.current < progress.total && (
        <Button variant="secondary" disabled={progress.stopping} data-testid="archive-stop-batch" onClick={() => {
          recoveryRun.current?.abort();
          setProgress({ ...progress, stopping: true });
        }}>{t(progress.stopping ? strings.archiveDrawer.stoppingBatch : strings.archiveDrawer.stopBatch)}</Button>
      )}
    </Cluster>
  );

  const currentFailure = selectedSession ? recoveryErrors.get(selectedSession.id) : undefined;

  // A destination must still be present in this workspace before offering it.
  const paneIds = useMemo(() => new Set(livePanes?.map(pane => pane.sessionId)), [livePanes]);
  const liveDestination = (row?: ArchivedSession) => {
    if (!row) return undefined;
    const id = row.live_session_id;
    return id && id !== row.id && paneIds.has(id) && onActivateSession ? id : undefined;
  };
  const liveId = !inventoryStale && selectedSession && liveDestination(archiveById.get(selectedSession.id));
  const eligibilityNotice = inventoryFailure && (
    <ErrorBanner error={{ ...inventoryFailure, retry: true }} onRetry={() => void refreshArchive()} />
  );
  const recoveryLabel = (row: ArchivedSession) => {
    if (!row.awaiting_recovery && row.restore_state !== "reopenable") return t(RESTORE_STATE_LABEL[row.restore_state]);
    if (inventoryStale && !inventoryFailure) return t(strings.app.loading);
    if (inventoryStale || !canResume(row)) return t(strings.archiveDrawer.resumeUnavailable);
    return t(row.awaiting_recovery ? strings.archiveDrawer.resumeReady : RESTORE_STATE_LABEL.reopenable);
  };
  const searchLabel = t(sessionSearch ? strings.archiveDrawer.sessionSearch : strings.archiveDrawer.searchPlaceholder);

  useEffect(() => {
    receiptRequest.current++;
    setReceipt(null);
    setReceiptLoading(false);
  }, [open, selectedSession?.id]);

  const inspectReceipt = useCallback(async () => {
    if (!selectedSession) return;
    const request = ++receiptRequest.current;
    setReceiptLoading(true);
    setError(null);
    try {
      const command = selectedSession.awaiting_recovery ? "dismiss" : "archive";
      const result = await getContinuityReceipt(`${command}:${selectedSession.id}`);
      if (request === receiptRequest.current) setReceipt(result);
    } catch (cause) {
      if (request !== receiptRequest.current) return;
      setReceipt(null);
      const failure = logActionFailure("sessions.continuity.receipt.get", cause, { session_id: selectedSession.id });
      setError({ ...failure, message: failure.message || t(strings.archiveDrawer.receiptNotFound) });
    } finally {
      if (request === receiptRequest.current) setReceiptLoading(false);
    }
  }, [selectedSession, t]);

  const hasInterrupted = archive.some(row => row.awaiting_recovery);
  const searchModes: Array<{ value: typeof activeMode; label: string }> = [
    { value: "sessions", label: t(strings.archiveDrawer.sessionsMode) },
    { value: "text", label: t(strings.archiveDrawer.textSearch) },
    { value: "semantic", label: t(strings.archiveDrawer.semanticSearch) },
    { value: "node", label: t(strings.archiveDrawer.nodeSearch) },
  ];
  if (hasInterrupted) {
    searchModes.unshift({ value: "interrupted", label: t(strings.archiveDrawer.crashOrphans, { count: orphanRows.length }) });
  }
  const changeMode = (id: string) => {
    const mode = searchModes.find(item => item.value === id);
    if (!mode || mode.value === activeMode) return;
    if ((mode.value === "semantic" && agentType === "none") ||
        ((mode.value === "sessions" || mode.value === "interrupted") && !sessionAgents.has(agentType))) {
      setAgentType("all");
    }
    setActiveMode(mode.value);
    setSelectedArchiveId(null);
    setReaderOpen(false);
    setSearchFailure(null);
    setSearchNotice(null);
    setSelected(null);
    setSelectedRemote(null);
    setLoading(false);
  };
  const GermanContractShowcase = import.meta.env.DEV && new URLSearchParams(window.location.search).get("rcl-contract-showcase") === "1";
  const primary = !selectedSession ? undefined : liveId && onActivateSession ? {
    id: "activate",
    testId: "archive-go-to-live",
    label: t(strings.archiveDrawer.goToLivePane),
    disabled: reopeningId !== null,
    onSelect: () => { onClose(); onActivateSession(liveId); },
  } : {
    id: "reopen",
    testId: selectedSession.awaiting_recovery ? "archive-reattach" : "archive-reopen",
    label: GermanContractShowcase ? "Sitzung wiederherstellen" : (selectedSession.awaiting_recovery ? t(strings.recoverableSessions.reattach) : t(strings.archiveDrawer.reopen)),
    disabled: inventoryStale || reopeningId !== null || !canResume(selectedSession),
    onSelect: () => selectedSession.awaiting_recovery ? void recoverOne(selectedSession.id) : void reopenById(selectedSession.id),
  };
  const readerTitle = selectedSession
    ? selectedNativeHarness ? `${selectedNativeHarness} · Native archive` : archiveTitle(selectedSession)
    : selectedRemote?.sessionId;
  // A matching event takes precedence over an older inventory snapshot.
  const terminalOnly = !selected && !liveId && selectedSession?.agent_type === "none"
    && selectedSession.restore_state === "nothing_to_restore" && selectedSession.message_count === 0;
  const compactReadOnly = (selectedIsArchived || Boolean(selectedNativeHarness)) && !liveId && selectedSession?.restore_state === "read_only"
    && !selectedSession.awaiting_recovery && !selectedSession.restore_state_reason && !selectedSession.archive_note;
  const narrowHeader = useMediaQuery("(max-width: 23.99rem)");
  const iconOnly = isMobile && (narrowHeader || (primary?.label.length ?? 0) > 7);
  const mobileHeader = mobileReader && readerHeader(
    <IconButton size="lg" ref={backRef} aria-label={t(strings.archiveDrawer.resultsHeading)}
      onClick={() => setReaderOpen(false)} data-testid="archive-back">
      {document.documentElement.dir === "rtl" ? <ArrowRight aria-hidden /> : <ArrowLeft aria-hidden />}
    </IconButton>,
    <span className="grid min-w-0">
      <Text as="span" data-testid={selectedNativeHarness ? "native-archive-heading" : undefined} textStyle="label" className="line-clamp-2 break-words" title={readerTitle}>{selectedNativeHarness ?? readerTitle}</Text>
      {!terminalOnly && <Text as="span" textStyle="caption" tone="muted" truncate>{compactReadOnly
        ? [t(strings.archiveDrawer.state_read_only), selectedNativeHarness && selectedSession?.id.slice(-8)].filter(Boolean).join(" · ")
        : selectedSession && !selectedNativeHarness && !narrowHeader
          ? [selectedSession.agent_type, t(strings.archiveDrawer.messageCount, { count: selectedSession.message_count })].join(" · ")
          : selectedSession?.agent_type ?? selectedRemote?.harness}</Text>}
    </span>,
    Boolean(selectedSession && primary),
  );
  const readerActions = (!isMobile || mobileReader) && selectedSession && primary && (
    <>
      {!terminalOnly && !compactReadOnly && (!selectedNativeHarness || liveId) && (!isMobile || !primary.disabled || reopeningId !== null || inventoryStale) && (
        <Button ref={resumeTrigger} variant="primary" size={iconOnly ? "icon" : "lg"} data-testid={primary.testId}
          aria-label={primary.label} title={primary.label} disabled={primary.disabled} onClick={primary.onSelect}>
          {!iconOnly ? primary.label : primary.id === "activate" ? <ArrowUpRight aria-hidden /> : <Play aria-hidden />}
        </Button>
      )}
      <Menu>
        <PopoverTrigger asChild aria-haspopup="menu">
          <IconButton size="lg" aria-label={t(strings.archiveDrawer.moreActions)} data-testid="archive-more"><Ellipsis aria-hidden /></IconButton>
        </PopoverTrigger>
        <MenuContent aria-label={t(strings.archiveDrawer.moreActions)}>
          {!terminalOnly && <MenuItem onSelect={() => setDetailsOpen(value => !value)}>{t(detailsOpen ? strings.archiveDrawer.hideDetails : strings.archiveDrawer.details)}</MenuItem>}
          {mobileReader && selectedSession?.awaiting_recovery && (
            <MenuItem disabled={inventoryStale || reopeningId !== null} onSelect={() => void dismissOne(selectedSession.id)}>
              {t(strings.recoverableSessions.dismiss)}
            </MenuItem>
          )}
          {iconOnly && !primary.disabled && <MenuItem onSelect={primary.onSelect}>{primary.label}</MenuItem>}
          {selectedIsArchived && <>
            {!terminalOnly && <MenuItem onSelect={() => void openExport()}>
              {GermanContractShowcase ? "Verlauf sicher exportieren" : t(strings.archiveDrawer.export)}
            </MenuItem>}
            <MenuItem disabled={receiptLoading} onSelect={() => void inspectReceipt()}>
              {GermanContractShowcase ? "Beleg anzeigen" : t(strings.archiveDrawer.receipt)}
            </MenuItem>
            <MenuItem onSelect={() => { setDeleteFailure(null); setDeleteTarget(selectedSession); }}>
              {GermanContractShowcase ? "Sitzung dauerhaft löschen" : t(strings.archiveDrawer.delete)}
            </MenuItem>
          </>}
          {mobileHeader && mobileHeader.closeInMenu && <MenuItem onSelect={onClose}>{t(strings.archiveDrawer.close)}</MenuItem>}
        </MenuContent>
      </Menu>
    </>
  );

  const filterToggle = searchMode !== "node" && (
    <IconButton size="lg" aria-label={t(strings.messageJumpList.filtersToggle)} data-testid="archive-filters"
      aria-expanded={filtersOpen} onClick={() => setFiltersOpen(!filtersOpen)}>
      <SlidersHorizontal aria-hidden />
    </IconButton>
  );
  const grouping = (
    <Select variant="toolbar" data-testid="archive-grouping" aria-label={t(strings.archiveDrawer.groupBy)}
              value={groupBy} onValueChange={value => setGroupBy(value === "date" ? "date" : "project")}
              options={[
                { value: "project", label: t(strings.archiveDrawer.byProject) },
                { value: "date", label: t(strings.archiveDrawer.byDate) },
              ]} />
  );
  const searchTools = (
    <Stack inset="sm" gap="xs">
      <SearchInput
        shape="rounded"
        appearance="toolbar"
        ref={searchRef}
        testId="archive-search-input"
        groupTestId="archive-search-group"
        value={query}
        onValueChange={setQuery}
        placeholder={t(narrowHeader ? strings.sentHistory.filterPlaceholder : sessionSearch ? strings.archiveDrawer.findSession : strings.messageJumpList.searchPlaceholder)}
        aria-label={searchLabel}
        actions={(
          <>
            <Select variant="toolbar" data-testid="archive-search-mode" aria-label={t(strings.archiveDrawer.resultsHeading)}
              value={activeMode} onValueChange={changeMode}
              options={searchModes} />
            {!isMobile && filterToggle}
          </>
        )}
      />
      {(filtersOpen || searchMode === "node") && (
        <Cluster gap="xs">
          {sessionSearch && (!isMobile || narrowHeader) && grouping}
          {searchMode === "node" && (
            <Input data-testid="archive-node-id" aria-label={t(strings.archiveDrawer.nodeIdLabel)}
              value={nodeId} onChange={event => setNodeId(event.target.value)}
              placeholder={t(strings.archiveDrawer.nodeIdPlaceholder)} />
          )}
          <Select variant="toolbar" data-testid="archive-agent-filter" aria-label={t(strings.archiveDrawer.allAgents)}
            value={agentType} onValueChange={setAgentType}
            options={[
              { value: "all", label: t(strings.archiveDrawer.allAgents) },
              ...archiveProviders.filter(({ value }) => !sessionSearch || value === agentType || sessionAgents.has(value)),
              ...(searchMode === "semantic" ? [] : [{ value: "none", label: t(strings.archiveDrawer.shell) }]),
            ]} />
          <Select variant="toolbar" data-testid="archive-time-filter" aria-label={t(strings.archiveDrawer.anyTime)}
            value={timeRange} disabled={searchMode !== "text" && !sessionSearch} onValueChange={setTimeRange}
            options={[
              { value: "any", label: t(strings.archiveDrawer.anyTime) },
              { value: "7d", label: t(strings.archiveDrawer.last7Days) },
              { value: "30d", label: t(strings.archiveDrawer.last30Days) },
              { value: "365d", label: t(strings.archiveDrawer.lastYear) },
            ]} />
          {!sessionSearch && <>
            <Checkbox data-testid="archive-my-messages" checked={myMessages}
              label={t(strings.archiveDrawer.myMessages)} onCheckedChange={setMyMessages} />
            {searchMode === "text" && <Checkbox data-testid="archive-all-states" checked={allStates}
              label={t(strings.archiveDrawer.allStates)} onCheckedChange={setAllStates} />}
          </>}
        </Cluster>
      )}
      {searchFailure
        ? <ErrorBanner error={searchFailure} onDismiss={() => setSearchFailure(null)} />
        : searchNotice && <Text role="status" data-testid="archive-search-notice" textStyle="caption" tone="muted">{searchNotice}</Text>}
      {searchMode === "text" && timeRange !== "any" && (
        <Text role="note" data-testid="archive-source-time-note" textStyle="caption" tone="muted">{t(strings.archiveDrawer.nativeTimeFilterNotice)}</Text>
      )}
      {open && batchStatus}
      {eligibilityNotice}
      {error && <ErrorBanner error={error} onDismiss={() => setError(null)} />}
      {continuityWarning && <Text role="status" data-testid="archive-continuity-warning" textStyle="body">{continuityWarning}</Text>}
    </Stack>
  );

  return (
    <>
      {!open && batchStatus && (
        <div className="fixed bottom-4 start-1/2 z-wc-toast w-max max-w-[95vw] -translate-x-1/2 rounded-xl border border-wc-default bg-wc-panel px-4 py-3 shadow-xl">
          {batchStatus}
        </div>
      )}
      <FullPageDrawer
        avoidKeyboard
        initialFocusRef={isMobile ? titleRef : searchRef}
        open={open}
        onClose={onClose}
        {...(mobileHeader ? mobileHeader.props : {
          dismissAffordance: isMobile ? "auto" as const : "close" as const,
          title: (
            <span data-testid={!isMobile && selectedNativeHarness ? "native-archive-heading" : undefined} tabIndex={-1} ref={titleRef} className="block truncate" title={!isMobile ? readerTitle : undefined}>
              {isMobile ? t(strings.archiveDrawer.shortTitle) : readerTitle || t(strings.archiveDrawer.title)}
            </span>
          ),
        })}
        headerActions={isMobile && !mobileReader ? (
          <Inline gap="2xs">
            {sessionSearch && !narrowHeader && grouping}
            {filterToggle}
          </Inline>
        ) : readerActions}
        footer={isMobile && !mobileReader && activeMode === "sessions" && hasInterrupted && (
          <Inline justify="between" gap="xs">
            <Text textStyle="caption" tone="muted">{t(strings.archiveDrawer.readyCount, {
              count: inventoryStale ? 0 : browseRows.filter(row => canResume(row) && !liveDestination(row)).length,
            })}</Text>
            <Button variant="ghost" onClick={() => changeMode("interrupted")}>
              {t(strings.archiveDrawer.interruptedCount, { count: orphanRows.length })}
              {document.documentElement.dir === "rtl" ? <ArrowLeft aria-hidden /> : <ArrowRight aria-hidden />}
            </Button>
          </Inline>
        )}
        ariaLabel={t(strings.archiveDrawer.title)}
        headerExtra={!mobileReader && (
          <Text data-testid="archive-search-counts" textStyle="caption" tone="muted">
            {!isMobile && readerTitle && t(compactReadOnly ? strings.archiveDrawer.state_read_only : strings.archiveDrawer.title) + " · "}
            {isMobile && sessionSearch ? t(strings.archiveDrawer.sessionsCount, { count: visibleRows.length }) : t(strings.archiveDrawer.resultCounts, { messages: displayedMessageCount.toLocaleString(i18n.resolvedLanguage), sessions: displayedSessionCount.toLocaleString(i18n.resolvedLanguage) })}
          </Text>
        )}
        closeLabel={t(strings.archiveDrawer.close)}
        testId="archive-drawer"
        subheader={!isMobile ? undefined : mobileReader ? (batchStatus || eligibilityNotice || error) && (
          <Stack inset="sm" align="start">
            {open && batchStatus}
            {eligibilityNotice}
            {error && <ErrorBanner error={error} onDismiss={() => setError(null)} />}
          </Stack>
        ) : (
          searchTools
        )}
      >
        <CollectionPage
          mode="controlled"
          inspectorFocusRef={backRef}
          mobilePane={mobileReader ? "inspector" : "collection"}
          detailLabel={t(strings.archiveDrawer.readerHeading)}
          regions={{
            header: false,
            filters: false,
            collection: <>
              {!isMobile && searchTools}
              {!searchingMessages ? (
              <CollectionList
                key={orphansOnly ? "interrupted" : "archive"}
                appearance="rows"
                items={visibleRows}
                groupBy={groupRows}
                virtualize={visibleRows.length > 20 ? { estimateItemHeight: 94, overscan: 4 } : false}
                toolbar={orphansOnly && orphanRows.length > 0 && (
                  <Stack data-testid="archive-orphan-results" inset="sm">
                    <Cluster gap="xs">
                      <Button variant="secondary" onClick={() => setBatch({ action: "recover", ids: recoveryIds })} disabled={inventoryStale || reopeningId !== null || recoveryIds.length === 0}>
                        {t(strings.recoverableSessions.reattachAll)}{!inventoryStale && ` (${recoveryIds.length})`}
                      </Button>
                      <Button variant="ghost" onClick={() => setBatch({ action: "dismiss", ids: orphanRows.map(row => row.id) })} disabled={inventoryStale || reopeningId !== null}>
                        {t(strings.recoverableSessions.dismissAll)}
                      </Button>
                    </Cluster>
                  </Stack>
                )}
                label={t(strings.archiveDrawer.resultsHeading)}
                currentKey={isMobile && !mobileReader ? undefined : selectedArchiveId ?? undefined}
                onOpen={row => { setReaderOpen(true); setSelected(null); setSelectedArchiveId(row.id); }}
                empty={<EmptyState density="compact" icon={<Archive aria-hidden />} title={t(strings.archiveDrawer.noResults)} />}
                renderItem={row => {
                  const hasLivePane = !inventoryStale && Boolean(liveDestination(row));
                  const rowButton = (
                    <ArchiveSessionRow row={row} groupedBy={groupBy}
                      testId={row.awaiting_recovery ? `recoverable-row-${row.id}` : `archive-session-${row.id}`}
                      available={!inventoryStale && canResume(row)} active={hasLivePane}
                      status={hasLivePane ? t(strings.archiveDrawer.alreadyOpen)
                        : recoveryLabel(row)}
                      failure={recoveryErrors.get(row.id)?.message} />
                  );

                  // Reopen is the only action worth accelerating here: it is the
                  // reason the drawer is open, and the detail pane already offers
                  // export and permanent deletion behind their own confirmations.
                  // A row that cannot be reopened gets no gesture rather than a
                  // disabled one, so the affordance never lies.
                  if (inventoryStale || reopeningId !== null || !isMobile || row.awaiting_recovery || !canResume(row)) {
                    return rowButton;
                  }
                  return (
                    <SwipeActions
                      key={row.id}
                      testId={`archive-swipe-${row.id}`}
                      label={t(strings.archiveDrawer.swipeActionsAria, { name: row.pane_name })}
                      open={swipeOpenArchiveId === row.id}
                      onOpenChange={(next: boolean) => { setSwipeOpenArchiveId(next ? row.id : null); }}
                      actions={[
                        {
                          id: "reopen",
                          label: t(strings.archiveDrawer.reopen),
                          icon: <RotateCcw className="h-4 w-4" aria-hidden />,
                          tone: "primary",
                          onSelect: () => { void reopenById(row.id); },
                        },
                      ]}
                    >
                      {rowButton}
                    </SwipeActions>
                  );
                }}
              />
            ) : loading ? (
              <Stack inset="sm"><Text role="status" tone="muted">{t(strings.archiveDrawer.searching)}</Text></Stack>
            ) : (
              <CollectionList
                key="messages"
                appearance="rows"
                items={searchRows}
                label={t(strings.archiveDrawer.resultsHeading)}
                virtualize={searchRows.length > 20 ? { estimateItemHeight: 112, overscan: 4 } : false}
                currentKey={isMobile && !mobileReader ? undefined : currentHit}
                empty={<EmptyState density="compact" icon={<Archive aria-hidden />} title={t(strings.archiveDrawer.noResults)} />}
                onOpen={({ local, remote }) => {
                  setReaderOpen(true);
                  setSelected(local);
                  setSelectedRemote(remote);
                  setSelectedArchiveId(local?.sessionId ?? null);
                }}
                renderItem={({ local, remote }) => {
                  const match = local ?? remote;
                  const row = local ? archiveById.get(local.sessionId) : undefined;
                  const native = !remote && !row ? nativeArchiveProvider(match.sessionId) : undefined;
                  const title = remote
                    ? remote.source === "node" ? remote.nodeId : t(strings.archiveDrawer.semanticSearch)
                    : row?.pane_name ?? (native ? match.sessionId.slice(-8) : match.sessionId.slice(0, 8));
                  const agent = remote?.harness || row?.agent_type || native?.label || match.role;
                  const indexed = remote ? remote.source === "node" : native;
                  const kind = match.occurredAt ? t(strings.archiveDrawer.messageKind) : indexed ? t(strings.archiveDrawer.indexedKind) : null;
                  const speaker = match.role === "user" ? t(strings.archiveDrawer.you) : null;
                  const testId = remote ? `archive-remote-hit-${remote.source}-${match.eventId}` : `archive-hit-${match.eventId}`;
                  return (
                    <div data-rcl-collection-content data-testid={testId}>
                      <Text as="strong" textStyle="heading" data-rcl-collection-title truncate>{title} · {agent}</Text>
                      <Text textStyle="body" data-rcl-collection-description>{highlightedExcerpt(match.excerpt, query)}</Text>
                      <Text textStyle="label" tone="muted" data-rcl-collection-meta>
                        {[kind, formatRelativeTime(match.occurredAt || match.createdAt), speaker, remote?.sessionId.slice(0, 8)].filter(Boolean).join(" · ")}
                      </Text>
                    </div>
                  );
                }}
              />
            )}
            </>,
            inspector: isMobile && !mobileReader ? null : selectedSession ? (
              <CollectionReader key={selectedSession.id} contextLabel={t(strings.archiveDrawer.details)}
                context={(terminalOnly || detailsOpen || currentFailure || receipt || (primary?.disabled && !compactReadOnly) ||
                  (!isMobile && (selectedSession.awaiting_recovery || selectedSession.archive_note || (!selectedIsArchived && !compactReadOnly)))) && <>
                  <Stack inset="sm" gap="xs" textAlign={terminalOnly ? "center" : undefined}>
                    {terminalOnly ? <>
                      <EmptyState density="compact" icon={<Terminal aria-hidden />}
                        title={t(strings.archiveDrawer.terminalSession)} description={t(strings.archiveDrawer.terminalHistory)} />
                      <Text textStyle="caption" tone="muted">{t(selectedSession.awaiting_recovery ? strings.archiveDrawer.interruptedAt : strings.archiveDrawer.archivedAt, { time: formatRelativeTime(selectedSession.archived_at) })}</Text>
                      {selectedSession.cwd && <Text textStyle="body">{selectedSession.cwd}</Text>}
                    </> : (detailsOpen || !selectedIsArchived) && <>
                    {!selectedNativeHarness && <Text as="h3" textStyle="heading" truncate>{readerTitle}</Text>}
                    <Text textStyle="caption" tone="muted" truncate title={selectedSession.cwd}>
                      {selectedIsArchived
                        ? [selectedSession.agent_type, t(selectedSession.awaiting_recovery ? strings.archiveDrawer.interruptedAt : strings.archiveDrawer.archivedAt, { time: formatRelativeTime(selectedSession.archived_at) }), t(strings.archiveDrawer.messageCount, { count: selectedSession.message_count }), selectedSession.cwd].filter(Boolean).join(" · ")
                        : selectedNativeHarness ? `${t(selected?.occurredAt ? strings.archiveDrawer.messageKind : strings.archiveDrawer.indexedKind)} · ${formatRelativeTime(selected?.occurredAt || selected?.createdAt || selectedSession.created_at)}` : null}
                    </Text>
                    </>}
                    {!terminalOnly && (selectedSession.awaiting_recovery ? (
                        <Text textStyle="label" tone={canResume(selectedSession) ? "accent" : "muted"}>
                          {liveId ? t(strings.archiveDrawer.alreadyOpen) : selectedSession.restore_state_reason || recoveryLabel(selectedSession)}
                        </Text>
                    ) : <Text textStyle="caption" tone="muted">{liveId ? t(strings.archiveDrawer.alreadyOpen) : recoveryLabel(selectedSession)}{!liveId && selectedSession.restore_state_reason ? ` — ${selectedSession.restore_state_reason}` : ""}</Text>)}
                    {selectedIsArchived && !liveId && selectedSession.agent_type !== "none" && !canResume(selectedSession)
                      && selectedSession.restore_state_reason && !inventoryFailure && (
                      selectedSession.agent_missing && onManageAgent ? (
                        <Button ref={manageTrigger} variant="ghost" data-testid="archive-manage-agent"
                          disabled={inventoryStale || reopeningId !== null}
                          onClick={() => onManageAgent(selectedSession.agent_type, manageTrigger, () => {
                            returningTo.current = selectedSession.id;
                            void reader.current?.refresh();
                          })}>
                          {t(strings.launcher.manageAgents)}
                        </Button>
                      ) : <Button variant="ghost" data-testid="archive-check-recovery" disabled={inventoryStale || reopeningId !== null}
                        onClick={() => void refreshArchive()}>
                        {t(strings.archiveDrawer.checkRecovery)}
                      </Button>
                    )}
                    {selectedSession.awaiting_recovery && !mobileReader && <Button variant="ghost" data-testid="archive-dismiss" disabled={inventoryStale || reopeningId !== null}
                      title={t(strings.recoverableSessions.dismissTitle)} onClick={() => void dismissOne(selectedSession.id)}>
                      {t(strings.recoverableSessions.dismiss)}
                    </Button>}
                    {selectedSession.archive_note && <Text as="p" data-testid="archive-note">{selectedSession.archive_note}</Text>}
                    {currentFailure && <ErrorBanner error={currentFailure} onDismiss={() => clearRecoveryError(selectedSession.id)} />}
                  </Stack>
                  {receipt && <Separator />}
                  {receipt && (
                    <Stack inset="sm" data-testid="archive-receipt">
                      <Text textStyle="caption" tone="muted">
                        {receipt.status} · {receipt.command} · {receipt.fromState} → {receipt.toState}
                        {receipt.errorCode && ` · ${receipt.errorCode}`}
                      </Text>
                    </Stack>
                  )}
                </>}>
                {!terminalOnly && <MessagesPane
                    key={`${selectedSession.id}:${selected?.eventId ?? "archive"}`}
                    sessionId={selectedSession.id}
                    readOnly
                    focusEventId={selected?.eventId}
                    focusSequence={selected?.sequence}
                    onSendToComposer={activeSessionId ? onSendToComposer : undefined}
                    onPlayFromHere={noop}
                    onPlayEvent={noop}
                    activeSpeakingEventId={null}
                    isTtsSpeaking={false}
                    summarizeLevel="moderate"
                    selectedVersionForEvent={activeVersion}
                    summarizingEventId={null}
                    getSummarizeError={noError}
                    onClearSummarizeError={noop}
                    onToggleSummarized={noop}
                    onChangeLevel={noop}
                    playbackFocusRequest={null}
                />}
              </CollectionReader>
            ) : selectedRemote ? (
              <ScrollArea key={hitKey(selectedRemote, selectedRemote.source)} role="article" tabIndex={0}
                aria-label={t(strings.archiveDrawer.readerHeading)}
                data-testid="archive-remote-preview" data-source={selectedRemote.source} data-node-id={selectedRemote.nodeId}
                className="min-h-0 flex-1 [overflow-wrap:anywhere]">
                <Stack inset="md" gap="sm">
                  <Text textStyle="label">{selectedRemote.source === "node" ? t(strings.archiveDrawer.nodePreview, { node: selectedRemote.nodeId ?? "" }) : t(strings.archiveDrawer.semanticPreview)}</Text>
                  <Text textStyle="caption" tone="muted">{selectedRemote.harness ?? "agent"} · {selectedRemote.sessionId} · {selectedRemote.eventId}</Text>
                  <Text as="p" textStyle="body" className="whitespace-pre-wrap">{selectedRemote.excerpt}</Text>
                  <Text textStyle="caption" tone="muted">{t(strings.archiveDrawer.remotePreviewOnly)}</Text>
                </Stack>
              </ScrollArea>
            ) : (
              <div className="flex h-full items-center justify-center p-6 text-sm text-wc-text-muted">{t(strings.archiveDrawer.selectResult)}</div>
            ),
          }}
        />
      </FullPageDrawer>

      <MessageExportDrawer open={exportOpen} events={exportEvents} onClose={() => { setExportOpen(false); }} />
      <AlertDialog
        open={batch !== null}
        title={t(batch?.action === "recover" ? strings.archiveDrawer.resumeBatchTitle : strings.archiveDrawer.dismissBatchTitle, { count: batch?.ids.length ?? 0 })}
        description={t(batch?.action === "recover" ? strings.archiveDrawer.resumeBatchBody : strings.archiveDrawer.dismissBatchBody, { count: batch?.ids.length ?? 0 })}
        cancelLabel={t(strings.confirmDelete.cancel)}
        confirmLabel={t(batch?.action === "recover" ? strings.recoverableSessions.reattachAll : strings.recoverableSessions.dismissAll)}
        onCancel={() => setBatch(null)}
        onConfirm={() => { if (batch) void runRecovery(batch.action, batch.ids); setBatch(null); }}
        testIdPrefix="archive-batch"
      />
      <AlertDialog
        open={deleteTarget !== null}
        title={t(strings.archiveDrawer.deleteTitle)}
        description={t(strings.archiveDrawer.deleteBody, { name: deleteTarget?.pane_name ?? "" })}
        cancelLabel={t(strings.confirmDelete.cancel)}
        confirmLabel={t(strings.archiveDrawer.deleteConfirm)}
        destructive
        status={deleteFailure ? "error" : "default"}
        errorMessage={deleteFailure
          ? [deleteFailure.message, deleteFailure.recovery, errorReference(deleteFailure)].filter(Boolean).join(" · ")
          : undefined}
        onCancel={() => { setDeleteTarget(null); setDeleteFailure(null); }}
        onConfirm={confirmDelete}
        testIdPrefix="archive-delete"
      />
    </>
  );
}
