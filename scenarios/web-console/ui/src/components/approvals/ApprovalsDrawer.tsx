import { DecisionPacket } from "./DecisionPacket";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { useShallow } from "zustand/react/shallow";
import { useTranslation } from "react-i18next";
import type { TFunction } from "i18next";
import { X, AlertTriangle, ShieldCheck } from "lucide-react";
import { CollectionPage, useCollectionSinglePane } from "@vrooli/react-component-library/CollectionPage/1";
import { CollectionList } from "@vrooli/react-component-library/CollectionList/1";
import { SearchInput } from "@vrooli/react-component-library/SearchInput/1";
import { Select } from "@vrooli/react-component-library/Select/2";
import { Cluster } from "@vrooli/react-component-library/Cluster/1";
import { StatusBadge } from "@vrooli/react-component-library/StatusBadge/1";
import { Stack } from "@vrooli/react-component-library/Stack/1";
import { Text } from "@vrooli/react-component-library/Text/1";
import { Container } from "@vrooli/react-component-library/Container/1";
import { Separator } from "@vrooli/react-component-library/Separator/1";
import { Card, CardContent, CardHeader, CardTitle } from "@vrooli/react-component-library/Card/1";
import { Textarea } from "@vrooli/react-component-library/Textarea/1";
import { FullPageDrawer } from "@vrooli/react-component-library/FullPageDrawer/1";
import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";
import { EmptyState } from "@vrooli/react-component-library/EmptyState/1";
import { ErrorState } from "@vrooli/react-component-library/ErrorState/1";
import { Button } from "@vrooli/react-component-library/Button/2";
import { strings } from "../../consts/strings";
import { APIError, errorReference, logActionFailure } from "../../lib/errors";
import { useStrings } from "@vrooli/react-component-library/useLocale/1";
import { useApprovals } from "../../hooks/useApprovals";
import { useApprovalsStore } from "../../stores/useApprovalsStore";
import { useWorkspaceStore } from "../../stores/useWorkspaceStore";
import { getFirstUnreadReplyEvent, getSessionUnreadCount, useConversationStore, type SessionConversationState } from "../../stores/useConversationStore";
import { useSessionActivityStore } from "../../stores/useSessionActivityStore";
import {
  answerApproval,
  getApproval,
  type ApprovalDecision,
} from "../../api/approvals";
import { useAuthStore } from "../../stores/authStore";
import ErrorBanner from "../ErrorBanner";
import ApprovalContextPanel from "./ApprovalContextPanel";
import ApprovalLinkedText from "./ApprovalLinkedText";
import {
  approveOptionKey,
  currentChoice,
  decisionTitle,
  decisionCopy,
  isActionable,
  recommendedOption,
  relativeTime,
  secondaryOptions,
  sortDecisions,
  sourceLabel,
} from "./approvalsFormat";
import { buildSessionAttentionQueue, type SessionAttentionEntry } from "./attentionQueue";
import type { PreviewSourceContext } from "@vrooli/file-viewer";

export type FilterMode = "needs-you" | "pending" | "all" | "resolved" | "expired";
type AttentionSelection = { kind: "approval" | "session"; id: string; explicit: boolean; direct?: ApprovalDecision | "loading" | "missing" | "failed" };

function attentionSelection(item: AttentionListItem, explicit: boolean): AttentionSelection {
  const { value } = item;
  return { kind: value.kind, id: value.kind === "approval" ? value.decision.id : value.entry.sessionId, explicit };
}

type AttentionItem =
  | { kind: "approval"; decision: ApprovalDecision }
  | { kind: "session"; entry: SessionAttentionEntry };
interface AttentionListItem {
  id: string;
  testId: string;
  project?: string;
  title: string;
  summary?: string;
  meta?: string;
  status?: string;
  statusTone?: string;
  value: AttentionItem;
}

interface ApprovalsDrawerProps {
  open: boolean;
  onClose: () => void;
  onActivateSession?: (sessionId: string, intent?: "prompt") => void;
  /** Render as a routed page inside the workspace instead of a full-page drawer. */
  embedded?: boolean;
  /** Controlled filter when the route owns attention navigation. */
  filter?: FilterMode;
  onFilterChange?: (filter: FilterMode) => void;
  /** Routed item selected from the attention sidebar. */
  selectedItemId?: string;
  onSelectItem?: (itemId: string | null) => void;
  onOpenFilePreview?: (path: string, source: PreviewSourceContext) => void;
}

/**
 * One priority-ordered attention collection. RCL owns the responsive page,
 * collection rows, row actions, filters, and mobile collection/detail flow;
 * this component owns only attention data and approval/session actions.
 */
