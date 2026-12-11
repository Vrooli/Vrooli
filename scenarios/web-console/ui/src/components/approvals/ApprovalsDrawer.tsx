import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { useShallow } from "zustand/react/shallow";
import { useTranslation } from "react-i18next";
import type { TFunction } from "i18next";
import { Check, X, AlertTriangle, ShieldCheck } from "lucide-react";
import { CollectionPage } from "@vrooli/react-component-library/CollectionPage/1";
import { CollectionList } from "@vrooli/react-component-library/CollectionList/1";
import { FilterBar } from "@vrooli/react-component-library/FilterBar/1";
import { Cluster } from "@vrooli/react-component-library/Cluster/1";
import { StatusBadge } from "@vrooli/react-component-library/StatusBadge/1";
import { Stack } from "@vrooli/react-component-library/Stack/1";
import { Text } from "@vrooli/react-component-library/Text/1";
import { Card, CardContent, CardHeader, CardTitle } from "@vrooli/react-component-library/Card/1";
import { Textarea } from "@vrooli/react-component-library/Textarea/1";
import { FullPageDrawer } from "@vrooli/react-component-library/FullPageDrawer/1";
import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";
import { EmptyState } from "@vrooli/react-component-library/EmptyState/1";
import { ErrorState } from "@vrooli/react-component-library/ErrorState/1";
import { Button } from "@vrooli/react-component-library/Button/2.2.17";
import { strings } from "../../consts/strings";
import { APIError, errorReference, logActionFailure, publishActionFailureNotice } from "../../lib/errors";
import { useMediaQuery } from "@vrooli/react-component-library/useMediaQuery/1";
import { useApprovals } from "../../hooks/useApprovals";
import { useApprovalsStore } from "../../stores/useApprovalsStore";
import { useWorkspaceStore } from "../../stores/useWorkspaceStore";
import { getSessionUnreadCount, useConversationStore } from "../../stores/useConversationStore";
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
  isActionable,
  recommendedOption,
  relativeTime,
  secondaryOptions,
  sortDecisions,
  sourceLabel,
} from "./approvalsFormat";
import { buildSessionAttentionQueue, type SessionAttentionEntry } from "./attentionQueue";

type FilterMode = "pending" | "all" | "resolved" | "expired";
type AttentionSelection = { kind: "approval" | "session"; id: string };
type AttentionItem =
  | { kind: "approval"; decision: ApprovalDecision }
  | { kind: "session"; entry: SessionAttentionEntry };
interface AttentionListItem {
  id: string;
  testId: string;
  title: string;
  summary?: string;
  meta?: string;
  status: string;
  statusTone: "neutral" | "primary" | "warning" | "danger";
  value: AttentionItem;
}

interface ApprovalsDrawerProps {
  open: boolean;
  onClose: () => void;
  onActivateSession?: (sessionId: string, intent?: "prompt") => void;
}

/**
 * One priority-ordered attention collection. RCL owns the responsive page,
 * collection rows, row actions, filters, and mobile collection/detail flow;
 * this component owns only attention data and approval/session actions.
 */
