import { useEffect, useLayoutEffect, useRef, useState } from "react";
import {
  HelpCircle,
  AlertTriangle,
  CheckCircle2,
  Loader2,
  RefreshCw,
  Save,
  ShieldCheck,
  Undo2,
} from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import type { MutationPreview } from "@vrooli/proto-types/git-control-tower/v1/human_control/human_control_pb";
import {
  FreshnessState,
  IssueSeverity,
  ProposalState,
  ProposalReviewAction,
  ProposalReviewBlockerCode,
  type ApplyProposalResponse,
  type Proposal,
} from "@vrooli/proto-types/git-control-tower/v1/proposals/proposals_pb";
import {
  useApplyProposal,
  useEditProposal,
  usePrepareProposalApproval,
  useRefreshProposal,
  useWithdrawProposal,
} from "../../lib/hooks-proposals";
import {
  hasPriorWork,
  epochsLabel,
  freshnessMeta,
  proposalEpochs,
  resolutionMeta,
  shortOid,
} from "./model";
import { GuidedCommitButton } from "./ProposalGuidance";
import {
  ProposalReviewGuidance,
  type LocalReviewBlocker,
} from "./ProposalReviewGuidance";
import { useSessionState } from "../../hooks/useSessionState";

function localBlocker(
  detail: string,
  recoveryAction: LocalReviewBlocker["recoveryAction"],
): LocalReviewBlocker {
  return { detail, paths: [], recoveryAction };
}

interface ProposalDetailProps {
  proposal: Proposal;
  repoId: string | null;
  /** False when the caller cannot approve (agents, read-only sessions). */
  canApprove: boolean;
  approveDisabledReason?: string;
  /** Device preference shared with the commit dialog ("don't ask again"). */
  skipConfirmation?: boolean;
  onBack: () => void;
  onOpenRelated?: (id: string, revision?: number) => void;
  historical?: boolean;
  comparingCurrent?: boolean;
  diffDisabledReason?: string;
  onCompareCurrent?: () => void;
  onReturnToProposal?: () => void;
  onOpenWorkingChanges?: () => void;
  onRetryReview?: (action?: ProposalReviewAction) => void;
  reloadingReview?: boolean;
  reloadReviewError?: string;
  relatedProposals?: Proposal[];
  onCommitted?: (oid: string) => void;
}

/** Review, edit and approve one proposal. Approval is one human action: the
 *  server stages exactly these files and commits this message, or refuses
 *  and says why. */
