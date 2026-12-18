/**
 * DecisionStreamView — Cross-item question stepper for Command Post.
 *
 * Aggregates pending questions from all backlog items into a single
 * "half asleep" flow: one question at a time, keyboard-driven, with
 * per-item context headers and snooze support.
 *
 * Mobile-first: 44px touch targets, safe-area-inset-bottom padding,
 * collapsible context panel, and maximized vertical content space.
 */
import { useState, useCallback, useRef } from "react";
import { ChevronLeft, ChevronRight, Loader2, SkipForward, Moon, CheckCircle2, Menu } from "lucide-react";
import { cn } from "../../lib";
import { selectors } from "../../consts/selectors";
import { BACKLOG_KIND_ICONS, BACKLOG_KIND_LABELS } from "../../types";
import type { CrossItemQuestion } from "../../lib/command-post-utils";
import { ReviewQuestionView, WorkshopQuestionView } from "../backlog/question-renderers";
import { useDecisionStreamLogic } from "../../hooks/useDecisionStreamLogic";
import { ScenarioNavigatorPopover } from "./ScenarioNavigatorPopover";
import { ProgressFill } from "../ui/progress-fill";
import type { DecisionStreamResults } from "../../hooks/useDecisionStreamLogic";

export type { DecisionStreamResults };

export interface DecisionStreamViewProps {
  questions: CrossItemQuestion[];
  onComplete: (results: DecisionStreamResults) => void;
  /** Legacy keyboard-dismiss callback; the header deliberately has no back control. */
  onBack?: () => void;
  onOpenSidebar?: () => void;
  onSnoozeItem: (key: string) => void;
  /** Navigate to a backlog item's detail page. */
  onOpenItem?: (kind: string, name: string) => void;
  onQueueComplete?: () => void;
  finalActionLabel?: string;
  currentQuestionId?: string | null;
  onCurrentQuestionChange?: (id: string | null) => void;
  /**
   * Rendered inside the decision drawer's shell, which already shows the
   * entity title and the queue counter. Suppresses this view's own header so
   * the operator sees one title and one position, not two.
   */
  embedded?: boolean;
}

// ---------------------------------------------------------------------------
// Component
// ---------------------------------------------------------------------------