export default function ApprovalsDrawer({ open, onClose, onActivateSession }: ApprovalsDrawerProps) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const isMobile = useMediaQuery("(max-width: 55.999rem)");

  const [filter, setFilter] = useState<FilterMode>("pending");
  const [query, setQuery] = useState("");
  const [selection, setSelection] = useState<AttentionSelection | null>(null);
  const [mobilePane, setMobilePane] = useState<"collection" | "inspector">("collection");
  const selectedId = selection?.kind === "approval" ? selection.id : null;
  const selectedSessionId = selection?.kind === "session" ? selection.id : null;
  const [note, setNote] = useState("");
  const [confirming, setConfirming] = useState<{ decision: ApprovalDecision; optionKey: string; note: string } | null>(null);
  const [answering, setAnswering] = useState(false);
  const [answerError, setAnswerError] = useState<{ id: string; message: string } | null>(null);
  // Typed terminal states that replace the generic error banner with a tailored
  // action: session expired (sign in), or already resolved by someone else.
  const [sessionExpired, setSessionExpired] = useState(false);
  const [alreadyResolved, setAlreadyResolved] = useState(false);
  // A deep-linked decision that is NOT in the current list (resolved / outside
  // the filter): fetched directly and held here so the detail actually renders.
  const [deepLinkDecision, setDeepLinkDecision] = useState<ApprovalDecision | null>(null);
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
  const attentionSessions = useMemo(() => {
    const groupNames = Object.fromEntries(groups.map((group) => [group.id, group.name]));
    return buildSessionAttentionQueue(panes, activities, unreadCounts, groupNames);
  }, [activities, groups, panes, unreadCounts]);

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

  const decisions = useMemo(() => {
    const rows = data ?? [];
    const filtered = rows.filter((d) => {
      // Optimistically drop rows answered this session from the pending/all view
      // so an answered row never flashes as still-actionable before the refetch.
      if (answeredIds.has(d.id) && (filter === "pending" || filter === "all")) return false;
      if (filter === "pending") return d.state === "pending";
      if (filter === "resolved") return d.state === "answered";
      if (filter === "expired") return d.state === "expired";
      return true; // all
    });
    const q = query.trim().toLowerCase();
    const searched = q
      ? filtered.filter(
          (d) =>
            d.question.toLowerCase().includes(q) ||
            sourceLabel(d.source).toLowerCase().includes(q) ||
            d.kind.toLowerCase().includes(q),
        )
      : filtered;
    return sortDecisions(searched);
  }, [data, filter, query, answeredIds]);
  const visibleAttentionSessions = useMemo(() => {
    if (filter !== "pending" && filter !== "all") return [];
    const q = query.trim().toLocaleLowerCase();
    return q
      ? attentionSessions.filter((entry) =>
          entry.name.toLocaleLowerCase().includes(q) ||
          (entry.groupName ?? "").toLocaleLowerCase().includes(q) ||
          (entry.activity?.prompt?.text ?? "").toLocaleLowerCase().includes(q),
        )
      : attentionSessions;
  }, [attentionSessions, filter, query]);
  const { waitingSessions, otherSessions, pendingDecisions, historyDecisions } = useMemo(() => {
    const waitingSessions = visibleAttentionSessions.filter((entry) => entry.category === "needs-you");
    const otherSessions = visibleAttentionSessions.filter((entry) => entry.category !== "needs-you");
    const pendingDecisions = decisions.filter((decision) => decision.state === "pending");
    const historyDecisions = decisions.filter((decision) => decision.state !== "pending");
    return { waitingSessions, otherSessions, pendingDecisions, historyDecisions };
  }, [decisions, visibleAttentionSessions]);
  // Resolve a deep link once rows are present: select it (fetching it directly
  // if it's not in the current list), open the drawer, then clear the intent so
  // a later navigation doesn't reopen it. Same deferred-intent discipline the
  // workspace uses for a reopened session.
  useEffect(() => {
    if (!open || !pendingDeepLinkId) return;
    const targetId = pendingDeepLinkId;
    setSelection({ kind: "approval", id: targetId });
    setMobilePane("inspector");
    const present = (data ?? []).some((d) => d.id === targetId);
    if (!present) {
      // Pull the one decision directly (it may be resolved / outside the filter)
      // and HOLD it so the detail actually renders — the prior version threw the
      // fetched decision away, leaving a blank detail on a deep link.
      void getApproval(targetId)
        .then((decision) => { setDeepLinkDecision(decision); })
        .catch((cause: unknown) => {
          if (cause instanceof APIError && cause.status === 404) return;
          publishActionFailureNotice(
            "approvals.deep_link.load",
            cause,
            { resource_id: targetId },
            async () => { setDeepLinkDecision(await getApproval(targetId)); },
          );
        });
    }
    clearDeepLinkIntent();
  }, [open, pendingDeepLinkId, data, clearDeepLinkIntent]);

  const selected = useMemo(() => {
    if (!selectedId) return null;
    const fromList = (data ?? []).find((d) => d.id === selectedId);
    if (fromList) return fromList;
    // Fall back to a directly-fetched deep-link decision not in the list.
    if (deepLinkDecision && deepLinkDecision.id === selectedId) return deepLinkDecision;
    return null;
  }, [data, selectedId, deepLinkDecision]);

  const attentionItems = useMemo<AttentionListItem[]>(() => {
    const sessions = (entries: SessionAttentionEntry[]) => entries.map((entry) => ({
      id: `session:${entry.sessionId}`,
      title: entry.name,
      summary: entry.category === "needs-you"
        ? entry.activity?.prompt?.text.trim() || t(strings.sessionAttention.promptUnavailable)
        : entry.groupName || attentionReason(entry, t),
      meta: entry.groupName && entry.category === "needs-you" ? entry.groupName : attentionReason(entry, t),
      value: { kind: "session" as const, entry },
    }));
    const approvals = (rows: ApprovalDecision[]) => rows.map((decision) => ({
      id: `approval:${decision.id}`,
      title: decision.question,
      summary: [sourceLabel(decision.source), decision.kind].filter(Boolean).join(" · "),
      meta: decision.state === "pending"
        ? [recommendedOption(decision)?.label, decision.deadline ? t(strings.approvals.expiresIn, { when: relativeTime(decision.deadline) }) : ""].filter(Boolean).join(" · ")
        : decision.state === "expired"
          ? t(strings.approvals.expired, { when: relativeTime(decision.deadline) })
          : t(strings.approvals.answered, { label: decision.answerLabel || decision.answer }),
      value: { kind: "approval" as const, decision },
    }));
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
    return rows;
  }, [waitingSessions, pendingDecisions, otherSessions, historyDecisions, selected, selection, t]);
  const selectedKey = selection ? `${selection.kind}:${selection.id}` : null;
  const selectedAttentionItem = selectedKey ? attentionItems.find((item) => item.id === selectedKey) ?? null : null;

  // On desktop, default-select the first row so the detail pane is never blank.
  useEffect(() => {
    if (!open || pendingDeepLinkId || selection) return;
    if (isLoading && waitingSessions.length === 0) return;
    if (!isMobile && attentionItems[0]) {
      setSelection(attentionItems[0].value.kind === "approval"
        ? { kind: "approval", id: attentionItems[0].value.decision.id }
        : { kind: "session", id: attentionItems[0].value.entry.sessionId });
    }
  }, [open, isMobile, pendingDeepLinkId, selection, attentionItems, isLoading, waitingSessions.length]);

  useEffect(() => { setNote(""); setAnswerError(null); }, [selectedId, selectedSessionId]);

  // One in-flight answer at a time. A ref (not just the `answering` state) is the
  // guard a fast second swipe/tap hits before React re-renders, so a double
  // gesture cannot fire two answers.
  const inFlightRef = useRef(false);

  const refreshInbox = useCallback(() => {
    void Promise.allSettled([
      refetch(),
      queryClient.invalidateQueries({ queryKey: ["approvals-badge"] }),
    ]);
  }, [refetch, queryClient]);

  const submitAnswer = useCallback(async (decision: ApprovalDecision, optionKey: string, submittedNote: string) => {
    if (inFlightRef.current) return;
    inFlightRef.current = true;
    setAnswering(true);
    setAnswerError(null);
    try {
      try {
        await answerApproval(decision.id, optionKey, submittedNote);
      } catch (cause) {
        if (cause instanceof APIError && cause.status === 401) {
          // Session lapsed: switch the whole surface to the sign-in state rather
          // than a per-answer error with a dead retry.
          setSessionExpired(true);
          setConfirming(null);
        } else if (cause instanceof APIError && cause.status === 409) {
          // Someone else (or the deadline default) answered it first. Show the
          // friendly note, drop the selection, and refresh away the stale row.
          setAlreadyResolved(true);
          setConfirming(null);
          setAnsweredIds((prev) => new Set(prev).add(decision.id));
          setSelection((current) => current?.kind === "approval" && current.id === decision.id ? null : current);
          setMobilePane("collection");
          refreshInbox();
        } else {
          const failure = logActionFailure("approvals.answer", cause, { resource_id: decision.id });
          const reference = errorReference(failure);
          setAnswerError({ id: decision.id, message: reference ? `${failure.message} (${reference})` : failure.message });
        }
        return;
      }

      setConfirming(null);
      // Optimistic: hide this row from the actionable list immediately.
      setAnsweredIds((prev) => new Set(prev).add(decision.id));
      // A stale pending detail must not remain actionable while refetch runs.
      // Desktop selects the next available decision; mobile returns to the list.
      setSelection((current) => current?.kind === "approval" && current.id === decision.id ? null : current);
      setMobilePane("collection");
      refreshInbox();
    } finally {
      inFlightRef.current = false;
      setAnswering(false);
    }
  }, [refreshInbox]);

  // An answer on an irreversible decision always confirms first; a reversible
  // one answers directly (the swipe / button is the confirmation). Guarded so a
  // second gesture while one is in flight is a no-op.
  const chooseOption = useCallback((decision: ApprovalDecision, optionKey: string) => {
    if (inFlightRef.current || answering) return;
    if (!isActionable(decision) || !optionKey) return;
    const submittedNote = selectedId === decision.id ? note.trim() : "";
    if (decision.reversible) {
      void submitAnswer(decision, optionKey, submittedNote);
    } else {
      setConfirming({ decision, optionKey, note: submittedNote });
    }
  }, [submitAnswer, answering, selectedId, note]);

  const selectAttentionItem = (item: AttentionListItem) => {
    setSelection(item.value.kind === "approval"
      ? { kind: "approval", id: item.value.decision.id }
      : { kind: "session", id: item.value.entry.sessionId });
    setMobilePane("inspector");
  };
  const filterOptions = ([
    ["pending", strings.sessionAttention.needsYou],
    ["all", strings.sessionAttention.allAttention],
    ["resolved", strings.approvals.filterResolved],
    ["expired", strings.approvals.filterExpired],
  ] as const).map(([id, label]) => ({ id, label: t(label) }));
  const collectionActions = [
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
  const errorState = sessionExpired || listSessionExpired ? (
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
  const selectedContent = selectedSessionEntry ? (
    <SessionAttentionDetail
      entry={selectedSessionEntry}
      onOpen={() => {
        const entry = selectedSessionEntry;
        if (entry.category === "needs-you" && entry.destination === "messages") onActivateSession?.(entry.sessionId, "prompt");
        else onActivateSession?.(entry.sessionId);
        setSelection(null);
        setMobilePane("collection");
        onClose();
      }}
      t={t}
    />
  ) : selectedApproval ? (
    <ApprovalDetail
      decision={selectedApproval}
      note={note}
      onNoteChange={setNote}
      answering={answering}
      answerError={answerError?.id === selectedApproval.id ? answerError.message : null}
      onChoose={(key) => { chooseOption(selectedApproval, key); }}
      t={t}
    />
  ) : (
    <EmptyState density="compact" title={t(strings.approvals.selectPrompt)} />
  );

  return (
    <>
      <FullPageDrawer
        open={open}
        onClose={onClose}
        title={t(strings.sessionAttention.queueTitle)}
        closeLabel={t(strings.sessionAttention.closeQueue)}
        testId="approvals-drawer"
        avoidKeyboard
      >
        <CollectionPage
          gutter="none"
          filterPlacement="collection"
          mode="controlled"
          mobilePane={mobilePane}
          onMobilePaneChange={(pane) => {
            setMobilePane(pane);
            if (pane === "collection") setSelection(null);
          }}
          backLabel={t(strings.approvals.viewAll)}
          detailLabel={t(strings.sessionAttention.queueTitle)}
          detailTitle={selectedApproval ? undefined : selectedAttentionItem?.title ?? t(strings.approvals.selectPrompt)}
          regions={{
            header: false,
            filters: (
              <FilterBar
                query={query}
                onQueryChange={setQuery}
                queryLabel={t(strings.sessionAttention.searchPlaceholder)}
                queryPlaceholder={t(strings.sessionAttention.searchPlaceholder)}
                options={filterOptions}
                activeFilterIds={[filter]}
                onActiveFilterIdsChange={(ids) => {
                  setFilter((ids.at(-1) ?? "pending") as FilterMode);
                  setSelection(null);
                  setMobilePane("collection");
                }}
                density="compact"
                applyMode="immediate"
              />
            ),
            collection: (
              <>
                {alreadyResolved && (
                  <div role="status" data-testid="approvals-already-resolved">
                    <StatusBadge tone="warning">{t(strings.approvals.alreadyResolved)}</StatusBadge>
                    <Button type="button" variant="ghost" onClick={() => { setAlreadyResolved(false); }} aria-label={t(strings.approvals.cancel)}>
                      <X aria-hidden="true" />
                    </Button>
                  </div>
                )}
                {errorState && <div data-testid={sessionExpired || listSessionExpired ? "approvals-session-expired" : unavailable ? "approvals-unavailable" : "approvals-error"}>{errorState}{authError && <ErrorBanner error={authError} />}</div>}
                <div data-testid="approvals-list">
                <CollectionList
                  items={attentionItems}
                  getKey={(item) => item.id}
                  fields={{ key: "id", title: "title", description: "summary", meta: "meta", status: "status", statusTone: "statusTone", testId: "testId" }}
                  currentKey={selectedKey ?? undefined}
                  label={t(strings.sessionAttention.queueTitle)}
                  onOpen={selectAttentionItem}
                  actions={collectionActions}
                  empty={<EmptyState density="compact" icon={<ShieldCheck aria-hidden="true" />} title={t(strings.approvals.empty)} description={t(strings.approvals.emptyBody)} />}
                  loading={isLoading && attentionItems.length === 0}
                  error={attentionItems.length === 0 && error && !errorState ? { message: error.message, onRetry: canRetryList ? () => { void refetch(); } : undefined } : undefined}
                  virtualize={{ overscan: 6 }}
                  height="min(62vh, 38rem)"
                />
                </div>
              </>
            ),
            inspector: <div data-testid="approvals-detail">{selectedContent}</div>,
          }}
        />
      </FullPageDrawer>

      {confirming && (
        <AlertDialog
          open
          title={t(strings.approvals.confirmTitle)}
          description={
            confirming.decision.reversible
              ? t(strings.approvals.confirmBody, {
                  option: optionLabel(confirming.decision, confirming.optionKey),
                  question: confirming.decision.question,
                })
              : t(strings.approvals.confirmIrreversible, {
                  option: optionLabel(confirming.decision, confirming.optionKey),
                  question: confirming.decision.question,
                })
          }
          destructive={!confirming.decision.reversible}
          busy={answering}
          confirmLabel={t(strings.approvals.confirm)}
          cancelLabel={t(strings.approvals.cancel)}
          busyLabel={t(strings.approvals.answering)}
          onCancel={() => { if (!answering) setConfirming(null); }}
          onConfirm={() => void submitAnswer(confirming.decision, confirming.optionKey, confirming.note)}
          testIdPrefix="approvals-confirm"
        />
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

function SessionAttentionDetail({ entry, onOpen, t }: {
  entry: SessionAttentionEntry;
  onOpen: () => void;
  t: TFunction;
}) {
  const prompt = entry.activity?.prompt?.text.trim();
  return (
    <Stack gap="md" data-testid="attention-session-detail">
      <StatusBadge tone={entry.category === "needs-you" ? "warning" : entry.category === "unread" ? "primary" : "neutral"}>
        {attentionReason(entry, t)}
      </StatusBadge>
      {entry.groupName && <Text as="p" textStyle="body" tone="muted">{entry.groupName}</Text>}
      {entry.category === "needs-you" && (
        <Card variant="inset" data-testid="attention-prompt-card">
          <CardHeader><CardTitle>{t(strings.sessionAttention.promptLabel)}</CardTitle></CardHeader>
          <CardContent>
            <Text as="p" textStyle="body" balance>{prompt || t(strings.sessionAttention.promptUnavailable)}</Text>
          </CardContent>
        </Card>
      )}
      {entry.category !== "unread" && entry.unreadCount > 0 && (
        <Text as="p" textStyle="body" tone="muted">{t(strings.sessionAttention.unreadReplies, { count: entry.unreadCount })}</Text>
      )}
      {entry.manuallyUnread && (entry.category !== "unread" || entry.unreadCount > 0) && (
        <Text as="p" textStyle="body" tone="muted">{t(strings.sessionAttention.manualUnread)}</Text>
      )}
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
      <Button type="button" onClick={onOpen}>
        {t(entry.destination === "terminal" ? strings.sessionAttention.openTerminal
          : entry.category === "needs-you" ? strings.sessionAttention.reviewPrompt : strings.sessionAttention.openMessages)}
      </Button>
    </Stack>
  );
}

// ── Detail ──────────────────────────────────────────────────────────────────

function ApprovalDetail({
  decision,
  note,
  onNoteChange,
  answering,
  answerError,
  onChoose,
  t,
}: {
  decision: ApprovalDecision;
  note: string;
  onNoteChange: (v: string) => void;
  answering: boolean;
  answerError: string | null;
  onChoose: (optionKey: string) => void;
  t: TFunction;
}) {
  const rec = recommendedOption(decision);
  const others = secondaryOptions(decision);
  const actionable = isActionable(decision);
  const expired = decision.state === "expired";
  const resolved = decision.state === "answered";

  return (
    <Stack gap="md" data-testid="approval-detail-content">
      <Cluster gap="xs">
        <StatusBadge tone="info">{sourceLabel(decision.source)}{decision.kind ? ` · ${decision.kind}` : ""}</StatusBadge>
        <StatusBadge tone={decision.reversible ? "success" : "danger"}>
          {decision.reversible ? t(strings.approvals.reversible) : t(strings.approvals.notReversible)}
        </StatusBadge>
        {decision.deadline && !resolved && (
          <StatusBadge tone={expired ? "danger" : "warning"}>
            {expired ? t(strings.approvals.expired, { when: relativeTime(decision.deadline) }) : t(strings.approvals.expiresIn, { when: relativeTime(decision.deadline) })}
          </StatusBadge>
        )}
      </Cluster>

      <Card variant="inset" data-testid="approval-question">
        <CardContent>
          <Text as="div" textStyle="heading" balance>
            <ApprovalLinkedText content={decision.question} />
          </Text>
        </CardContent>
      </Card>
      <ApprovalContextPanel decision={decision} contextUrl={decision.contextUrl} />

      {resolved ? (
        <Card variant="inset" data-testid="approvals-resolved-note">
          <CardHeader><CardTitle>{t(strings.approvals.answered, { label: decision.answerLabel || decision.answer })}</CardTitle></CardHeader>
          <CardContent>
            <Stack gap="xs">
              {(decision.answeredBy || decision.answeredAt) && (
                <Text as="p" textStyle="body" tone="muted">{t(strings.approvals.answeredBy, { who: decision.answeredBy || "you", when: relativeTime(decision.answeredAt) })}</Text>
              )}
              {decision.note && <Text as="p" textStyle="body">“<ApprovalLinkedText content={decision.note} />”</Text>}
            </Stack>
          </CardContent>
        </Card>
      ) : expired ? (
        <Card variant="pastel" tone="peach" data-testid="approvals-expired-note">
          <CardContent><Text as="p" textStyle="body">{t(strings.approvals.notActionable)}</Text></CardContent>
        </Card>
      ) : (
        <Stack gap="sm" data-testid="approvals-answer-block">
          <Text as="h2" textStyle="heading">{t(strings.approvals.yourDecision)}</Text>
          {rec && (
            <Text as="p" textStyle="body" tone="muted">
              {decision.recommendationReason
                ? <ApprovalLinkedText content={t(strings.approvals.recommendedReason, { reason: decision.recommendationReason })} />
                : t(strings.approvals.recommends, { label: rec.label })}
            </Text>
          )}
          <Cluster gap="xs">
            {rec && (
              <Button variant="primary" size="lg" shape="square" pending={answering} disabled={!actionable} data-testid="approvals-answer-recommended" onClick={() => { onChoose(rec.key); }}>
                <Check aria-hidden="true" /> {rec.label}
              </Button>
            )}
            {others.map((opt) => (
              <Button
                key={opt.key}
                variant={isRejectLike(opt.key, opt.label) ? "danger" : "secondary"}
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
          <label>
            <Text as="span" textStyle="label">{t(strings.approvals.noteLabel)}</Text>
            <Textarea
              data-testid="approvals-note"
              value={note}
              onChange={(e) => { onNoteChange(e.target.value); }}
              disabled={!actionable}
              rows={3}
              placeholder={t(strings.approvals.notePlaceholder)}
            />
          </label>
          {decision.defaultAnswer && decision.reversible && (
            <Text as="p" textStyle="caption" tone="muted">
              {t(strings.approvals.autoApplies, { when: relativeTime(decision.deadline) })} · {optionLabel(decision, decision.defaultAnswer)}
            </Text>
          )}
          {answerError && <Text as="p" textStyle="caption" tone="danger" role="alert">{answerError}</Text>}
        </Stack>
      )}
    </Stack>
  );
}

/** Heuristic: an option reads as a reject/deny/stop so it takes the danger variant. */
function isRejectLike(key: string, label: string): boolean {
  return /reject|deny|decline|stop|cancel|no\b/i.test(`${key} ${label}`);
}