export function ProposalDetail({
  proposal,
  repoId,
  canApprove,
  approveDisabledReason,
  skipConfirmation = false,
  onBack,
  onOpenRelated,
  relatedProposals = [],
  historical = false,
  comparingCurrent = false,
  diffDisabledReason,
  onCompareCurrent,
  onReturnToProposal,
  onOpenWorkingChanges,
  onRetryReview,
  reloadingReview = false,
  reloadReviewError,
  onCommitted,
}: ProposalDetailProps) {
  // Unsaved edits live in a draft that survives refetches and new revisions
  // (GCT-053): a revision arriving mid-edit never discards operator text.
  const [draft, setDraft] = useSessionState<{
    subject: string;
    body: string;
    revision: number;
  } | null>(`gct.proposals.draft.${proposal.id}`, null);
  const [preparedReview, setPreparedReview] = useState<{
    key: string;
    preview: MutationPreview;
    skipPrecommit: boolean;
  } | null>(null);
  const [confirmingWithdraw, setConfirmingWithdraw] = useState(false);
  const [closeReason, setCloseReason] = useState("");
  const [replacementId, setReplacementId] = useState("");
  const replacement = relatedProposals.find(
    (item) => item.id === replacementId,
  );
  const replacementPaths = new Set(replacement?.files.map((file) => file.path));
  const omittedByReplacement = proposal.files.filter(
    (file) => !replacementPaths.has(file.path),
  );
  const [acknowledgePriorWork, setAcknowledgePriorWork] = useState(false);
  const [guide, setGuide] = useState<"blocked" | "version" | "update" | null>(
    null,
  );
  const [result, setResult] = useState<ApplyProposalResponse | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);

  const edit = useEditProposal(repoId);
  const refresh = useRefreshProposal(repoId);
  const withdraw = useWithdrawProposal(repoId);
  const prepare = usePrepareProposalApproval();
  const apply = useApplyProposal(repoId);
  const projection = proposal.review;
  const reviewKey = JSON.stringify([
    repoId,
    proposal.id,
    proposal.revision,
    proposal.state,
    proposal.proposalDigest,
    projection?.subjectRevision,
    projection?.currentRevision,
    projection?.historical,
    projection?.operatorAuthorized,
    projection?.availableActions,
    projection?.blockers.map(({ code, paths }) => [code, paths]),
    acknowledgePriorWork,
    comparingCurrent,
    diffDisabledReason,
    historical,
    canApprove,
    skipConfirmation,
    draft,
  ]);
  const activeReview = useRef<object | null>(null);
  useLayoutEffect(() => {
    activeReview.current = {};
    return () => { activeReview.current = null; };
  }, [reviewKey]);

  const currentPreparedReview = preparedReview?.key === reviewKey ? preparedReview : null;
  const preview = currentPreparedReview?.preview;
  const reviewHeading = useRef<HTMLHeadingElement>(null);
  const reloadFocus = useRef<HTMLButtonElement | null>(null);
  const confirmPanel = useRef<HTMLDivElement>(null);
  const confirmHeading = useRef<HTMLHeadingElement>(null);
  const wasPreviewOpen = useRef(false);
  const previewOpen = Boolean(preview);
  useLayoutEffect(() => {
    if (previewOpen) {
      confirmHeading.current?.focus({ preventScroll: true });
      confirmPanel.current?.scrollIntoView?.({ block: "nearest" });
    } else if (wasPreviewOpen.current) {
      reviewHeading.current?.focus();
    }
    wasPreviewOpen.current = previewOpen;
  }, [previewOpen]);
  useLayoutEffect(() => {
    setPreparedReview((previous) => previous?.key === reviewKey ? previous : null);
  }, [reviewKey]);

  useEffect(() => {
    setAcknowledgePriorWork(false);
  }, [proposal.id, proposal.revision]);

  const serverSubject = proposal.message?.subject ?? "";
  const serverBody = proposal.message?.body ?? "";
  const subject = historical
    ? serverSubject
    : (draft?.subject ?? serverSubject);
  const body = historical ? serverBody : (draft?.body ?? serverBody);
  const updateDraft = (next: { subject?: string; body?: string }) =>
    setDraft({
      subject: next.subject ?? subject,
      body: next.body ?? body,
      revision: draft?.revision ?? proposal.revision,
    });

  const isOpen = proposal.state === ProposalState.OPEN && !historical;
  const epochs = proposalEpochs(proposal);
  const freshness = proposal.freshness;
  const freshnessInfo = freshnessMeta(freshness?.state);
  const isFresh = freshness?.state === FreshnessState.FRESH;
  const foreignStaged = freshness?.foreignStagedPaths ?? [];
  const uncertainPaths = proposal.files
    .filter((file) => hasPriorWork(file))
    .map((file) => file.path);
  const dirty =
    !historical &&
    draft !== null &&
    (subject.trim() !== serverSubject || body.trim() !== serverBody.trim());
  const draftOutdated =
    dirty && draft !== null && draft.revision !== proposal.revision;
  const busy =
    edit.isPending ||
    refresh.isPending ||
    withdraw.isPending ||
    prepare.isPending ||
    apply.isPending;
  const operatorAuthorized = Boolean(canApprove && projection?.operatorAuthorized);
  const projectedBlockers = projection?.blockers ?? [];
  const hardBlocker = projectedBlockers.find((item) =>
    [
      ProposalReviewBlockerCode.PROPOSAL_REVIEW_BLOCKER_CLOSED,
      ProposalReviewBlockerCode.PROPOSAL_REVIEW_BLOCKER_HISTORICAL_REVISION,
      ProposalReviewBlockerCode.PROPOSAL_REVIEW_BLOCKER_STALE_REVISION,
    ].includes(item.code),
  );
  const afterHardBlocker = projectedBlockers.filter((item) => item !== hardBlocker);
  const serverBlocker = afterHardBlocker.find(
    (item) => item.code !== ProposalReviewBlockerCode.PROPOSAL_REVIEW_BLOCKER_PRIOR_WORK_ACKNOWLEDGMENT || !acknowledgePriorWork,
  );
  const blocker = !projection
    ? localBlocker("Proposal action status is unavailable. Check the current status.", ProposalReviewAction.CHECK_STATUS)
    : !operatorAuthorized
    ? localBlocker(
        approveDisabledReason || (!canApprove ? "Approval requires an operator session." : projection.authorityReason || "Only the operator can approve proposals"),
        ProposalReviewAction.AUTHENTICATE_OPERATOR,
      )
    : hardBlocker
      ? hardBlocker
      : comparingCurrent
        ? localBlocker("Show the proposal version before committing.", "show-saved-version")
        : serverBlocker?.code === ProposalReviewBlockerCode.PROPOSAL_REVIEW_BLOCKER_CAPTURE_UNAVAILABLE
          ? serverBlocker
          : diffDisabledReason
            ? localBlocker(diffDisabledReason, ProposalReviewAction.CHECK_STATUS)
            : dirty
              ? localBlocker("Save your edits first.", "save-message")
              : serverBlocker;
  const canReviewCommit = Boolean(
    operatorAuthorized && projection?.availableActions.includes(ProposalReviewAction.REVIEW_COMMIT_PREVIEW),
  );
  const effectiveBlocker = blocker ?? (!canReviewCommit
    ? localBlocker("The server did not offer a commit preview. Check the proposal status again.", ProposalReviewAction.CHECK_STATUS)
    : undefined);
  const approveBlocker = effectiveBlocker?.detail;
  const reloadLatest = effectiveBlocker?.recoveryAction === ProposalReviewAction.RELOAD_PROPOSAL
    && projection?.availableActions.includes(ProposalReviewAction.RELOAD_PROPOSAL)
    ? onRetryReview : undefined;
  useLayoutEffect(() => {
    const previous = reloadFocus.current;
    if (reloadLatest || !previous) return;
    reloadFocus.current = null;
    if (document.activeElement === document.body || document.activeElement === previous) {
      reviewHeading.current?.focus();
    }
  }, [reloadLatest]);
  const reviewError = actionError ?? reloadReviewError;

  const runAction = async (action: () => Promise<unknown>) => {
    setActionError(null);
    try {
      await action();
    } catch (error) {
      setActionError(error instanceof Error ? error.message : String(error));
    }
  };

  const saveMessage = () =>
    runAction(async () => {
      if (!subject.trim()) return;
      await edit.mutateAsync({
        id: proposal.id,
        expectedRevision: proposal.revision,
        subject: subject.trim(),
        body,
      });
      setDraft(null);
      setGuide(null);
    });

  const applyWith = (approvedPreview: MutationPreview, skipPrecommit = false) =>
    runAction(async () => {
      const response = await apply.mutateAsync({
        proposal,
        preview: approvedPreview,
        skipPrecommit,
        acknowledgePriorWork,
        keepLaterChanges: true,
      });
      setPreparedReview(null);
      setResult(response);
      if (response.success) onCommitted?.(response.commitOid);
    });

  const handleApprove = () =>
    runAction(async () => {
      const reviewing = activeReview.current;
      if (reviewing === null) return;
      setResult(null);
      const prepared = await prepare.mutateAsync({
        proposal,
        acknowledgePriorWork,
        keepLaterChanges: true,
      });
      if (activeReview.current !== reviewing) return;
      if (skipConfirmation) {
        await applyWith(prepared);
        return;
      }
      setPreparedReview({ key: reviewKey, preview: prepared, skipPrecommit: false });
    });

  return (
    <section
      className="flex h-full min-h-0 flex-col"
      aria-label="Commit proposal"
      data-testid="proposal-detail"
    >
      <header className="border-b border-slate-800 px-4 py-3">
        <h2 ref={reviewHeading} tabIndex={-1} className="text-sm font-semibold text-slate-100">
          Review &amp; commit
        </h2>
      </header>

      <div className="min-h-0 flex-1 space-y-4 overflow-y-auto px-3 py-3">
        <button
          type="button"
          className="inline-flex min-h-11 items-center gap-2 text-xs text-cyan-300 hover:underline"
          data-testid="proposal-version-help"
          onClick={() => setGuide("version")}
        >
          <HelpCircle className="h-4 w-4" />
          What will this commit?
        </button>
        <p className="text-sm leading-relaxed text-slate-300">
          {proposal.message?.body.split(/(?<=[.!?])\s|\n\n/)[0] ||
            "Review the proposal version and commit message. Later working edits stay uncommitted."}
        </p>
        {epochs.length > 1 && (
          <p className="text-xs text-app-muted-foreground" data-testid="proposal-folded">
            One commit covers {epochsLabel(epochs)}. Source proposals and their
            evidence remain linked below.
          </p>
        )}
        <details aria-label="Acceptance evidence" className="space-y-2">
          <summary className="cursor-pointer text-xs font-medium text-cyan-300">
            Acceptance evidence ·{" "}
            {proposal.evidence?.gateReceipts.length || "no"}{" "}
            {proposal.evidence?.gateReceipts.length === 1
              ? "receipt"
              : "receipts"}
          </summary>
          <h3 className="text-xs font-medium text-cyan-300">
            Reported acceptance evidence
          </h3>
          <p className="text-xs leading-relaxed text-app-muted-foreground">
            Receipts describe the source work. Adopting newer contents does not
            revalidate those checks.
          </p>
          {proposal.evidence?.epochFile && (
            <p className="break-all text-xs text-slate-300">
              {proposal.evidence.epochFile}
            </p>
          )}
          {proposal.evidence?.metricBefore && (
            <p className="text-xs text-slate-300">
              {proposal.evidence.metricBefore} →{" "}
              {proposal.evidence.metricAfter || "not supplied"}
            </p>
          )}
          {(proposal.evidence?.gateReceipts.length ?? 0) > 0 ? (
            <details className="text-xs text-app-muted-foreground">
              <summary className="cursor-pointer">
                {proposal.evidence?.gateReceipts.length} supplied receipts
              </summary>
              <ul className="mt-2 space-y-1">
                {proposal.evidence?.gateReceipts.map((receipt) => (
                  <li className="break-all" key={receipt}>
                    {receipt}
                  </li>
                ))}
              </ul>
            </details>
          ) : (
            <p className="text-xs text-slate-500">
              No structured acceptance receipts supplied.
            </p>
          )}
        </details>
        {isOpen && (!isFresh || !proposal.captured) && (
          <div
            className="space-y-2 rounded-md border border-amber-800/60 bg-amber-950/20 p-3 text-xs text-amber-200"
            role="status"
            data-testid="proposal-stale"
          >
            <p className="flex items-center gap-2 font-medium">
              <AlertTriangle className="h-3.5 w-3.5" />{" "}
              {proposal.captured
                ? freshnessInfo.hint
                : "This older proposal has no saved file contents. Choose the latest working files, then review them before committing."}
            </p>
            {(freshness?.driftedPaths ?? []).length > 0 && (
              <p className="font-mono text-[11px] break-all">
                Changed: {freshness?.driftedPaths.join(", ")}
              </p>
            )}
            {(freshness?.baseChangedPaths ?? []).length > 0 && (
              <p className="font-mono text-[11px] break-all">
                Committed since base: {freshness?.baseChangedPaths.join(", ")}
              </p>
            )}
            {freshness?.detail && <p>{freshness.detail}</p>}
            <button
              type="button"
              className="inline-flex items-center gap-1.5 rounded-md border border-amber-700 px-2 py-1 font-medium hover:bg-amber-900/40 disabled:opacity-60"
              onClick={() => setGuide("update")}
              disabled={busy}
              data-testid="proposal-refresh"
            >
              <RefreshCw
                className={`h-3.5 w-3.5 ${refresh.isPending ? "animate-spin" : ""}`}
              />{" "}
              Use latest working files
            </button>
            {proposal.captured && onCompareCurrent && (
              <button
                className="min-h-11 text-cyan-300 hover:underline"
                onClick={onCompareCurrent}
              >
                Compare later edits
              </button>
            )}
          </div>
        )}
        {isOpen && foreignStaged.length > 0 && (
          <p
            className="rounded-md border border-amber-800/60 bg-amber-950/20 px-3 py-2 text-xs text-amber-200"
            data-testid="proposal-foreign-staged"
          >
            Other files are staged ({foreignStaged.join(", ")}). Unstage them so
            the commit holds only this proposal.
          </p>
        )}

        {uncertainPaths.length > 0 && isOpen && proposal.captured && (
          <div className="space-y-2 border-l-2 border-amber-600 pl-3 text-xs text-amber-200">
            <p>
              {uncertainPaths.length} whole{" "}
              {uncertainPaths.length === 1 ? "file" : "files"} may include
              earlier or unattributed work.
            </p>
            <label className="flex items-start gap-2">
              <input
                type="checkbox"
                className="mt-0.5"
                checked={acknowledgePriorWork}
                onChange={(event) => {
                  setAcknowledgePriorWork(event.target.checked);
                  setPreparedReview(null);
                }}
                disabled={busy}
                data-testid="proposal-acknowledge-prior"
              />
              <span>
                I reviewed those files and want to include their complete
                proposal contents.
              </span>
            </label>
          </div>
        )}

        <div className="space-y-2">
          <p className="text-[11px] font-medium uppercase tracking-wide text-slate-500">
            Message
          </p>
          <input
            value={subject}
            onChange={(event) => updateDraft({ subject: event.target.value })}
            disabled={!isOpen || busy}
            aria-label="Commit subject"
            className="w-full rounded-md border border-app-border bg-app-surface-muted/50 px-3 py-2 text-sm text-slate-100 focus:outline-none focus:ring-2 focus:ring-blue-500"
            data-testid="proposal-subject"
          />
          <textarea
            value={body}
            onChange={(event) => updateDraft({ body: event.target.value })}
            disabled={!isOpen || busy}
            aria-label="Commit body"
            rows={5}
            className="w-full resize-y rounded-md border border-app-border bg-app-surface-muted/50 px-3 py-2 text-xs text-slate-200 focus:outline-none focus:ring-2 focus:ring-blue-500"
            data-testid="proposal-body"
          />
          {draftOutdated && (
            <p
              className="text-[11px] text-amber-300"
              data-testid="proposal-draft-outdated"
            >
              The proposal changed to r{proposal.revision} while you were
              editing. Your text is kept; saving applies it to r
              {proposal.revision}.
            </p>
          )}
          {dirty && (
            <div className="flex gap-2">
              <button
                type="button"
                className="inline-flex items-center gap-1.5 rounded-md border border-slate-600 px-2.5 py-1 text-xs text-slate-200 hover:bg-app-surface-muted disabled:opacity-60"
                onClick={saveMessage}
                disabled={busy || subject.trim() === ""}
                data-testid="proposal-save"
              >
                {edit.isPending ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <Save className="h-3.5 w-3.5" />
                )}{" "}
                Save edits
              </button>
              <button
                type="button"
                className="inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 text-xs text-app-muted-foreground hover:bg-app-surface-muted"
                onClick={() => setDraft(null)}
                disabled={busy}
              >
                <Undo2 className="h-3.5 w-3.5" /> Discard
              </button>
            </div>
          )}
          <details className="text-xs text-app-muted-foreground">
            <summary className="cursor-pointer">
              Commit trailers &amp; metadata
            </summary>
            <p className="my-2 break-all text-[11px]">
              {proposal.id} · revision {proposal.revision} · {proposal.branch} @{" "}
              {shortOid(proposal.baseHead)} ·{" "}
              {proposal.createdBy?.subject || "unverified creator"}
            </p>
            <ul
              className="mt-2 space-y-1"
              aria-label="Trailers"
              data-testid="proposal-trailers"
            >
              {(proposal.message?.trailers ?? []).map((trailer, index) => {
                const meta = resolutionMeta(trailer.resolution);
                return (
                  <li
                    key={`${trailer.key}-${index}`}
                    className={`max-w-full truncate rounded-md border px-2 py-0.5 font-mono text-[10px] ${meta.className}`}
                    title={`${trailer.key}: ${trailer.value} — ${meta.label}${trailer.detail ? `: ${trailer.detail}` : ""}`}
                  >
                    {trailer.key}: {trailer.value}
                  </li>
                );
              })}
            </ul>
          </details>
          {proposal.issues.length > 0 && (
            <ul className="space-y-0.5 text-[11px]">
              {proposal.issues.map((issue, index) => (
                <li
                  key={`${issue.code}-${index}`}
                  className={
                    issue.severity === IssueSeverity.ERROR
                      ? "text-red-300"
                      : "text-amber-300"
                  }
                >
                  {issue.key}: {issue.message}
                </li>
              ))}
            </ul>
          )}
        </div>

        {(proposal.folds.length > 0 ||
          relatedProposals.length > 0 ||
          proposal.supersededBy) && (
          <details className="text-xs text-app-muted-foreground">
            <summary className="cursor-pointer">
              Sources &amp; related proposals (
              {proposal.folds.length + relatedProposals.length})
            </summary>
            <ul className="mt-2 space-y-2">
              {proposal.folds.map((source) => (
                <li key={source.id}>
                  <button
                    className="text-left text-cyan-300 hover:underline"
                    onClick={() =>
                      onOpenRelated?.(source.id, source.revision || undefined)
                    }
                  >
                    {source.epoch || "Source"} · {source.subject} · r
                    {source.revision || "legacy"}
                  </button>
                  {source.evidence?.gateReceipts.length ? (
                    <p className="mt-1 text-slate-500">
                      {source.evidence.gateReceipts.length} source receipts
                    </p>
                  ) : null}
                </li>
              ))}
              {relatedProposals
                .filter((p) => p.id !== proposal.id)
                .map((p) => (
                  <li key={p.id}>
                    <button
                      className="text-left text-cyan-300 hover:underline"
                      onClick={() => onOpenRelated?.(p.id)}
                    >
                      {p.message?.subject}
                    </button>
                  </li>
                ))}
              {proposal.supersededBy && (
                <li>
                  <button
                    className="text-cyan-300 hover:underline"
                    onClick={() => onOpenRelated?.(proposal.supersededBy)}
                  >
                    View replacement proposal
                  </button>
                </li>
              )}
            </ul>
          </details>
        )}
        <details className="text-xs text-app-muted-foreground">
          <summary className="cursor-pointer">
            Activity &amp; exclusions
          </summary>
          <ul className="mt-2 space-y-2">
            {proposal.events.map((event, index) => (
              <li key={index}>
                {event.action.replace(/_/g, " ")} · r{event.revision}
                <p className="break-words text-slate-500">{event.detail}</p>
              </li>
            ))}
          </ul>
          {proposal.excluded.length > 0 && (
            <details className="mt-3">
              <summary>Left out ({proposal.excluded.length})</summary>
              <ul>
                {proposal.excluded.map((item) => (
                  <li className="mt-1 break-all" key={item.path}>
                    {item.path} — {item.reason.replace(/_/g, " ")}
                  </li>
                ))}
              </ul>
            </details>
          )}
        </details>
        {result && <ApplyResult result={result} />}

        {reviewError && (
          <p
            className="rounded-md border border-red-800/50 bg-red-950/30 px-3 py-2 text-xs text-red-300"
            role="alert"
            data-testid="proposal-error"
          >
            {reviewError}
          </p>
        )}

        {preview && (
          <div
            className="space-y-2 rounded-xl border border-blue-900/70 bg-blue-950/20 p-3 text-xs text-blue-100"
            ref={confirmPanel}
            data-testid="proposal-confirm"
          >
            <h3 ref={confirmHeading} tabIndex={-1} className="flex items-center gap-2 font-semibold">
              <ShieldCheck className="h-4 w-4 text-blue-300" aria-hidden="true" />
              Confirm this exact commit
            </h3>
            <p className="text-blue-200/80">
              Commit the saved proposal version of exactly{" "}
              {proposal.files.length} file
              {proposal.files.length === 1 ? "" : "s"} on{" "}
              {preview.branch || "detached HEAD"} at{" "}
              {shortOid(preview.expectedRevision)} with the message above. You
              are the author. Later working edits stay uncommitted. The approval
              is single-use and expires shortly.
            </p>
            <details className="text-blue-200/80">
              <summary className="cursor-pointer">Commit identity</summary>
              <p className="mt-1 break-all">Subject digest: {preview.subjectDigest}</p>
            </details>
            <label className="flex items-center gap-2 text-amber-200">
              <input
                type="checkbox"
                checked={currentPreparedReview?.skipPrecommit ?? false}
                onChange={(event) => {
                  const skipPrecommit = event.target.checked;
                  setPreparedReview((current) => current && { ...current, skipPrecommit });
                }}
                disabled={apply.isPending}
              />
              Skip pre-commit checks for this commit
            </label>
            <div className="flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
              <button
                type="button"
                className="rounded-lg border border-app-border min-h-11 px-3 py-2 text-slate-300 hover:bg-app-surface-muted"
                onClick={() => setPreparedReview(null)}
                disabled={apply.isPending}
              >
                Cancel
              </button>
              <GuidedCommitButton
                className="inline-flex items-center justify-center gap-1.5 rounded-lg bg-blue-600 min-h-11 px-3 py-2 font-semibold text-white hover:bg-blue-500 disabled:opacity-60"
                onClick={() => void applyWith(preview, currentPreparedReview?.skipPrecommit)}
                blocked={apply.isPending || Boolean(approveBlocker)}
                reason={approveBlocker || "Commit is running"}
                onExplain={() => setGuide("blocked")}
                testId="proposal-authorize"
              >
                {apply.isPending ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <CheckCircle2 className="h-3.5 w-3.5" />
                )}
                {apply.isPending ? "Committing…" : "Authorize & commit"}
              </GuidedCommitButton>
            </div>
          </div>
        )}
      </div>

      {isOpen && !previewOpen && (
        <footer className="space-y-2 border-t border-slate-800 px-3 py-2">
          {confirmingWithdraw && !reloadLatest ? (
            <div className="flex flex-wrap items-center gap-2 text-xs text-slate-300">
              <p>
                Removes this proposal from the inbox. Your code and staged
                changes stay untouched.
              </p>
              <input
                value={closeReason}
                onChange={(event) => setCloseReason(event.target.value)}
                placeholder="Reason (optional)"
                aria-label="Reason for closing proposal"
                className="w-full rounded border border-app-border bg-app-surface px-3 py-2"
              />
              {relatedProposals.some((p) => p.id !== proposal.id) && (
                <select
                  aria-label="Replacement proposal"
                  value={replacementId}
                  onChange={(event) => setReplacementId(event.target.value)}
                  className="w-full rounded border border-app-border bg-app-surface px-3 py-2"
                >
                  <option value="">No replacement</option>
                  {relatedProposals
                    .filter(
                      (p) =>
                        p.id !== proposal.id &&
                        (p.state === ProposalState.OPEN ||
                          p.state === ProposalState.COMMITTED),
                    )
                    .map((p) => (
                      <option key={p.id} value={p.id}>
                        {p.message?.subject || p.id}
                      </option>
                    ))}
                </select>
              )}
              {replacementId && (
                <div className="space-y-2">
                  <p>
                    This links the replacement; it does not combine code. Shared
                    paths may contain different versions.
                  </p>
                  {omittedByReplacement.length > 0 ? (
                    <div>
                      <p>
                        {omittedByReplacement.length}{" "}
                        {omittedByReplacement.length === 1
                          ? "path is"
                          : "paths are"}{" "}
                        absent from the selected replacement. Their code stays
                        in your workspace:
                      </p>
                      <ul className="max-h-32 overflow-y-auto break-all text-xs">
                        {omittedByReplacement.map((file) => (
                          <li key={file.path}>{file.path}</li>
                        ))}
                      </ul>
                    </div>
                  ) : (
                    <p>The replacement includes every path in this proposal.</p>
                  )}
                </div>
              )}

              <button
                type="button"
                className="rounded-md bg-red-700 px-2.5 py-1 font-medium text-white hover:bg-red-600 disabled:opacity-60"
                onClick={() =>
                  runAction(async () => {
                    await withdraw.mutateAsync({
                      id: proposal.id,
                      reason: closeReason,
                      expectedRevision: proposal.revision,
                      replacementId,
                    });
                    setConfirmingWithdraw(false);
                    onBack();
                  })
                }
                disabled={busy}
                data-testid="proposal-withdraw-confirm"
              >
                Close proposal
              </button>
              <button
                type="button"
                className="rounded-md px-2.5 py-1 text-app-muted-foreground hover:bg-app-surface-muted"
                onClick={() => setConfirmingWithdraw(false)}
              >
                Keep
              </button>
            </div>
          ) : (
            <div className="flex flex-col-reverse gap-2 sm:flex-row sm:items-center sm:justify-between">
              {!reloadLatest && (
                <button
                  type="button"
                  className="rounded-full border border-app-border min-h-11 px-4 py-2 text-xs text-slate-300 hover:bg-app-surface-muted disabled:opacity-60"
                  onClick={() => setConfirmingWithdraw(true)}
                  disabled={busy}
                  data-testid="proposal-withdraw"
                >
                  Close proposal
                </button>
              )}
              {reloadLatest ? (
                <Button
                  type="button"
                  variant="primary"
                  size="sm"
                  className="min-h-11 sm:ml-auto"
                  onClick={(event) => {
                    if (busy || reloadingReview) return;
                    reloadFocus.current = document.activeElement === event.currentTarget ? event.currentTarget : null;
                    setConfirmingWithdraw(false);
                    setActionError(null);
                    reloadLatest(ProposalReviewAction.RELOAD_PROPOSAL);
                  }}
                  aria-disabled={busy || reloadingReview}
                  aria-busy={reloadingReview}
                >
                  {reloadingReview ? "Loading latest version…" : "Review latest version"}
                </Button>
              ) : (
                <GuidedCommitButton
                  className="inline-flex items-center justify-center gap-2 rounded-full bg-blue-600 min-h-11 px-4 py-2 text-xs font-semibold text-white shadow-lg shadow-blue-950/40 hover:bg-blue-500 disabled:cursor-not-allowed disabled:opacity-50"
                  onClick={() => void handleApprove()}
                  blocked={busy || Boolean(approveBlocker)}
                  onExplain={() => setGuide("blocked")}
                  reason={
                    busy
                      ? "An action is running"
                      : approveBlocker
                  }
                  testId="proposal-approve"
                >
                  {prepare.isPending || apply.isPending ? (
                    <Loader2 className="h-4 w-4 animate-spin" />
                  ) : (
                    <CheckCircle2 className="h-4 w-4" />
                  )}
                  Review commit
                </GuidedCommitButton>
              )}
            </div>
          )}
          {approveBlocker && (!confirmingWithdraw || reloadLatest) && (
            <p
              className="text-right text-[11px] text-slate-500"
              data-testid="proposal-approve-blocker"
            >
              {approveBlocker}
            </p>
          )}
        </footer>
      )}
      {guide && (
        <ProposalReviewGuidance
          guide={guide}
          error={actionError ?? undefined}
          blocker={effectiveBlocker}
          busy={busy}
          captured={proposal.captured}
          open={isOpen}
          onClose={() => setGuide(null)}
          onUpdateGuide={() => setGuide("update")}
          onUpdate={() =>
            void runAction(async () => {
              await refresh.mutateAsync({
                id: proposal.id,
                expectedRevision: proposal.revision,
              });
              setGuide(null);
            })
          }
          onSave={subject.trim() ? saveMessage : undefined}
          onAcknowledge={() => setAcknowledgePriorWork(true)}
          onCompare={onCompareCurrent}
          onReturn={onReturnToProposal}
          onWorkingChanges={onOpenWorkingChanges}
          onRetry={onRetryReview}
        />
      )}
    </section>
  );
}