export default function ApprovalsDrawer({ open, onClose, onActivateSession, embedded = false, filter: controlledFilter, onFilterChange, selectedItemId, onSelectItem, onOpenFilePreview }: ApprovalsDrawerProps) {
  const { t } = useTranslation();
  const rclStrings = useStrings();
  const queryClient = useQueryClient();
  const isMobile = useCollectionSinglePane();

  const [internalFilter, setInternalFilter] = useState<FilterMode>("pending");
  const filter = controlledFilter ?? internalFilter;
  const setFilter = (next: FilterMode) => {
    if (onFilterChange) onFilterChange(next);
    else setInternalFilter(next);
  };
  const [query, setQuery] = useState("");
  const [selection, setSelection] = useState<AttentionSelection | null>(null);
  // Desktop previews the first row. Only a deliberate selection or deep link
  // should take over the mobile viewport when the window narrows.
  const mobilePane = selection?.explicit ? "inspector" : "collection";
  const titleRef = useRef<HTMLSpanElement>(null);
  const searchRef = useRef<HTMLInputElement>(null);
  const queueScroll = useRef(0);
  const queueVisible = !isMobile || mobilePane === "collection";
  const selectedId = selection?.kind === "approval" ? selection.id : null;
  const selectedSessionId = selection?.kind === "session" ? selection.id : null;
  const [note, setNote] = useState("");
  const [receipt, setReceipt] = useState<string | null>(null);
  const [confirming, setConfirming] = useState<{ decision: ApprovalDecision; optionKey: string; note: string } | null>(null);
  const [answering, setAnswering] = useState(false);
  const [answerError, setAnswerError] = useState<{ id: string; message: string; draft?: string } | null>(null);
  // Typed terminal states that replace the generic error banner with a tailored
  // action: session expired (sign in), or already resolved by someone else.
  const [sessionExpired, setSessionExpired] = useState(false);
  const [alreadyResolved, setAlreadyResolved] = useState(false);
  // Optimistic: ids answered this session, hidden from the actionable list
  // immediately so a row never briefly shows as still-actionable before refetch.
  const [answeredIds, setAnsweredIds] = useState<ReadonlySet<string>>(() => new Set());
  const signIn = useAuthStore((s) => s.signIn);
  const authError = useAuthStore((s) => s.error);
  const panes = useWorkspaceStore((s) => s.panes);
  const groups = useWorkspaceStore((s) => s.groups);
  const activities = useSessionActivityStore((s) => s.activities);
  const unreadCounts = useConversationStore(useShallow((state) => Object.fromEntries(panes.map((pane) => [
    pane.sessionId,
    getSessionUnreadCount(state, pane.sessionId),
  ]))));
  const groupNames = useMemo(() => Object.fromEntries(groups.map(group => [group.id, group.name])), [groups]);
  const attentionSessions = useMemo(() => buildSessionAttentionQueue(panes, activities, unreadCounts, groupNames),
    [activities, groupNames, panes, unreadCounts]);
  // An ask can come from a quiet pane outside the attention queue. Use the
  // raising session only as a fallback for a producer-supplied project.
  const decisionProject = useMemo(() => {
    const bySession = new Map(panes.map(pane => [pane.sessionId, pane.groupId ? groupNames[pane.groupId] : undefined]));
    return (decision: ApprovalDecision) => decision.projectName || bySession.get(decision.webConsoleSessionId ?? "");
  }, [panes, groupNames]);

  // Preview retained replies only while the queue is visible. Never hydrate
  // transcripts or advance a read cursor just to populate this list.
  const unreadSessions = useConversationStore(useShallow((state) => {
    const result: Record<string, SessionConversationState> = Object.create(null);
    if (!open || (filter !== "all" && filter !== "pending")) return result;
    for (const entry of attentionSessions) {
      if (entry.unreadCount === 0 || entry.category === "needs-you" || entry.destination !== "messages") continue;
      const session = state.sessions[entry.sessionId];
      if (session) result[entry.sessionId] = session;
    }
    return result;
  }));
  const previews = useMemo(() => {
    const result: Record<string, string> = Object.create(null);
    for (const [sessionId, session] of Object.entries(unreadSessions)) {
      const text = getFirstUnreadReplyEvent(session)?.text.trim();
      if (text) result[sessionId] = text.length > 420 ? text.slice(0, 420).trimEnd() + "…" : text;
    }
    return result;
  }, [unreadSessions]);

  // The pending queue AND the resolved view come from one hook; openOnly=false
  // when a history filter is active so resolved/expired rows are available.
  const wantsHistory = filter === "resolved" || filter === "all" || filter === "expired";
  const { data, isLoading, error, failureInfo, refetch } = useApprovals({ openOnly: !wantsHistory, enabled: open });

  // A deep link asks the drawer to open and land on one decision.
  const pendingDeepLinkId = useApprovalsStore((s) => s.pendingDeepLinkId);
  const clearDeepLinkIntent = useApprovalsStore((s) => s.clearDeepLinkIntent);

  const unavailable = error instanceof APIError && error.status === 503;
  const canRetryList = failureInfo?.retry === true;
  // A 401 can arrive from the background list poll too, not only from an answer.
  const listSessionExpired = error instanceof APIError && error.status === 401;
  const approvalSignInRequired = sessionExpired || listSessionExpired;

  const decisions = useMemo(() => {
    const rows = data ?? [];
    const filtered = rows.filter((d) => {
      // Optimistically drop rows answered this session from the pending/all view
      // so an answered row never flashes as still-actionable before the refetch.
      if (answeredIds.has(d.id) && (filter === "pending" || filter === "needs-you" || filter === "all")) return false;
      if (filter === "pending" || filter === "needs-you") return d.state === "pending";
      if (filter === "resolved") return d.state === "answered";
      if (filter === "expired") return d.state === "expired";
      return true; // all
    });
    const q = query.trim().toLowerCase();
    const searched = q
      ? filtered.filter(
          (d) =>
            decisionTitle(d).toLowerCase().includes(q) ||
            decisionProject(d)?.toLowerCase().includes(q) ||
            d.source.includes(q) ||
            d.question.toLowerCase().includes(q) ||
            sourceLabel(d.source).toLowerCase().includes(q) ||
            d.kind.toLowerCase().includes(q),
        )
      : filtered;
    return sortDecisions(searched);
  }, [data, filter, query, answeredIds, decisionProject]);
  const visibleAttentionSessions = useMemo(() => {
    if (filter === "resolved" || filter === "expired") return [];
    const candidates = filter === "needs-you" ? attentionSessions.filter(entry => entry.category === "needs-you") : attentionSessions;
    const q = query.trim().toLocaleLowerCase();
    return q
      ? candidates.filter((entry) =>
          entry.name.toLocaleLowerCase().includes(q) ||
          (entry.groupName ?? "").toLocaleLowerCase().includes(q) ||
          (entry.activity?.prompt?.text ?? "").toLocaleLowerCase().includes(q) ||
          previews[entry.sessionId]?.toLocaleLowerCase().includes(q),
        )
      : candidates;
  }, [attentionSessions, filter, query, previews]);
  const { waitingSessions, otherSessions, pendingDecisions, historyDecisions } = useMemo(() => {
    const waitingSessions = visibleAttentionSessions.filter((entry) => entry.category === "needs-you");
    const otherSessions = visibleAttentionSessions.filter((entry) => entry.category !== "needs-you");
    const pendingDecisions = decisions.filter((decision) => decision.state === "pending");
    const historyDecisions = decisions.filter((decision) => decision.state !== "pending");
    return { waitingSessions, otherSessions, pendingDecisions, historyDecisions };
  }, [decisions, visibleAttentionSessions]);
  // Bind the response and its retry to this navigation, even if the same
  // decision is opened again before its previous request finishes.
  useEffect(() => {
    if (!open || !pendingDeepLinkId) return;
    const present = data?.some(row => row.id === pendingDeepLinkId);
    const target: AttentionSelection = {
      kind: "approval", id: pendingDeepLinkId, explicit: true, direct: present ? undefined : "loading",
    };
    setSelection(target);
    clearDeepLinkIntent();
    if (present) return;
    const settle = (direct: AttentionSelection["direct"]) => {
      setSelection(current => current === target ? { ...target, direct } : current);
    };
    void getApproval(target.id).then(
      row => settle(row.id === target.id ? row : "missing"),
      (cause: unknown) => {
        if (cause instanceof APIError && cause.status === 404) return settle("missing");
        logActionFailure("approvals.deep_link.load", cause, { resource_id: target.id });
        settle("failed");
      },
    );
  }, [open, pendingDeepLinkId, data, clearDeepLinkIntent]);

  useEffect(() => {
    if (!embedded) return;
    if (!selectedItemId) {
      setSelection((current) => current?.explicit ? null : current);
      return;
    }
    const colon = selectedItemId.indexOf(":");
    const kind = colon > 0 ? selectedItemId.slice(0, colon) : "";
    const id = colon > 0 ? selectedItemId.slice(colon + 1) : selectedItemId;
    if (kind === "session") {
      setSelection((current) => current?.kind === "session" && current.id === id
        ? current
        : { kind: "session", id, explicit: true });
      return;
    }
    const present = data?.some((row) => row.id === id);
    setSelection((current) => {
      if (current?.kind === "approval" && current.id === id) {
        if (current.direct === "missing" && present) return { ...current, direct: undefined };
        return current;
      }
      return {
        kind: "approval",
        id,
        explicit: true,
        ...(present ? {} : data ? { direct: "missing" as const } : {}),
      };
    });
  }, [data, embedded, selectedItemId]);

  const deepLinkDecision = typeof selection?.direct === "object" ? selection.direct : undefined;
  const selected = selectedId ? data?.find(row => row.id === selectedId) ?? deepLinkDecision ?? null : null;

  const collection = useMemo(() => {
    const sessions = (entries: SessionAttentionEntry[]) => entries.map((entry): AttentionListItem => ({
      id: `session:${entry.sessionId}`,
      testId: `attention-session-row-${entry.sessionId}`,
      title: entry.name,
      project: entry.groupName,
      summary: entry.category === "needs-you"
        ? entry.activity?.prompt?.text.trim() || t(strings.sessionAttention.promptUnavailable)
        : previews[entry.sessionId],
      meta: entry.category !== "needs-you" ? attentionReason(entry, t) : undefined,
      ...(entry.category === "needs-you" ? { status: attentionReason(entry, t), statusTone: "warning" } : {}),
      value: { kind: "session", entry },
    }));
    const approvals = (rows: ApprovalDecision[]) => rows.map((decision): AttentionListItem => {
      const { title, summary, source } = decisionCopy(decision);
      const pending = decision.state === "pending";
      const showPending = filter !== "pending" || waitingSessions.length > 0 || otherSessions.length > 0;
      const state = pending
        ? decision.deadline ? t(strings.approvals.expiresIn, { when: relativeTime(decision.deadline) }) : showPending ? t(strings.approvals.filterPending) : undefined
        : decision.state === "expired"
          ? t(strings.approvals.expired, { when: relativeTime(decision.deadline) })
          : t(strings.approvals.answered, { label: decision.answerLabel || decision.answer });
      return {
        id: `approval:${decision.id}`,
        testId: `approval-row-${decision.id}`,
        title,
        summary,
        project: decisionProject(decision),
        meta: [source, state].filter(Boolean).join(" · "),
        ...(!decision.reversible && pending ? { status: t(strings.approvals.notReversible), statusTone: "warning" } : {}),
        value: { kind: "approval", decision },
      };
    });
    const rows = [
      ...sessions(waitingSessions),
      ...approvals(pendingDecisions),
      ...sessions(otherSessions),
      ...approvals(historyDecisions),
    ];
    if (selected && selection?.kind === "approval" && !rows.some((row) => row.id === `approval:${selected.id}`)) {
      const selectedRow = approvals([selected])[0];
      if (selectedRow) rows.unshift(selectedRow);
    }
    return {
      items: rows,
      groupBy: (item: AttentionListItem) => ({ key: item.project || "", label: item.project || t(strings.launcher.noGroup) }),
    };
  }, [waitingSessions, pendingDecisions, otherSessions, historyDecisions, selected, selection, previews, t, decisionProject, filter]);
  const attentionItems = collection.items;
  const selectedKey = selection ? `${selection.kind}:${selection.id}` : null;
  const selectedAttentionItem = selectedKey ? attentionItems.find((item) => item.id === selectedKey) ?? null : null;

  // A prompt may be answered or a reply read in another pane while this
  // drawer stays mounted. Release the obsolete inspector on both layouts.
  useEffect(() => {
    if (!open || !selectedSessionId || selectedAttentionItem) return;
    setSelection(null);
  }, [open, selectedSessionId, selectedAttentionItem]);

  // On desktop, default-select the first row so the detail pane is never blank.
  useEffect(() => {
    if (!open || pendingDeepLinkId || selection || approvalSignInRequired) return;
    if (isLoading && waitingSessions.length === 0) return;
    const first = attentionItems[0];
    if (!isMobile && first) {
      // A user action may have queued a selection since this render.
      setSelection(current => current ?? attentionSelection(first, false));
    }
  }, [open, isMobile, pendingDeepLinkId, selection, attentionItems, isLoading, waitingSessions.length, approvalSignInRequired]);

  useEffect(() => { setNote(""); setAnswerError(null); }, [selectedId, selectedSessionId]);
  useEffect(() => {
    if (!approvalSignInRequired || !selectedId) return;
    setConfirming(null);
    setSelection(null);
  }, [approvalSignInRequired, selectedId]);

  // One in-flight answer at a time. A ref (not just the `answering` state) is the
  // guard a fast second swipe/tap hits before React re-renders, so a double
  // gesture cannot fire two answers.
  const inFlightRef = useRef(false);

  const refreshInbox = useCallback(() => {
    void Promise.allSettled([
      refetch(),
      wantsHistory && queryClient.invalidateQueries({ queryKey: ["approvals", true] }),
    ]);
  }, [refetch, queryClient, wantsHistory]);

  const submitAnswer = useCallback(async (decision: ApprovalDecision, optionKey: string, submittedNote: string) => {
    if (inFlightRef.current) return;
    if (approvalSignInRequired) return;
    inFlightRef.current = true;
    setAnswering(true);
    setAnswerError(null);
    const reviewAgain = () => {
      setConfirming(null);
      setAnswerError({ id: decision.id, message: t(strings.approvals.choiceChanged), draft: submittedNote });
      refreshInbox();
    };
    try {
      try {
        // Direct links can be outside the paged inbox. Re-read that ask
        // under the same in-flight guard instead of trusting the old detail.
        let rows = data ?? [];
        if (decision === deepLinkDecision && !rows.some(row => row.id === decision.id)) {
          const latest = await getApproval(decision.id);
          if (latest.id === decision.id) {
            setSelection(current => current?.direct === decision ? { ...current, direct: latest } : current);
          }
          rows = [latest];
        }
        if (!currentChoice(rows, decision, optionKey)) {
          reviewAgain();
          return;
        }
        await answerApproval(decision.id, optionKey, submittedNote, decision.revision ?? 0);
      } catch (cause) {
        if (cause instanceof APIError && cause.status === 401) {
          // Session lapsed: switch the whole surface to the sign-in state rather
          // than a per-answer error with a dead retry.
          setSessionExpired(true);
          setConfirming(null);
        } else if (cause instanceof APIError && cause.code === "approval_changed") {
          reviewAgain();
        } else if (cause instanceof APIError && cause.status === 409) {
          // Someone else (or the deadline default) answered it first. Show the
          // friendly note, drop the selection, and refresh away the stale row.
          setAlreadyResolved(true);
          setConfirming(null);
          setAnsweredIds((prev) => new Set(prev).add(decision.id));
          setSelection((current) => current?.kind === "approval" && current.id === decision.id ? null : current);
          refreshInbox();
        } else {
          const failure = logActionFailure("approvals.answer", cause, { resource_id: decision.id });
          const reference = errorReference(failure);
          setAnswerError({ id: decision.id, message: reference ? `${failure.message} (${reference})` : failure.message });
        }
        return;
      }

      setConfirming(null);
      setReceipt(optionLabel(decision, optionKey));
      // Optimistic: hide this row from the actionable list immediately.
      setAnsweredIds((prev) => new Set(prev).add(decision.id));
      // A stale pending detail must not remain actionable while refetch runs.
      // Desktop selects the next available decision; mobile returns to the list.
      setSelection((current) => current?.kind === "approval" && current.id === decision.id ? null : current);
      refreshInbox();
    } finally {
      inFlightRef.current = false;
      setAnswering(false);
    }
  }, [approvalSignInRequired, data, deepLinkDecision, refreshInbox, t]);

  // An answer on an irreversible decision always confirms first; a reversible
  // one answers directly (the swipe / button is the confirmation). Guarded so a
  // second gesture while one is in flight is a no-op.
  const chooseOption = useCallback((decision: ApprovalDecision, optionKey: string) => {
    if (inFlightRef.current || answering || approvalSignInRequired) return;
    if (!isActionable(decision) || !optionKey) return;
    const submittedNote = selectedId === decision.id ? note.trim() : "";
    if (decision.reversible) {
      void submitAnswer(decision, optionKey, submittedNote);
    } else {
      setConfirming({ decision, optionKey, note: answerError?.id === decision.id ? answerError.draft ?? submittedNote : submittedNote });
    }
  }, [submitAnswer, answering, approvalSignInRequired, selectedId, note, answerError]);

  const selectAttentionItem = (item: AttentionListItem) => {
    setSelection(attentionSelection(item, true));
    onSelectItem?.(item.id);
  };
  const filterOptions = ([
    ["pending", strings.approvals.filterPending],
    ["needs-you", strings.sessionAttention.needsYou],
    ["all", strings.sessionAttention.allAttention],
    ["resolved", strings.approvals.filterResolved],
    ["expired", strings.approvals.filterExpired],
  ] as const).map(([value, label]) => ({ value, label: t(label) }));
  const collectionActions = approvalSignInRequired ? [] : [
    {
      id: "approve",
      label: t(strings.approvals.swipeApprove),
      tone: "primary" as const,
      swipe: "leading" as const,
      hidden: (item: (typeof attentionItems)[number]) => item.value.kind !== "approval" || !item.value.decision.reversible || !isActionable(item.value.decision),
      onSelect: (rows: (typeof attentionItems)[number][]) => {
        const item = rows[0];
        if (!item || item.value.kind !== "approval") return;
        const key = approveOptionKey(item.value.decision);
        if (key) chooseOption(item.value.decision, key);
        else selectAttentionItem(item);
      },
    },
    {
      id: "reject",
      label: t(strings.approvals.swipeReject),
      tone: "destructive" as const,
      swipe: "trailing" as const,
      hidden: (item: (typeof attentionItems)[number]) => item.value.kind !== "approval" || !item.value.decision.reversible || !isActionable(item.value.decision),
      onSelect: (rows: (typeof attentionItems)[number][]) => {
        const item = rows[0];
        if (!item || item.value.kind !== "approval") return;
        const others = secondaryOptions(item.value.decision);
        if (others.length === 1 && others[0]) chooseOption(item.value.decision, others[0].key);
        else selectAttentionItem(item);
      },
    },
  ];
  const errorState = approvalSignInRequired ? (
    <EmptyState
      density="compact"
      icon={<AlertTriangle aria-hidden="true" />}
      title={t(strings.approvals.sessionExpiredTitle)}
      description={t(strings.approvals.sessionExpiredBody)}
      actionLabel={t(strings.approvals.signIn)}
      onAction={() => {
        void signIn().then((signInError) => {
          if (!signInError) setSessionExpired(false);
        });
      }}
    />
  ) : error ? (
    <ErrorState
      title={t(strings.approvals.errorTitle)}
      message={unavailable ? t(strings.approvals.unavailable) : error.message}
      onRetry={canRetryList ? () => { void refetch(); } : undefined}
    />
  ) : null;
  const selectedSessionEntry = selectedAttentionItem?.value.kind === "session" ? selectedAttentionItem.value.entry : null;
  const selectedApproval = selectedAttentionItem?.value.kind === "approval" ? selectedAttentionItem.value.decision : null;
  const hasPacket = !!(selectedApproval?.hasExplainer || selectedApproval?.questionCount) && !approvalSignInRequired;
  const [packetActions, setPacketActions] = useState<HTMLSpanElement | null>(null);
  const backToQueue = () => {
    setSelection(null);
    onSelectItem?.(null);
  };
  const selectedContent = selectedSessionEntry ? (
    <SessionAttentionDetail
      entry={selectedSessionEntry}
      preview={previews[selectedSessionEntry.sessionId]}
      onOpen={() => {
        const entry = selectedSessionEntry;
        if (entry.category === "needs-you" && entry.destination === "messages") onActivateSession?.(entry.sessionId, "prompt");
        else onActivateSession?.(entry.sessionId);
        setSelection(null);
        onClose();
      }}
      t={t}
    />
  ) : selectedApproval && !approvalSignInRequired ? (
    <TextDecision
      decision={selectedApproval}
      note={note}
      onNoteChange={setNote}
      answering={answering}
      answerError={!confirming && answerError?.id === selectedApproval.id ? answerError.message : null}
      onChoose={(key) => { chooseOption(selectedApproval, key); }}
      onOpenFilePreview={onOpenFilePreview}
      t={t}
    />
  ) : selection?.direct === "loading" ? (
    <Text role="status">{t(strings.approvals.loading)}</Text>
  ) : selection?.direct === "missing" ? (
    <EmptyState density="compact" title={t(strings.approvals.missingDecision)}
      actionLabel={queueVisible ? t(strings.approvals.viewAll) : undefined} onAction={backToQueue} />
  ) : selection?.direct === "failed" ? (
    <EmptyState density="compact" title={t(strings.approvals.errorTitle)}
      actionLabel={t(strings.approvals.retry)} onAction={() => useApprovalsStore.getState().requestOpen(selection.id)} />
  ) : (
    <EmptyState density="compact" title={t(strings.approvals.selectPrompt)} />
  );

  const searchTools = (
    <Stack inset="sm">
      <SearchInput
        ref={searchRef}
        shape="pill"
        appearance="toolbar"
        aria-label={t(strings.sessionAttention.searchPlaceholder)}
        placeholder={t(strings.sessionAttention.searchPlaceholder)}
        value={query}
        onValueChange={(value) => {
          setQuery(value);
          setSelection(null);
          onSelectItem?.(null);
        }}
        actions={(
          <Select
            variant="toolbar"
            aria-label={rclStrings("data-display.filter-bar.filter-by-status", "Filter by status")}
            options={filterOptions}
            value={filter}
            onValueChange={(value) => {
              const next = filterOptions.find((option) => option.value === value);
              if (!next) return;
              setFilter(next.value);
              setSelection(null);
            }}
          />
        )}
      />
    </Stack>
  );

  const brief = (
    <Container width="compact" gutter="responsive" data-testid="approvals-detail">
      <Stack insetBlock="sm">{selectedContent}</Stack>
    </Container>
  );

  const collectionPage = (
          <CollectionPage
            gutter="none"
            mode="controlled"
            mobilePane={mobilePane}
            detailLabel={t(strings.sessionAttention.queueTitle)}
            regions={{
              header: false,
              filters: false,
              collection: (
                <>
                  <div>
                    {!isMobile && !embedded && searchTools}
                    {receipt && (
                      <Cluster gap="xs">
                        <Text as="p" textStyle="label" role="status">{t(strings.approvals.answered, { label: receipt })}</Text>
                        <Button type="button" variant="ghost" onClick={() => { setReceipt(null); }} aria-label={t(strings.approvals.cancel)}>
                          <X aria-hidden="true" />
                        </Button>
                      </Cluster>
                    )}
                    {alreadyResolved && (
                      <div role="status" data-testid="approvals-already-resolved">
                        <StatusBadge tone="warning">{t(strings.approvals.alreadyResolved)}</StatusBadge>
                        <Button type="button" variant="ghost" onClick={() => { setAlreadyResolved(false); }} aria-label={t(strings.approvals.cancel)}>
                          <X aria-hidden="true" />
                        </Button>
                      </div>
                    )}
                    {errorState && <div data-testid={approvalSignInRequired ? "approvals-session-expired" : unavailable ? "approvals-unavailable" : "approvals-error"}>{errorState}{authError && <ErrorBanner error={authError} />}</div>}
                  </div>
                  <div data-testid="approvals-list">
                    <CollectionList
                      appearance="rows"
                      {...collection}
                      fields={{ key: "id", title: "title", description: "summary", meta: "meta", status: "status", statusTone: "statusTone", testId: "testId" }}
                      currentKey={isMobile && mobilePane === "collection" ? undefined : selectedKey ?? undefined}
                      label={t(strings.sessionAttention.queueTitle)}
                      onOpen={selectAttentionItem}
                      actions={collectionActions}
                      empty={<EmptyState density="compact" icon={<ShieldCheck aria-hidden="true" />} title={t(query.trim() ? strings.sessionAttention.noMatches : strings.approvals.empty)} description={query.trim() ? undefined : t(strings.approvals.emptyBody)} />}
                      loading={isLoading && attentionItems.length === 0}
                      virtualize={attentionItems.length > 5 ? {
                        overscan: 6,
                        initialScrollTop: queueScroll.current,
                        onScrollPositionChange: top => { queueScroll.current = top; },
                      } : false}
                      height="100%"
                    />
                  </div>
                </>
              ),
              inspector: hasPacket && selectedApproval ? (
                <DecisionPacket key={selectedApproval.id + ":" + selectedApproval.revision}
                  id={selectedApproval.id} revision={selectedApproval.revision ?? 0} actions={packetActions}>
                  {brief}
                </DecisionPacket>
              ) : brief,
            }}
          />
  );

  if (embedded) {
    return (
      <>
        <div data-testid="attention-page" className="flex h-full min-h-0 flex-col overflow-hidden bg-wc-surface-base">
          <div className="flex min-h-11 shrink-0 items-center border-b border-wc-default px-4">
            <span ref={titleRef} tabIndex={-1} className="text-sm font-semibold text-wc-text-primary">
              {queueVisible ? t(strings.sessionAttention.queueTitle) : (
                <Button type="button" variant="ghost" size="sm" onClick={backToQueue}>{t(strings.approvals.viewAll)}</Button>
              )}
            </span>
          </div>
          <div className="shrink-0 border-b border-wc-default">{searchTools}</div>
          <div className="min-h-0 flex-1 overflow-hidden">{collectionPage}</div>
        </div>
      {confirming && (
        <AlertDialog
          open
          title={t(strings.approvals.confirmTitle)}
          description={t(strings.approvals.confirmIrreversible, {
            option: optionLabel(confirming.decision, confirming.optionKey),
            question: confirming.decision.question,
          })}
          destructive
          busy={answering}
          confirmLabel={t(strings.approvals.confirm)}
          cancelLabel={t(strings.approvals.cancel)}
          busyLabel={t(strings.approvals.answering)}
          onCancel={() => { if (!answering) setConfirming(null); }}
          onConfirm={() => submitAnswer(confirming.decision, confirming.optionKey, confirming.note.trim())}
          testIdPrefix="approvals-confirm"
        >
          <ApprovalNote note={confirming.note} disabled={answering} onChange={(value) => {
            setConfirming((current) => current ? { ...current, note: value } : current);
          }} t={t} />
          {answerError?.id === confirming.decision.id && (
            <Text as="p" textStyle="caption" tone="danger" role="alert">{answerError.message}</Text>
          )}
        </AlertDialog>
      )}
    </>
  );
}

  return (
    <>
      <FullPageDrawer
        open={open}
        onClose={onClose}
        initialFocusRef={isMobile ? titleRef : searchRef}
        ariaLabel={t(strings.sessionAttention.queueTitle)}
        title={<span ref={titleRef} tabIndex={-1}>{queueVisible ? t(strings.sessionAttention.queueTitle) : (
          <Button type="button" variant="ghost" size="sm" onClick={backToQueue}>{t(strings.approvals.viewAll)}</Button>
        )}</span>}
        dismissAffordance={!queueVisible ? "close" : "auto"}
        headerActions={hasPacket ? <span ref={setPacketActions} /> : undefined}
        closeLabel={t(strings.sessionAttention.closeQueue)}
        testId="approvals-drawer"
        subheader={isMobile && mobilePane === "collection" ? searchTools : undefined}
        avoidKeyboard
      >
        {collectionPage}
      </FullPageDrawer>
      {confirming && (
        <AlertDialog
          open
          title={t(strings.approvals.confirmTitle)}
          description={t(strings.approvals.confirmIrreversible, {
            option: optionLabel(confirming.decision, confirming.optionKey),
            question: confirming.decision.question,
          })}
          destructive
          busy={answering}
          confirmLabel={t(strings.approvals.confirm)}
          cancelLabel={t(strings.approvals.cancel)}
          busyLabel={t(strings.approvals.answering)}
          onCancel={() => { if (!answering) setConfirming(null); }}
          onConfirm={() => submitAnswer(confirming.decision, confirming.optionKey, confirming.note.trim())}
          testIdPrefix="approvals-confirm"
        >
          <ApprovalNote note={confirming.note} disabled={answering} onChange={(value) => {
            setConfirming((current) => current ? { ...current, note: value } : current);
          }} t={t} />
          {answerError?.id === confirming.decision.id && (
            <Text as="p" textStyle="caption" tone="danger" role="alert">{answerError.message}</Text>
          )}
        </AlertDialog>
      )}
    </>
  );
}