export function DecisionStreamView({
  questions,
  onComplete,
  onBack,
  onOpenSidebar,
  onSnoozeItem,
  onOpenItem,
  onQueueComplete,
  finalActionLabel,
  currentQuestionId,
  onCurrentQuestionChange,
  embedded = false,
}: DecisionStreamViewProps) {
  // Navigator state
  const [navigatorOpen, setNavigatorOpen] = useState(false);
  const navigatorOpenRef = useRef(false);
  const toggleNavigator = useCallback(() => {
    setNavigatorOpen((prev) => {
      const next = !prev;
      navigatorOpenRef.current = next;
      return next;
    });
  }, []);

  const {
    phase,
    completionResults,
    current,
    answer,
    total,
    safeIndex,
    savingId,
    saveError,
    containerRef,
    updateAnswer,
    advance,
    goBack,
    skip,
    snoozeParent,
    parentGroups,
    jumpToParent,
    snoozeSpecificParent,
    localAnswers,
    skippedIds,
    onComplete: finishDecisionStream,
  } = useDecisionStreamLogic({ questions, onComplete, onBack: onBack ?? (() => undefined), onSnoozeItem, navigatorOpenRef, toggleNavigator, onQueueComplete, currentQuestionId, onCurrentQuestionChange });

  // ---------------------------------------------------------------------------
  // Completing phase
  // ---------------------------------------------------------------------------

  if (phase === "completing") {
    return (
      <div className="flex h-full items-center justify-center">
        <div className="flex flex-col items-center gap-3 text-app-muted-foreground">
          <Loader2 className="h-6 w-6 animate-spin text-cyan-400" />
          <p className="text-sm">Saving answers...</p>
        </div>
      </div>
    );
  }

  if (phase === "complete" && completionResults) {
    return (
      <div className="flex h-full items-center justify-center overflow-y-auto px-4 py-6">
        <div className="w-full max-w-2xl space-y-4 rounded-lg border border-slate-800 bg-slate-900/60 p-5">
          <div className="flex items-start gap-3">
            <CheckCircle2 className="mt-0.5 h-6 w-6 shrink-0 text-emerald-400" />
            <div>
              <h3 className="text-base font-semibold text-slate-100">Decision stream complete</h3>
              <p className="mt-1 text-sm text-app-muted-foreground">
                Saved {completionResults.answeredCount} answer{completionResults.answeredCount === 1 ? "" : "s"}.
                {completionResults.skippedCount > 0 ? ` Skipped ${completionResults.skippedCount}.` : ""}
                {completionResults.snoozedCount > 0 ? ` Snoozed ${completionResults.snoozedCount} item${completionResults.snoozedCount === 1 ? "" : "s"}.` : ""}
              </p>
            </div>
          </div>

          <div className="rounded-lg border border-slate-800 bg-slate-950/50 px-3 py-2.5 text-sm text-app-muted-foreground">
            Plan Workshop owns current planning questions and follow-up review. Historical workshop questions remain read-only.
          </div>

          <div className="flex flex-wrap items-center justify-end gap-2">
            <button
              type="button"
              onClick={() => finishDecisionStream(completionResults)}
              className="inline-flex min-h-[40px] items-center justify-center rounded border border-slate-700 px-3 py-2 text-sm text-slate-300 hover:bg-app-surface-muted"
            >
              Back to Command Post
            </button>
          </div>
        </div>
      </div>
    );
  }

  // ---------------------------------------------------------------------------
  // Empty state
  // ---------------------------------------------------------------------------

  if (total === 0) {
    return (
      <div className="flex h-full flex-col items-center justify-center gap-4">
        <CheckCircle2 className="h-10 w-10 text-emerald-400" />
        <p className="text-sm text-slate-300">No pending questions</p>
      </div>
    );
  }

  if (!current) return null;

  const isSaving = savingId === current.question.id;
  const isFirst = safeIndex === 0;
  const isLast = safeIndex === total - 1;
  const KindIcon = BACKLOG_KIND_ICONS[current.parentKind];

  return (
    <div ref={containerRef} className="flex h-full flex-col" data-testid={selectors.commandPost.decisionStream.container}>
      {/* Header keeps the decision identity visible and navigates to its full detail page. */}
      {!embedded && (
      <div
        className="relative z-[70] flex shrink-0 items-center gap-2 border-b border-slate-700/50 bg-slate-950 px-3"
        data-testid={selectors.commandPost.decisionStream.header}
      >
        {onOpenSidebar && (
          <button
            type="button"
            onClick={onOpenSidebar}
            className="flex min-h-[44px] shrink-0 items-center rounded-lg p-2 text-app-muted-foreground transition-colors hover:bg-app-surface-muted hover:text-slate-200 active:bg-slate-700"
            aria-label="Open sidebar"
            data-testid="page-sidebar-button"
          >
            <Menu className="h-4 w-4" />
          </button>
        )}
        {/* Kind icon + title (center, truncated) */}
        <div className="flex min-w-0 flex-1 items-center gap-1.5 overflow-hidden">
          <KindIcon className="h-4 w-4 shrink-0 text-slate-500" aria-label={BACKLOG_KIND_LABELS[current.parentKind]} />
          <button type="button" onClick={() => onOpenItem?.(current.parentKind, current.parentName)} className="truncate text-left text-sm font-medium text-cyan-300 hover:text-cyan-200 hover:underline" data-testid={selectors.commandPost.decisionStream.openItemLink}>
            {current.parentTitle}
          </button>
        </div>

        {/* Counter + navigator */}
        <div className="relative flex shrink-0 items-center gap-1">
          <button
            type="button"
            onClick={toggleNavigator}
            className="rounded px-1.5 py-0.5 text-xs tabular-nums text-slate-500 transition-colors hover:bg-app-surface-muted hover:text-slate-300"
            title="Scenario navigator (G)"
            data-testid={selectors.commandPost.decisionStream.navigatorButton}
          >
            <span data-testid={selectors.commandPost.decisionStream.counter}>
              {safeIndex + 1}/{total}
            </span>
          </button>
          <ScenarioNavigatorPopover
            isOpen={navigatorOpen}
            onClose={() => {
              setNavigatorOpen(false);
              navigatorOpenRef.current = false;
            }}
            parentGroups={parentGroups}
            currentParentKey={current ? `${current.parentKind}/${current.parentName}` : ""}
            localAnswers={localAnswers}
            skippedIds={skippedIds}
            onJumpTo={jumpToParent}
            onSnoozeParent={snoozeSpecificParent}
          />
        </div>
      </div>
      )}

      {/* Embedded, the drawer's header owns the entity title and queue
          position; this states only where we are inside this entry, and only
          when there is more than one question to be inside of. */}
      {embedded && total > 1 && (
        <p className="shrink-0 border-b border-slate-800 px-3 py-1.5 text-xs text-slate-500" data-testid="ds-sub-position">
          Question {safeIndex + 1} of {total} for this item
        </p>
      )}

      {/* Question content */}
      <div
        className="flex-1 overflow-y-auto px-3 py-2"
        data-testid={selectors.commandPost.decisionStream.questionArea}
      >
        <div className="mx-auto max-w-2xl">
          {/* Workshop and review questions carry different fields: a workshop
              question has topic/text/options, a review question has
              title/description. Rendering every question through the review
              view left workshop questions showing only their id — no text, no
              options, and no way to answer. */}
          {current.question.source === "workshop" ? (
            <WorkshopQuestionView
              question={current.question}
              answer={answer}
              disabled={isSaving}
              onUpdate={(patch) => updateAnswer(current.question.id, patch)}
            />
          ) : (
            <ReviewQuestionView
              question={current.question}
              answer={answer}
              disabled={isSaving}
              onUpdate={(patch) => updateAnswer(current.question.id, patch)}
            />
          )}
          {saveError && (
            <p className="mt-2 text-[10px] text-red-400">{saveError}</p>
          )}

          {/* Embedded, the drawer owns the queue footer. Within-entry movement
              becomes an affirmative control here, and every label says
              "question" so it can never be read as moving the queue. */}
          {embedded && (
            <div className="mt-4 flex flex-wrap items-center gap-2" data-testid="ds-embedded-question-actions">
              <button
                type="button"
                disabled={isSaving}
                onClick={advance}
                className="inline-flex min-h-[40px] items-center gap-1 rounded-lg bg-cyan-600 px-3 py-2 text-sm font-medium text-white transition-colors hover:bg-cyan-500 disabled:opacity-50"
              >
                {isSaving ? <Loader2 className="h-4 w-4 animate-spin" /> : null}
                {isSaving ? "Saving…" : isLast ? "Save answer" : "Save & next question"}
              </button>
              {!isFirst && (
                <button type="button" onClick={goBack} className="inline-flex min-h-[40px] items-center gap-1 rounded-lg border border-slate-700 px-3 py-2 text-xs text-slate-300 transition-colors hover:bg-app-surface-muted">
                  <ChevronLeft className="h-4 w-4" />Previous question
                </button>
              )}
              {!isLast && (
                <button type="button" onClick={skip} className="inline-flex min-h-[40px] items-center gap-1 rounded-lg border border-slate-700 px-3 py-2 text-xs text-app-muted-foreground transition-colors hover:bg-app-surface-muted">
                  <SkipForward className="h-4 w-4" />Skip question
                </button>
              )}
            </div>
          )}
        </div>
      </div>

      {/* Thin progress bar */}
      <div className="h-[3px] bg-app-surface-muted" data-testid={selectors.commandPost.decisionStream.progressBar}>
        <ProgressFill value={((safeIndex + 1) / total) * 100} className="h-full duration-300" fillClassName="text-cyan-500/40" />
      </div>

      {/* Navigation row — 44px touch targets + safe area bottom.
          Suppressed when embedded: the decision drawer already renders a
          queue-level Previous/Snooze/Skip footer, and two bars with identical
          labels but different scopes is how a "Skip" that moved the whole
          queue entry got mistaken for one that moved a question. */}
      {!embedded && (
      <div
        className="border-t border-slate-700/50 px-3 py-2 pb-[calc(0.75rem+env(safe-area-inset-bottom))]"
        data-testid={selectors.commandPost.decisionStream.navBar}
      >
        <div className="mx-auto flex max-w-2xl items-center justify-between">
          <button
            type="button"
            disabled={isFirst}
            onClick={goBack}
            className={cn(
              "flex min-h-[44px] items-center gap-1 rounded-lg px-4 py-2.5 text-sm font-medium text-app-muted-foreground transition-colors hover:bg-app-surface-muted hover:text-slate-200 active:bg-slate-700",
              isFirst && "opacity-30 cursor-not-allowed",
            )}
            data-testid={selectors.commandPost.decisionStream.navBack}
          >
            <ChevronLeft className="h-4 w-4" />
            Back
          </button>

          <div className="flex items-center gap-1">
            <button
              type="button"
              onClick={skip}
              className="flex min-h-[44px] items-center gap-1 rounded-lg px-3 py-2 text-xs text-slate-500 transition-colors hover:bg-app-surface-muted hover:text-slate-300 active:bg-slate-700"
              data-testid={selectors.commandPost.decisionStream.navSkip}
            >
              <SkipForward className="h-4 w-4" />
              Skip
            </button>
            <button
              type="button"
              onClick={snoozeParent}
              className="flex min-h-[44px] items-center gap-1 rounded-lg px-3 py-2 text-xs text-slate-500 transition-colors hover:bg-app-surface-muted hover:text-amber-400 active:bg-slate-700"
              title="Snooze this item (S)"
              data-testid={selectors.commandPost.decisionStream.navSnooze}
            >
              <Moon className="h-4 w-4" />
              Snooze
            </button>
          </div>

          <button
            type="button"
            disabled={isSaving}
            onClick={advance}
            className={cn(
              "flex min-h-[44px] items-center gap-1 rounded-lg px-4 py-2.5 text-sm font-medium text-app-muted-foreground transition-colors hover:bg-app-surface-muted hover:text-slate-200 active:bg-slate-700",
              isSaving && "opacity-50 cursor-not-allowed",
            )}
            data-testid={selectors.commandPost.decisionStream.navNext}
          >
            {isSaving ? (
              <Loader2 className="h-4 w-4 animate-spin" />
            ) : (
              <>
                {isLast ? (finalActionLabel ?? "Done") : "Next"}
                <ChevronRight className="h-4 w-4" />
              </>
            )}
          </button>
        </div>
      </div>
      )}
    </div>
  );
}
