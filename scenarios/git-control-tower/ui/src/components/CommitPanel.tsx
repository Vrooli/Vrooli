import { StagedSafetyNotice } from "./PushSafetyIndicators";
import { QueuedGroupList } from "./QueuedGroupList";
import { useState, useEffect, useLayoutEffect, useId, useRef, type ReactNode } from "react";
import {
  GitCommit,
  Loader2,
  AlertCircle,
  ChevronDown,
  ChevronRight,
  Upload,
  History,
  Copy,
  Check
} from "lucide-react";
import { Card, CardTitle, CardContent } from "@vrooli/react-component-library/Card/1";
import { Button } from "@vrooli/react-component-library/Button/2";
import type { AuthorityStatus, CommitCheckRun, PrecommitRunResult, RepoHistoryEntry } from "../lib/api";
import { XCircle } from "lucide-react";
import { AuthenticatorSignIn } from "./AuthenticatorSignIn";
import { CommitMessageComposer } from "../features/commit-message/CommitMessageComposer";
import { mergeSuggestionTrailers, parseMessage, serializeMessage } from "../features/commit-message/message";
import { staleSelectionRecovery, type QueueCommitBlockReason, type QueuedStageSelection } from "../features/commit-message/stageQueue";
import { StagedMessageMode, type StagedMessageSuggestion } from "../features/commit-message/api";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { WorkspacePaneHeader, WorkspacePaneCollapseButton } from "./WorkspacePaneHeader";

export interface CommitPanelPrecommitNotice {
  // Persistent failure state from identity-bound final admission.
  failedResult?: PrecommitRunResult | null;
  onDismissFailure?: () => void;
  onCommitAnyway?: () => void;
  onDisable?: () => void;
  isCommittingAnyway?: boolean;
  isDisablingChecks?: boolean;
}

interface CommitPanelProps {
  repoId?: string | null;
  statusVersion?: number;
  stagedCount: number;
  commitMessage: string;
  onCommitMessageChange: (value: string) => void;
  onCommit: (
    message: string,
    options: { conventional: boolean; amend: boolean; skipHooks: boolean; authorName?: string; authorEmail?: string }
  ) => void;
  isCommitting: boolean;
  isUpdatingIndex?: boolean;
  stagedPaths?: readonly string[];
  worktreeChangedPaths?: readonly string[];
  /** Narrows the index back to a commit suggestion's staged selection. */
  onUnstagePaths?: (paths: string[]) => Promise<void>;
  onQueueStagedExtras?: (paths: string[], activeCommitHeadPaths?: string[]) => Promise<boolean>;
  commitProgressLabel?: string;
  commitReviewFooter?: ReactNode;
  commitError?: string;
  /** Identity of the staged candidate; changes only when staging changes. */
  candidateVersion?: string;
  queueCommitBlockReason?: string;
  /** The selection that blocks the commit, when the queue can name it. */
  queueCommitBlocker?: { reason: QueueCommitBlockReason; selection: QueuedStageSelection };
  queueRecoveryPendingId?: string | null;
  // Reuse a passed pre-commit after a post-pass failure (e.g. index lock) — commit
  // again with --no-verify instead of re-streaming the ~1-minute pre-commit.
  onRetryWithoutPrecommit?: () => void;
  canRetryWithoutPrecommit?: boolean;
  defaultAuthorName?: string;
  defaultAuthorEmail?: string;
  canAmend?: boolean;
  amendDisabledReason?: string;
  collapsed?: boolean;
  onToggleCollapse?: () => void;
  fillHeight?: boolean;
  // Push functionality
  onPush?: () => void;
  isPushing?: boolean;
  /** Phase and elapsed time while a push is running, e.g. "Pushing 1m 12s". */
  pushProgressLabel?: string;
  canPush?: boolean;
  aheadCount?: number;
  pushTarget?: string;
  sourceBranch?: string;
  // History mode - disables the panel
  isHistoryMode?: boolean;
  historyCommit?: Pick<RepoHistoryEntry, "hash" | "subject" | "checks"> | null;
  // Identity-bound failure notice with retry and explicit override actions.
  precommitNotice?: CommitPanelPrecommitNotice;
  authorityStatus?: AuthorityStatus;
  onAuthoritySignedIn?: () => void;
  queuedStageSelections?: QueuedStageSelection[];
  /** Shared with the authorization dialog so the remembered skip choice stays one value. */
  skipPrecommit?: boolean;
  onSkipPrecommitChange?: (skip: boolean) => void;
  onRemoveQueuedStageSelection?: (id: string) => void;
  onResolveQueuedCommit?: (id: string, committed: boolean) => void;
  onStageQueuedSelection?: () => void;
  onRetryQueuedSuggestion?: (selection: QueuedStageSelection) => void;
  onRefreshQueuedSuggestion?: (selection: QueuedStageSelection) => void;
  onStartQueuedSuggestion?: (selection: QueuedStageSelection, mode: StagedMessageMode) => void;
  onStartAllQueuedSuggestions?: (mode: StagedMessageMode) => void;
  /** Queue entries whose agent start is in flight. */
  startingQueuedSuggestionIds?: string[];
  onStageQueuedSelectionNow?: (selection: QueuedStageSelection) => void;
  onFinishQueuedUnstage?: (selection: QueuedStageSelection) => void;
}