function optionLabel(decision: ApprovalDecision, key: string): string {
  return decision.options.find((o) => o.key === key)?.label ?? key;
}

function attentionReason(entry: SessionAttentionEntry, t: TFunction): string {
  if (entry.category === "needs-you") return t(strings.sessionAttention.needsYou);
  if (entry.category === "done") return t(strings.sessionAttention.done);
  return entry.unreadCount > 0
    ? t(strings.sessionAttention.unreadReplies, { count: entry.unreadCount })
    : t(strings.sessionAttention.manualUnread);
}

function SessionAttentionDetail({ entry, preview, onOpen, t }: {
  preview?: string;
  entry: SessionAttentionEntry;
  onOpen: () => void;
  t: TFunction;
}) {
  const prompt = entry.activity?.prompt?.text.trim();
  return (
    <Stack gap="md" align="start" data-testid="attention-session-detail">
      <Stack gap="xs">
        <Text as="p" textStyle="label" tone={entry.category === "needs-you" ? "accent" : "muted"}>
          {[attentionReason(entry, t), entry.groupName, entry.category === "needs-you" ? entry.name : null].filter(Boolean).join(" · ")}
        </Text>
        {entry.category === "needs-you" ? (
          <Text as="h3" textStyle="title" balance data-testid="attention-prompt-card">
            {prompt || t(strings.sessionAttention.promptUnavailable)}
          </Text>
        ) : (
          <Text as="h3" textStyle="title" balance>{entry.name}</Text>
        )}
      </Stack>
      {preview && (
        <Stack gap="xs">
          <Text textStyle="label" tone="muted">{t(strings.sessionAttention.firstUnread)}</Text>
          <Text as="p" textStyle="body">{preview}</Text>
        </Stack>
      )}
      {entry.category !== "unread" && entry.unreadCount > 0 && (
        <Text as="p" textStyle="body" tone="muted">{t(strings.sessionAttention.unreadReplies, { count: entry.unreadCount })}</Text>
      )}
      {entry.manuallyUnread && (entry.category !== "unread" || entry.unreadCount > 0) && (
        <Text as="p" textStyle="body" tone="muted">{t(strings.sessionAttention.manualUnread)}</Text>
      )}
      <Button type="button" onClick={onOpen}>
        {t(entry.destination === "terminal" ? strings.sessionAttention.openTerminal
          : entry.category === "needs-you" ? strings.sessionAttention.reviewPrompt : strings.sessionAttention.openMessages)}
      </Button>
      {entry.activity && (
        <details>
          <summary>{t(strings.approvals.technicalDetails)}</summary>
          <Text as="p" textStyle="caption" tone="muted">
            {t(strings.sessionAttention.sourceLabel, {
              source: entry.activity.source,
              harness: entry.activity.harness || t(strings.sessionAttention.unknown),
            })}
          </Text>
        </details>
      )}
    </Stack>
  );
}