function ApplyResult({ result }: { result: ApplyProposalResponse }) {
  if (result.success) {
    return (
      <div
        className="rounded-md border border-emerald-800/60 bg-emerald-950/30 px-3 py-2 text-xs text-emerald-200"
        role="status"
        data-testid="proposal-committed"
      >
        <p className="font-medium">Committed {shortOid(result.commitOid)}</p>
        {result.verificationNotes.map((note) => (
          <p key={note} className="mt-1 text-amber-200">
            {note}
          </p>
        ))}
      </div>
    );
  }
  const refusal = result.refusal;
  const precommit = result.precommit;
  return (
    <div
      className="space-y-1 rounded-md border border-red-800/50 bg-red-950/30 px-3 py-2 text-xs text-red-300"
      role="alert"
      data-testid="proposal-refused"
    >
      {result.commitOid && (
        <p className="font-medium text-amber-200">
          Inspect commit {shortOid(result.commitOid)} and destination history
          before retrying.
        </p>
      )}
      <p className="font-medium">
        {refusal
          ? `Not committed: ${refusal.code.replace(/_/g, " ")}`
          : "Commit failed"}
      </p>
      {refusal?.detail && <p>{refusal.detail}</p>}
      {refusal && refusal.paths.length > 0 && (
        <ul className="font-mono text-[11px]">
          {refusal.paths.map((path) => (
            <li key={path} className="break-all">
              {path}
            </li>
          ))}
        </ul>
      )}
      {result.error && <p className="break-words">{result.error}</p>}
      {precommit && precommit.status !== "passed" && (
        <pre className="max-h-32 overflow-auto whitespace-pre-wrap rounded bg-app-background/50 p-2 text-[11px] text-red-200">
          {[precommit.summary, precommit.stderr, precommit.stdout]
            .filter(Boolean)
            .join("\n")}
        </pre>
      )}
    </div>
  );
}