function CommitErrorDisplay({ error }: { error: string }) {
  const [copied, setCopied] = useState(false);
  const alertRef = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    alertRef.current?.focus({ preventScroll: true });
    alertRef.current?.scrollIntoView?.({ block: "nearest" });
  }, [error]);
  const normalized = error.toLowerCase();
  const reason = normalized.includes("expired")
    ? "Expired approval — review the exact change again."
    : normalized.includes("replay") || normalized.includes("already been consumed")
      ? "Replayed approval — review the exact change again."
      : normalized.includes("changed") || normalized.includes("stale")
        ? "The reviewed repository state is stale — review the exact change again."
        : undefined;
  const handleCopy = () => {
    void navigator.clipboard.writeText(error).then(() => {
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    });
  };
  return (
    <div
      ref={alertRef}
      role="alert"
      tabIndex={-1}
      className="flex items-start gap-2 px-3 py-2 bg-red-950/30 border border-red-800/50 rounded-md text-xs text-app-danger"
      data-testid="commit-error"
    >
      <AlertCircle className="h-3.5 w-3.5 mt-0.5 flex-shrink-0" />
      <span className="break-words flex-1 max-h-32 overflow-y-auto">
        {reason && <span className="block font-medium mb-1" data-testid="commit-error-reason">{reason}</span>}
        {error}
      </span>
      <button type="button" onClick={handleCopy} className="hover:text-red-300 shrink-0" aria-label="Copy error" title="Copy error">
        {copied ? <Check className="h-3.5 w-3.5" /> : <Copy className="h-3.5 w-3.5" />}
      </button>
    </div>
  );
}

function checkTone(status: CommitCheckRun["status"]) {
  switch (status) {
    case "passed":
      return "border-emerald-800/60 bg-emerald-950/30 text-emerald-200";
    case "failed":
      return "border-red-800/60 bg-red-950/30 text-red-200";
    case "timeout":
      return "border-amber-800/60 bg-amber-950/30 text-amber-200";
    default:
      return "border-slate-800 bg-app-surface/50 text-slate-300";
  }
}

function formatDuration(ms: number) {
  if (ms >= 1000) return `${(ms / 1000).toFixed(1)}s`;
  return `${ms}ms`;
}

function CommitChecksContent({ commit }: { commit?: CommitPanelProps["historyCommit"] }) {
  const checks = commit?.checks ?? [];
  if (!commit) {
    return (
      <div className="flex flex-col items-center justify-center py-8 text-center">
        <History className="h-8 w-8 text-amber-400/60 mb-3" />
        <p className="text-sm text-amber-200/80">Select a historical commit</p>
      </div>
    );
  }
  if (checks.length === 0) {
    return (
      <div className="flex flex-col items-center justify-center py-8 text-center">
        <History className="h-8 w-8 text-slate-500 mb-3" />
        <p className="text-sm text-slate-300">No commit checks recorded</p>
        <p className="text-xs text-slate-500 mt-1">This commit has no captured local check runs.</p>
      </div>
    );
  }

  return (
    <div className="space-y-3">
      <div className="min-w-0">
        <p className="font-mono text-xs text-slate-500 truncate">{commit.hash}</p>
        <p className="text-xs text-slate-300 truncate" title={commit.subject}>{commit.subject}</p>
      </div>
      {checks.map((check, index) => (
        <div
          key={`${check.kind}-${check.timestamp}-${index}`}
          className={`rounded-md border p-3 space-y-2 ${checkTone(check.status)}`}
          data-testid="commit-check-run"
        >
          <div className="flex items-center justify-between gap-2 min-w-0">
            <span className="text-xs font-medium uppercase tracking-normal">{check.kind}</span>
            <span className="rounded border border-current/30 px-1.5 py-0.5 text-[10px]">
              {check.status}
            </span>
          </div>
          <div className="rounded bg-app-background/40 px-2 py-1 font-mono text-xs text-slate-200 break-words">
            {check.command}
          </div>
          <div className="grid grid-cols-2 gap-2 text-[11px] text-app-muted-foreground">
            <span>Exit {check.exit_code}</span>
            <span>{formatDuration(check.duration_ms)}</span>
            <span className="col-span-2 truncate" title={check.timestamp}>
              {check.timestamp ? new Date(check.timestamp).toLocaleString() : ""}
            </span>
          </div>
          {check.summary && <p className="text-xs text-slate-300">{check.summary}</p>}
          {(check.stdout || check.stderr) && (
            <div className="space-y-2">
              {check.stdout && (
                <pre className="max-h-24 overflow-auto rounded bg-app-background/50 p-2 text-[11px] text-slate-300 whitespace-pre-wrap">{check.stdout}</pre>
              )}
              {check.stderr && (
                <pre className="max-h-24 overflow-auto rounded bg-app-background/50 p-2 text-[11px] text-red-200 whitespace-pre-wrap">{check.stderr}</pre>
              )}
            </div>
          )}
        </div>
      ))}
    </div>
  );
}