// ── Detail ──────────────────────────────────────────────────────────────────

function TextDecision({
  decision,
  note,
  onNoteChange,
  answering,
  answerError,
  onChoose,
  onOpenFilePreview,
  t,
}: {
  decision: ApprovalDecision;
  note: string;
  onNoteChange: (v: string) => void;
  answering: boolean;
  answerError: string | null;
  onChoose: (optionKey: string) => void;
  onOpenFilePreview?: (path: string, source: PreviewSourceContext) => void;
  t: TFunction;
}) {
  const { title, summary, source } = decisionCopy(decision);
  const rec = recommendedOption(decision);
  const others = secondaryOptions(decision);
  const actionable = isActionable(decision);
  const expired = decision.state === "expired";
  const resolved = decision.state === "answered";

  return (
    <Stack gap="sm" data-testid="approval-detail-content">
      <Stack gap="xs">
        {source && <Text textStyle="caption" tone="muted">{source}</Text>}
        <Text as="div" role="heading" aria-level={3} textStyle="heading" data-testid={summary ? undefined : "approval-question"}>
          <ApprovalLinkedText content={title} />
        </Text>
        {summary && (
          <Text as="div" data-testid="approval-question"><ApprovalLinkedText content={summary} /></Text>
        )}
        {decision.bigPicture && ![title.trim(), decision.question.trim()].includes(decision.bigPicture.trim()) && (
          <Text as="div" tone="muted" aria-label={t(strings.approvals.bigPicture)}>
            <ApprovalLinkedText content={decision.bigPicture} />
          </Text>
        )}
      </Stack>

      <Cluster gap="sm">
        <Text textStyle="caption" tone="muted">
          {t(decision.reversible ? strings.approvals.reversible : strings.approvals.notReversible)}
        </Text>
        {decision.deadline && !resolved && (
          <Text textStyle="caption" tone={expired ? "danger" : "muted"}>
            {expired ? t(strings.approvals.expired, { when: relativeTime(decision.deadline) }) : t(strings.approvals.expiresIn, { when: relativeTime(decision.deadline) })}
          </Text>
        )}
        {actionable && decision.defaultAnswer && decision.reversible && (
          <Text textStyle="caption" tone="muted">
            {t(strings.approvals.autoApplies, { when: relativeTime(decision.deadline) })} · {optionLabel(decision, decision.defaultAnswer)}
          </Text>
        )}
      </Cluster>
      <ApprovalContextPanel decision={decision} contextUrl={decision.contextUrl} onOpenFilePreview={onOpenFilePreview} />
      <Separator />

      {resolved ? (
        <Card variant="inset" data-testid="approvals-resolved-note">
          <CardHeader><CardTitle>{t(strings.approvals.answered, { label: decision.answerLabel || decision.answer })}</CardTitle></CardHeader>
          <CardContent>
            <Stack gap="xs">
              {(decision.answeredBy || decision.answeredAt) && (
                <Text as="p" textStyle="body" tone="muted">{t(strings.approvals.answeredBy, { who: decision.answeredBy || "you", when: relativeTime(decision.answeredAt) })}</Text>
              )}
              {decision.note && <ApprovalLinkedText content={decision.note} />}
            </Stack>
          </CardContent>
        </Card>
      ) : expired ? (
        <Card variant="pastel" tone="peach" data-testid="approvals-expired-note">
          <CardContent><Text as="p" textStyle="body">{t(strings.approvals.notActionable)}</Text></CardContent>
        </Card>
      ) : (
        <Stack gap="sm" data-testid="approvals-answer-block">
          <Text as="h4" textStyle="heading">{t(strings.approvals.yourDecision)}</Text>
          {rec && (
            <Text as="div" textStyle="body" tone="muted">
              {decision.recommendationReason
                ? <ApprovalLinkedText content={t(strings.approvals.recommendedReason, { reason: decision.recommendationReason })} />
                : t(strings.approvals.recommends, { label: rec.label })}
            </Text>
          )}
          <Cluster gap="xs">
            {rec && (
              <Button variant="primary" size="lg" shape="square" pending={answering} disabled={!actionable} data-testid="approvals-answer-recommended" onClick={() => { onChoose(rec.key); }}>
                {rec.label}
              </Button>
            )}
            {others.map((opt) => (
              <Button
                key={opt.key}
                variant="secondary"
                size="lg"
                shape="square"
                disabled={!actionable || answering}
                data-testid={`approvals-answer-${opt.key}`}
                onClick={() => { onChoose(opt.key); }}
              >
                {opt.label}
              </Button>
            ))}
          </Cluster>
          {decision.reversible && <ApprovalNote note={note} onChange={onNoteChange} disabled={!actionable} t={t} />}
          {answerError && <Text as="p" textStyle="caption" tone="danger" role="alert">{answerError}</Text>}
        </Stack>
      )}
    </Stack>
  );
}

function ApprovalNote({ note, onChange, disabled, t }: {
  note: string;
  onChange: (value: string) => void;
  disabled: boolean;
  t: TFunction;
}) {
  return (
    <label>
      <Text as="span" textStyle="label">{t(strings.approvals.noteLabel)}</Text>
      <Textarea
        data-testid="approvals-note"
        value={note}
        onChange={(event) => { onChange(event.target.value); }}
        disabled={disabled}
        rows={2}
        placeholder={t(strings.approvals.notePlaceholder)}
      />
    </label>
  );
}