export function CommitPanel({
  repoId,
  statusVersion = 0,
  stagedCount,
  commitMessage,
  onCommitMessageChange,
  onCommit,
  isCommitting,
  isUpdatingIndex = false,
  stagedPaths,
  worktreeChangedPaths,
  onUnstagePaths,
  onQueueStagedExtras,
  commitProgressLabel,
  commitReviewFooter,
  commitError,
  candidateVersion,
  queueCommitBlockReason,
  queueCommitBlocker,
  queueRecoveryPendingId,
  startingQueuedSuggestionIds = [],
  defaultAuthorName,
  defaultAuthorEmail,
  canAmend = false,
  amendDisabledReason,
  collapsed = false,
  onToggleCollapse,
  fillHeight = false,
  onPush,
  isPushing = false,
  pushProgressLabel,
  canPush = false,
  aheadCount = 0,
  isHistoryMode = false,
  historyCommit,
  precommitNotice,
  onRetryWithoutPrecommit,
  canRetryWithoutPrecommit = false,
  authorityStatus,
  onAuthoritySignedIn,
  queuedStageSelections = [],
  skipPrecommit,
  onSkipPrecommitChange,
  onRemoveQueuedStageSelection,
  onResolveQueuedCommit,
  onStageQueuedSelection,
  onRetryQueuedSuggestion,
  onRefreshQueuedSuggestion,
  onStartQueuedSuggestion,
  onStartAllQueuedSuggestions,
  onStageQueuedSelectionNow,
  onFinishQueuedUnstage,
}: CommitPanelProps) {
  const formId = useId();
  const scopeId = useId();
  const queueBlockerId = useId();
  const precommitFailureId = useId();
  const queueId = useId();
  const [queueOpen, setQueueOpen] = useState(false);
  const reviewingQueue = queueOpen && queuedStageSelections.length > 0;
  const pendingOutcome = queuedStageSelections.find((selection) => selection.state === "commit_pending");
  const queueSectionRef = useRef<HTMLDivElement>(null);
  const composerAreaRef = useRef<HTMLDivElement>(null);
  const queueViewButtonRef = useRef<HTMLButtonElement>(null);
  const [expandedQueueGroupId, setExpandedQueueGroupId] = useState<string | null>(null);
  const [revealedQueueGroupId, setRevealedQueueGroupId] = useState<string | null>(null);
  const revealTimer = useRef<number | undefined>(undefined);
  useEffect(() => () => {
    if (revealTimer.current) window.clearTimeout(revealTimer.current);
  }, []);
  const revealQueueGroup = (id: string) => {
    setQueueOpen(true);
    setExpandedQueueGroupId(id);
    // Pulse the row even when it is already expanded, so the action always has
    // a visible result instead of reading as an inert button.
    setRevealedQueueGroupId(id);
    if (revealTimer.current) window.clearTimeout(revealTimer.current);
    revealTimer.current = window.setTimeout(() => setRevealedQueueGroupId(null), 2200);
    requestAnimationFrame(() => {
      const trigger = queueSectionRef.current?.querySelector<HTMLButtonElement>('[data-revealed="true"] [data-queue-group-trigger]');
      trigger?.focus({ preventScroll: true });
      trigger?.scrollIntoView({ block: "nearest" });
    });
  };
  const showQueue = () => {
    const target = pendingOutcome
      ?? queuedStageSelections.find(selection => selection.id === expandedQueueGroupId)
      ?? queuedStageSelections.find(selection => selection.state === "staged")
      ?? queuedStageSelections[0];
    if (target) revealQueueGroup(target.id);
    else requestAnimationFrame(() => queueSectionRef.current?.scrollIntoView({ block: "nearest", behavior: "smooth" }));
  };
  useEffect(() => {
    setQueueOpen(false);
    setExpandedQueueGroupId(null);
  }, [repoId]);
  const [signInOpen, setSignInOpen] = useState(false);
  const [useConventional, setUseConventional] = useState(false);
  const [localSkipHooks, setLocalSkipHooks] = useState(false);
  const skipHooks = skipPrecommit ?? localSkipHooks;
  const updateSkipHooks = (value: boolean) => {
    if (onSkipPrecommitChange) onSkipPrecommitChange(value);
    else setLocalSkipHooks(value);
  };
  const [advancedOpen, setAdvancedOpen] = useState(false);
  const [authorName, setAuthorName] = useState("");
  const [authorEmail, setAuthorEmail] = useState("");
  const [authorTouched, setAuthorTouched] = useState(false);
  const [amendLast, setAmendLast] = useState(false);
  const [pendingQueuedDraft, setPendingQueuedDraft] = useState<{
    message: string;
    originalMessage: string;
    repoId: typeof repoId;
    selection: Pick<QueuedStageSelection, "id" | "snapshotDigest" | "jobId">;
  }>();
  const [queueReviewExpired, setQueueReviewExpired] = useState(false);
  const queueHead = queuedStageSelections[0];
  const commitPreviewPaths = queueHead && (queueHead.state === "staged" || queueHead.state === "commit_pending")
    ? queueHead.paths
    : stagedPaths ?? [];
  const targetsCurrentCommit = (selection: Pick<QueuedStageSelection, "id" | "snapshotDigest" | "jobId">) =>
    queueHead?.id === selection.id && queueHead.state === "staged" &&
    queueHead.snapshotDigest === selection.snapshotDigest && queueHead.jobId === selection.jobId;
  const queuedSuggestionToApply = pendingQueuedDraft && pendingQueuedDraft.repoId === repoId &&
    pendingQueuedDraft.originalMessage === commitMessage &&
    targetsCurrentCommit(pendingQueuedDraft.selection) ? pendingQueuedDraft.message : undefined;

  useEffect(() => {
    if (!pendingQueuedDraft || queuedSuggestionToApply !== undefined) return;
    setPendingQueuedDraft(undefined);
    if (pendingQueuedDraft.repoId !== repoId) return;
    setQueueReviewExpired(true);
    requestAnimationFrame(() => (queueViewButtonRef.current ?? composerAreaRef.current)?.focus());
  }, [pendingQueuedDraft, queuedSuggestionToApply, repoId]);

  useEffect(() => setQueueReviewExpired(false), [repoId]);

  const applyQueuedMessage = (message: string) => {
    onCommitMessageChange(message);
    setPendingQueuedDraft(undefined);
    setQueueOpen(false);
    requestAnimationFrame(() => composerAreaRef.current?.focus());
  };

  const useQueuedSuggestion = (suggestion: StagedMessageSuggestion, selection: QueuedStageSelection) => {
    if (!targetsCurrentCommit(selection)) return;
    setQueueReviewExpired(false);
    const message = serializeMessage({ title: suggestion.title, description: suggestion.body, trailers: mergeSuggestionTrailers("", suggestion.trailers) });
    if (commitMessage.trim()) {
      setPendingQueuedDraft({ message, originalMessage: commitMessage, repoId, selection });
    } else {
      applyQueuedMessage(message);
    }
  };

  const trimmedMessage = commitMessage.trim();
  const hasTitle = Boolean(parseMessage(commitMessage).title.trim());
  const commitVerb = amendLast ? "Amend" : "Commit";
  const canCommit = stagedCount > 0 && !isCommitting && !isUpdatingIndex && (hasTitle || (amendLast && !trimmedMessage)) &&
    (!authorityStatus || authorityStatus.canMutate) && !queueCommitBlockReason;
  const showPushAction = Boolean(onPush && aheadCount > 0);
  const pushDisabled = isPushing || !canPush;
  const blockerSelection = queueCommitBlocker?.selection;
  const blockerRecovery = blockerSelection && stagedPaths
    ? staleSelectionRecovery(blockerSelection, stagedPaths, worktreeChangedPaths ?? [])
    : null;
  const blockerBusy = Boolean(blockerSelection && queueRecoveryPendingId === blockerSelection.id);
  let queueBlockerAction: { label: string; run: () => void } | undefined;
  if (blockerSelection) {
    if (queueCommitBlocker?.reason === "awaiting_unstage" && onFinishQueuedUnstage) {
      queueBlockerAction = { label: "Finish queueing", run: () => onFinishQueuedUnstage(blockerSelection) };
    } else if (blockerRecovery?.kind === "keep-staged" && onStageQueuedSelectionNow) {
      queueBlockerAction = { label: "Keep staged files", run: () => onStageQueuedSelectionNow(blockerSelection) };
    } else if (blockerRecovery?.kind === "stage-current" && onStageQueuedSelectionNow) {
      queueBlockerAction = { label: `Stage current files (${blockerRecovery.paths.length})`, run: () => onStageQueuedSelectionNow(blockerSelection) };
    } else if (blockerRecovery?.kind === "remove-or-review" && onRemoveQueuedStageSelection) {
      queueBlockerAction = { label: "Remove group", run: () => onRemoveQueuedStageSelection(blockerSelection.id) };
    } else if (queueCommitBlocker?.reason === "stage_failed" && onStageQueuedSelectionNow) {
      queueBlockerAction = { label: "Retry staging", run: () => onStageQueuedSelectionNow(blockerSelection) };
    } else if (queueCommitBlocker?.reason === "partial_selection" && onStageQueuedSelectionNow) {
      queueBlockerAction = { label: "Stage remaining files", run: () => onStageQueuedSelectionNow(blockerSelection) };
    } else if (queueCommitBlocker?.reason === "not_head" && onStageQueuedSelectionNow) {
      queueBlockerAction = { label: "Stage into this commit", run: () => onStageQueuedSelectionNow(blockerSelection) };
    }
  }


  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    if (canCommit && !reviewingQueue) {
      onCommit(trimmedMessage, {
        conventional: useConventional && trimmedMessage.length > 0,
        amend: amendLast,
        skipHooks,
        authorName: authorName.trim() || defaultAuthorName || undefined,
        authorEmail: authorEmail.trim() || defaultAuthorEmail || undefined
      });
    }
  };

  useEffect(() => {
    if (authorTouched) return;
    if (defaultAuthorName) {
      setAuthorName(defaultAuthorName);
    }
    if (defaultAuthorEmail) {
      setAuthorEmail(defaultAuthorEmail);
    }
  }, [authorTouched, defaultAuthorName, defaultAuthorEmail]);

  useEffect(() => {
    if (!canAmend && amendLast) {
      setAmendLast(false);
    }
  }, [amendLast, canAmend]);

  return (
    <Card
      className={`flex flex-col min-h-0 min-w-0 ${fillHeight ? "h-full" : "h-auto max-h-full"}`}
      data-testid="commit-panel"
    >
      <WorkspacePaneHeader className="min-w-0">
        <CardTitle className="flex items-center gap-2 text-sm min-w-0">
          <WorkspacePaneCollapseButton collapsed={collapsed} onToggle={onToggleCollapse} label="commit" />
          <GitCommit className="h-4 w-4 text-slate-500" />
          <span className="truncate">{isHistoryMode ? "Commit Checks" : "Commit"}</span>
        </CardTitle>
        {collapsed && !isHistoryMode && (
          <Button variant="ghost" size="xs" onClick={onToggleCollapse}>
            {stagedCount} staged{queuedStageSelections.length ? ` · ${queuedStageSelections.length} queued` : ""}
          </Button>
        )}
        {!collapsed && !isHistoryMode && queuedStageSelections.length > 0 && (
          <Button
            type="button"
            variant="ghost"
            className="min-h-11 shrink-0"
            aria-expanded={reviewingQueue}
            aria-controls={queueId}
            ref={queueViewButtonRef}
            onClick={reviewingQueue ? () => setQueueOpen(false) : showQueue}
            data-testid="commit-queue-view"
          >
            {reviewingQueue ? "Back to commit" : pendingOutcome ? "Review commit outcome" : `Queue (${queuedStageSelections.length})`}
          </Button>
        )}
      </WorkspacePaneHeader>

      {!collapsed && (
        <CardContent data-gct-scroll-owner="commit" className="flex-1 min-h-0 min-w-0 pt-2 pb-3 overflow-y-auto overflow-x-hidden">
        {isHistoryMode ? (
          <CommitChecksContent commit={historyCommit} />
        ) : (
        <form id={formId} onSubmit={handleSubmit} className="mx-auto max-w-2xl space-y-3">
          {queueReviewExpired && (
            <p role="status" className="rounded-md border border-amber-800/60 bg-amber-950/20 px-3 py-2 text-xs text-amber-100">
              The commit selection or message changed. Review the queued draft again before using it.
            </p>
          )}
          <div ref={composerAreaRef} role="region" aria-label="Commit message editor" tabIndex={-1}
            hidden={reviewingQueue} className="space-y-3">
            {stagedCount > 0 && <StagedSafetyNotice />}
            <CommitMessageComposer
            key={repoId ?? "default"}
            repoId={repoId ?? ""}
            statusVersion={statusVersion}
            candidateVersion={candidateVersion}
            value={commitMessage}
            onChange={onCommitMessageChange}
            stagedCount={stagedCount}
            updatingIndex={isUpdatingIndex}
            disabled={isCommitting}
            amend={amendLast}
            stagedPaths={stagedPaths}
            onUnstage={onUnstagePaths}
            onQueueStagedExtras={onQueueStagedExtras}
            queuedGroups={queuedStageSelections}
            startingQueuedSuggestionIds={startingQueuedSuggestionIds}
            onStartQueuedSuggestion={onStartQueuedSuggestion}
            onStartAllQueuedSuggestions={onStartAllQueuedSuggestions}
            onShowQueue={showQueue}
            />
          </div>

          {authorityStatus && !authorityStatus.canMutate && (
            <div
              className="rounded-md border border-amber-800/60 bg-amber-950/20 px-3 py-2 text-xs text-amber-200"
              role="status"
              data-testid="authority-status"
            >
              <span className="font-medium">
                {authorityStatus.authState === "expired"
                  ? "Cloudflare Access session expired"
                  : authorityStatus.authState === "service"
                    ? "Service authentication is read-only"
                    : authorityStatus.authState === "conflict"
                      ? "Conflicting authentication"
                      : "Read-only authority"}
              </span>
              {authorityStatus.authSource && (
                <span className="ml-2" data-testid="authority-source">
                  source: {authorityStatus.authSource}
                </span>
              )}
              {authorityStatus.email && <span className="ml-2">{authorityStatus.email}</span>}
              {authorityStatus.reason && <span className="ml-2">{authorityStatus.reason}</span>}
              {authorityStatus.recoveryUrl && (
                <a
                  className="ml-2 underline decoration-dotted underline-offset-2 hover:text-amber-100"
                  data-testid="auth-recovery"
                  href={authorityStatus.recoveryUrl}
                >
                  Reauthenticate with Cloudflare Access
                </a>
              )}
              {authorityStatus.authSource !== "cloudflare_access" && onAuthoritySignedIn && (
                <>
                  <button
                    className="ml-2 underline decoration-dotted underline-offset-2 hover:text-amber-100"
                    data-testid="open-authenticator-sign-in"
                    onClick={() => setSignInOpen((open) => !open)}
                    type="button"
                  >
                    {signInOpen ? "Hide sign-in" : "Sign in"}
                  </button>
                  {signInOpen && (
                    <AuthenticatorSignIn
                      onContinueReadOnly={() => setSignInOpen(false)}
                      onSignedIn={() => {
                        setSignInOpen(false);
                        onAuthoritySignedIn();
                      }}
                    />
                  )}
                </>
              )}
            </div>
          )}

          {queueCommitBlockReason && (
            <div id={queueBlockerId} tabIndex={-1} role="status" data-experience-alert="warning" data-testid="queue-commit-blocker" className="rounded-md border border-amber-800/50 bg-amber-950/20 px-3 py-2 text-xs leading-relaxed text-amber-100">
              <p className="min-w-0 break-words">{queueCommitBlockReason}</p>
              <div className="mt-2 flex flex-wrap items-center gap-2">
                {queueBlockerAction && (
                  <button
                    type="button"
                    className="inline-flex min-h-8 items-center rounded-md border border-amber-400/70 bg-amber-900/40 px-2 font-medium text-amber-50 hover:bg-amber-900/70 disabled:cursor-wait disabled:opacity-60"
                    onClick={queueBlockerAction.run}
                    disabled={blockerBusy}
                    data-testid="queue-blocker-resolve"
                  >
                    {blockerBusy && <Loader2 className="mr-1.5 h-3.5 w-3.5 animate-spin" aria-hidden="true" />}
                    {blockerBusy ? "Working…" : queueBlockerAction.label}
                  </button>
                )}
                {queueCommitBlocker && (
                  <button
                    type="button"
                    className="inline-flex min-h-8 items-center rounded px-1.5 font-medium text-amber-50 underline decoration-amber-300/70 underline-offset-2 hover:bg-amber-900/40"
                    onClick={() => revealQueueGroup(queueCommitBlocker.selection.id)}
                    data-testid="queue-blocker-review"
                  >
                    Review group · {queueCommitBlocker.selection.paths.length} file{queueCommitBlocker.selection.paths.length === 1 ? "" : "s"}
                  </button>
                )}
              </div>
            </div>
          )}

          {queuedStageSelections.length > 0 && (
            <div id={queueId} ref={queueSectionRef} hidden={!reviewingQueue}>
            <QueuedGroupList
              repositoryId={repoId ?? ""}
              selections={queuedStageSelections}
              expandedId={expandedQueueGroupId}
              onExpandedChange={setExpandedQueueGroupId}
              revealedId={revealedQueueGroupId}
              startingIds={startingQueuedSuggestionIds}
              stagedPaths={stagedPaths}
              worktreeChangedPaths={worktreeChangedPaths}
              recoveryPendingId={queueRecoveryPendingId}
              onRemove={onRemoveQueuedStageSelection}
              onUse={useQueuedSuggestion}
              onRetry={onRetryQueuedSuggestion}
              onRefresh={onRefreshQueuedSuggestion}
              onStartSuggestion={onStartQueuedSuggestion}
              onStartAllSuggestions={onStartAllQueuedSuggestions}
              onStageNow={onStageQueuedSelectionNow}
              onFinishUnstage={onFinishQueuedUnstage}
              onResolveCommit={onResolveQueuedCommit}
              onRetryStage={onStageQueuedSelection}
            />
            </div>
          )}

          <div hidden={reviewingQueue} className="space-y-3">
          <Button
            type="button"
            variant="ghost"
            size="sm"
            aria-expanded={advancedOpen}
            onClick={() => setAdvancedOpen(open => !open)}
          >
            {advancedOpen ? <ChevronDown className="h-3 w-3" /> : <ChevronRight className="h-3 w-3" />}
            Commit options
          </Button>
          {advancedOpen && (
            <div className="rounded-md border border-slate-800 bg-app-surface/40 p-3 space-y-3">
              <label className="flex items-center gap-2 text-xs text-app-muted-foreground cursor-pointer">
                <input
                  type="checkbox"
                  checked={useConventional}
                  onChange={(e) => setUseConventional(e.target.checked)}
                  disabled={isCommitting}
                  className="w-3.5 h-3.5 rounded border-slate-600 bg-app-surface-muted text-blue-500 focus:ring-blue-500 focus:ring-offset-0"
                  data-testid="conventional-commit-checkbox"
                />
                Conventional commit format
              </label>

              <label className="flex items-center gap-2 text-xs text-app-muted-foreground cursor-pointer">
                <input
                  type="checkbox"
                  checked={skipHooks}
                  onChange={(e) => updateSkipHooks(e.target.checked)}
                  disabled={isCommitting}
                  className="w-3.5 h-3.5 rounded border-slate-600 bg-app-surface-muted text-app-warning focus:ring-app-warning focus:ring-offset-0"
                  data-testid="skip-hooks-checkbox"
                />
                Skip pre-commit hooks (commit anyway)
              </label>

              <label className="flex items-center gap-2 text-xs text-app-muted-foreground cursor-pointer">
                <input
                  type="checkbox"
                  checked={amendLast}
                  onChange={(e) => setAmendLast(e.target.checked)}
                  disabled={isCommitting || !canAmend}
                  className="w-3.5 h-3.5 rounded border-slate-600 bg-app-surface-muted text-blue-500 focus:ring-blue-500 focus:ring-offset-0"
                  data-testid="amend-commit-checkbox"
                />
                Amend last commit (unpushed only)
              </label>
              {!canAmend && amendDisabledReason && (
                <p className="text-xs text-amber-400">{amendDisabledReason}</p>
              )}
              {amendLast && trimmedMessage.length === 0 && (
                <p className="text-xs text-slate-500">Using previous commit message</p>
              )}

              <div className="space-y-2">
                <p className="text-xs text-slate-500">Commit identity (overrides local git config)</p>
                <div className="grid gap-2">
                  <input
                    value={authorName}
                    onChange={(e) => {
                      setAuthorName(e.target.value);
                      setAuthorTouched(true);
                    }}
                    placeholder="Author name"
                    className="w-full px-3 py-2 gct-commit-input gct-commit-input-compact bg-app-surface-muted/50 border border-app-border rounded-md focus:outline-none focus:ring-2 focus:ring-blue-500 focus:border-transparent placeholder:text-slate-500"
                    disabled={isCommitting}
                  />
                  <input
                    value={authorEmail}
                    onChange={(e) => {
                      setAuthorEmail(e.target.value);
                      setAuthorTouched(true);
                    }}
                    placeholder="Author email"
                    className="w-full px-3 py-2 gct-commit-input gct-commit-input-compact bg-app-surface-muted/50 border border-app-border rounded-md focus:outline-none focus:ring-2 focus:ring-blue-500 focus:border-transparent placeholder:text-slate-500"
                    disabled={isCommitting}
                  />
                </div>
              </div>
            </div>
          )}

          {/* Pre-commit failure — persistent until user dismisses */}
          {precommitNotice?.failedResult && (
            <div
              className="rounded-md border border-red-800/60 bg-red-950/30 p-3 text-xs text-red-100"
              role="alert"
              id={precommitFailureId}
              tabIndex={-1}
              data-testid="commit-precommit-failure"
            >
              <div className="flex items-start justify-between gap-3">
                <div>
                  <div id={`${precommitFailureId}-summary`} className="text-sm font-semibold text-red-50">
                    Pre-commit checks did not pass
                  </div>
                  <div className="mt-1 text-[11px] text-red-200/80">
                    No commit was created. Fix the failure and try again.
                  </div>
                </div>
                {precommitNotice.onDismissFailure && (
                  <button
                    type="button"
                    onClick={precommitNotice.onDismissFailure}
                    className="inline-flex size-11 shrink-0 items-center justify-center rounded-full border border-red-800/60 text-red-200 hover:bg-red-900/40"
                    aria-label="Dismiss pre-commit failure"
                  >
                    <XCircle className="h-3.5 w-3.5" />
                  </button>
                )}
              </div>
              <div className="mt-3 rounded border border-red-900/60 bg-red-950/50 p-2 text-[11px]">
                <div className="flex items-center justify-between gap-3">
                  <span className="font-medium text-red-100">{precommitNotice.failedResult.summary}</span>
                  <span className="text-red-200/70">exit {precommitNotice.failedResult.exit_code}</span>
                </div>
                {(precommitNotice.failedResult.stdout || precommitNotice.failedResult.stderr) && (
                  <details className="mt-2">
                    <summary className="min-h-11 cursor-pointer py-3.5 text-red-100">Check output</summary>
                    <pre className="mt-1 whitespace-pre-wrap break-words rounded bg-app-background p-2 text-[11px] text-slate-200">
                      {[precommitNotice.failedResult.stdout, precommitNotice.failedResult.stderr].filter(Boolean).join("\n")}
                    </pre>
                  </details>
                )}
              </div>
              <div className="mt-3 flex flex-wrap justify-end gap-2">
                {precommitNotice.onCommitAnyway && precommitNotice.failedResult.override_allowed && (
                  <button
                    type="button"
                    onClick={precommitNotice.onCommitAnyway}
                    disabled={precommitNotice.isCommittingAnyway}
                    className="inline-flex items-center gap-1 rounded border border-amber-700/70 bg-amber-950/40 px-2 py-1 text-[11px] text-amber-100 hover:bg-amber-900/40 disabled:opacity-60"
                  >
                    Commit Anyway
                  </button>
                )}
                {precommitNotice.onDisable && (
                  <button
                    type="button"
                    onClick={precommitNotice.onDisable}
                    disabled={precommitNotice.isDisablingChecks}
                    className="inline-flex items-center gap-1 rounded border border-red-800/70 px-2 py-1 text-[11px] text-red-200 hover:bg-red-900/40 disabled:opacity-60"
                  >
                    Disable Checks
                  </button>
                )}
              </div>
            </div>
          )}

          {/* Error feedback */}
          {commitError && (
            <div className="space-y-2">
              <CommitErrorDisplay error={commitError} />
              {canRetryWithoutPrecommit && onRetryWithoutPrecommit && (
                <div className="flex justify-end">
                  <button
                    type="button"
                    onClick={onRetryWithoutPrecommit}
                    disabled={isCommitting}
                    className="inline-flex items-center gap-1 rounded border border-amber-700/70 bg-amber-950/40 px-2 py-1 text-[11px] text-amber-100 hover:bg-amber-900/40 disabled:opacity-60"
                    data-testid="retry-without-precommit"
                    title="Retry the commit without re-running the pre-commit checks that already passed"
                  >
                    <GitCommit className="h-3 w-3" />
                    Retry without pre-commit
                  </button>
                </div>
              )}
            </div>
          )}

          </div>
        </form>
        )}
        </CardContent>
      )}
      {!collapsed && !isHistoryMode && (commitReviewFooter ?? (
        <footer data-testid="commit-action-footer" className="flex shrink-0 items-center justify-between gap-2 border-t border-slate-800 px-4 py-2">
          <div className="min-w-0">
            <p id={scopeId} className="text-xs font-medium text-slate-200">
              {stagedCount === 0 ? "No files staged" : `${stagedCount} file${stagedCount === 1 ? "" : "s"} staged`}
            </p>
            {commitPreviewPaths.length > 1 && !reviewingQueue && <details className="mt-1 text-xs text-app-muted-foreground" data-testid="commit-file-preview">
              <summary className="min-h-8 cursor-pointer underline underline-offset-2">Review {commitPreviewPaths.length} files in this commit</summary>
              <ul aria-label="Files in this commit" className="mt-1 max-h-32 space-y-1 overflow-y-auto rounded border border-app-border bg-app-background/70 p-2 font-mono text-[11px]">
                {commitPreviewPaths.map(path => <li key={path} className="break-all">{path}</li>)}
              </ul>
            </details>}
            {queueCommitBlockReason ? (
              <a href={`#${queueBlockerId}`} className="inline-flex min-h-11 items-center text-xs text-amber-200 underline">Review queue</a>
            ) : precommitNotice?.failedResult ? (
              <a href={`#${precommitFailureId}`} className="inline-flex min-h-11 items-center text-xs text-red-200 underline" onClick={(event) => {
                if (!reviewingQueue) return;
                event.preventDefault();
                setQueueOpen(false);
                requestAnimationFrame(() => document.getElementById(precommitFailureId)?.focus());
              }}>Review failed checks</a>
            ) : stagedCount > 0 && !hasTitle && !amendLast ? (
              <p className="text-xs text-app-muted-foreground">Add a commit title</p>
            ) : null}
          </div>
          {!reviewingQueue && <div className="flex shrink-0 items-center gap-2">
            {showPushAction && (
              <Button type="button" variant="secondary" size="lg" onClick={onPush} disabled={pushDisabled}
                title={!canPush && aheadCount > 0 ? "Pull required first" : undefined} data-testid="push-button">
                <Upload className="h-3.5 w-3.5" aria-hidden="true" />
                {isPushing ? pushProgressLabel ?? "Pushing…" : `Push (${aheadCount})`}
              </Button>
            )}
            <Button type="submit" form={formId} variant="primary" size="lg" disabled={!canCommit}
              data-testid="commit-button" aria-describedby={[
                scopeId,
                queueCommitBlockReason && queueBlockerId,
                precommitNotice?.failedResult && `${precommitFailureId}-summary`,
              ].filter(Boolean).join(" ")}>
              {isCommitting || isUpdatingIndex ? (
                <>
                  <Loader2 className="h-3.5 w-3.5 animate-spin" aria-hidden="true" />
                  {isUpdatingIndex ? "Updating files…" : commitProgressLabel ?? "Committing…"}
                </>
              ) : precommitNotice?.failedResult ? `Retry ${commitVerb.toLowerCase()}` : commitVerb}
            </Button>
          </div>}
        </footer>
      ))}
      {queuedSuggestionToApply && <ResponsiveDialog
        open
        onClose={() => setPendingQueuedDraft(undefined)}
        title="Replace the current commit message?"
        ariaLabel="Compare current commit message with queued suggestion"
        closeLabel="Keep current message"
        size="lg"
        contentPadding="comfortable"
        testId="queued-suggestion-comparison"
        footer={<div className="flex justify-end gap-2"><Button
          type="button"
          variant="secondary"
          onClick={() => setPendingQueuedDraft(undefined)}
          className="!bg-transparent"
        >Keep current</Button><Button type="button" onClick={() => applyQueuedMessage(queuedSuggestionToApply)}>Replace with suggestion</Button></div>}
      >
        <div className="grid gap-3 md:grid-cols-2"><section><h3 className="mb-2 text-xs font-semibold text-slate-300">Current message</h3><pre className="max-h-64 overflow-auto whitespace-pre-wrap break-words rounded-lg border border-app-border bg-app-background p-3 text-xs">{commitMessage}</pre></section><section><h3 className="mb-2 text-xs font-semibold text-cyan-200">Queued suggestion</h3><pre className="max-h-64 overflow-auto whitespace-pre-wrap break-words rounded-lg border border-cyan-900 bg-app-background p-3 text-xs">{queuedSuggestionToApply}</pre></section></div>
      </ResponsiveDialog>}
    </Card>
  );
}
