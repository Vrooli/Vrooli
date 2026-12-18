import { Code, ConnectError } from "@connectrpc/connect";
import { OverlayActionBar, type OverlayActionList, type OverlayPrimaryAction } from "@vrooli/react-component-library/OverlayActionBar/1";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { ArrowRight, Check, Info, Undo2 } from "lucide-react";
import { useEffect, useId, useRef, useState } from "react";
import { previewPlanUndo, undoPlanSwap, type PlanUndoPreview } from "../../api/planning";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { formatNumber } from "../../i18n/format";
import { formatLongDate, mealSlotLabel, shoppingFacts } from "./weekCopy";
import "./swap-undo.css";

const copy = strings.swapUndo;

type SwapUndoProps = {
  workspaceId: string;
  undoId: string;
  onUndone: () => void | Promise<void>;
  onReviewLatest?: () => void;
};

type Review = Awaited<ReturnType<typeof previewPlanUndo>>;
type UndoState =
  | { kind: "closed" | "loading" | "undone" | "refreshFailed" }
  | { kind: "review" | "applying"; review: Review }
  | { kind: "issue"; reason: "conflict" | "stale" | "previewFailed" | "applyFailed" };

export function SwapUndo(props: SwapUndoProps) {
  return <SwapUndoReview key={JSON.stringify([props.workspaceId, props.undoId])} {...props} />;
}

function SwapUndoReview({ workspaceId, undoId, onUndone, onReviewLatest }: SwapUndoProps) {
  const { t } = useTranslation();
  const [state, setState] = useState<UndoState>({ kind: "closed" });
  const request = useRef(0);
  const committing = useRef(false);
  const heading = useRef<HTMLSpanElement>(null);
  const returnFocus = useRef<HTMLElement | null>(null);
  const finished = state.kind === "undone" || state.kind === "refreshFailed";
  const open = state.kind !== "closed" && !finished;

  useEffect(() => () => { request.current++; }, []);
  useEffect(() => {
    if (finished) returnFocus.current?.focus();
  }, [finished]);

  function close() {
    if (committing.current) return;
    request.current++;
    setState({ kind: "closed" });
  }

  async function loadPreview() {
    const operation = ++request.current;
    heading.current?.focus();
    setState({ kind: "loading" });
    try {
      const review = await previewPlanUndo({ workspaceId, undoId });
      if (operation === request.current) setState({ kind: "review", review });
    } catch (error) {
      if (operation === request.current) {
        setState({ kind: "issue", reason: isConflict(error) ? "conflict" : "previewFailed" });
      }
    }
  }

  async function apply(reviewToken: string) {
    if (state.kind !== "review" || committing.current) return;
    const operation = ++request.current;
    committing.current = true;
    setState({ kind: "applying", review: state.review });
    try {
      await undoPlanSwap({ workspaceId, undoId, reviewToken });
    } catch (error) {
      if (operation === request.current) {
        heading.current?.focus();
        setState({ kind: "issue", reason: isConflict(error) ? "stale" : "applyFailed" });
      }
      return;
    } finally {
      committing.current = false;
    }

    if (operation !== request.current) return;
    setState({ kind: "undone" });
    try {
      await onUndone();
    } catch {
      if (operation === request.current) setState({ kind: "refreshFailed" });
    }
  }

  const applying = state.kind === "applying";
  const issue = state.kind === "issue" ? state.reason : undefined;
  const latest = issue && onReviewLatest && (issue === "conflict" || issue === "stale" || issue === "applyFailed") ? onReviewLatest : undefined;
  const preview = state.kind === "review" || state.kind === "applying" ? state.review.preview : undefined;
  const hasConfirm = state.kind === "review" || state.kind === "applying";
  const canRefresh = Boolean(issue && (issue !== "conflict" || !latest));
  const confirmToken = hasConfirm ? state.review.reviewToken : undefined;
  const primaryAction: OverlayPrimaryAction = confirmToken !== undefined
    ? { id: "confirm-undo", label: t(applying ? strings.actions.applying : copy.confirm), onSelect: () => { void apply(confirmToken); }, disabled: applying, primary: true }
    : canRefresh
      ? { id: "refresh-preview", label: t(copy.refreshPreview), onSelect: () => { void loadPreview(); }, primary: true }
      : latest
        ? { id: "review-latest", label: t(copy.reviewLatest), onSelect: () => { close(); latest(); }, primary: true }
        : { id: "keep-plan", label: t(strings.actions.keepPlan), onSelect: close, disabled: applying, primary: true };
  const actions = [
    primaryAction,
    ...(primaryAction.id !== "keep-plan" ? [
      { id: "keep-plan", label: t(strings.actions.keepPlan), onSelect: close, disabled: applying },
    ] : []),
    ...(latest && primaryAction.id !== "review-latest" ? [
      { id: "review-latest", label: t(copy.reviewLatest), onSelect: () => { close(); latest(); } },
    ] : []),
    ...(canRefresh && primaryAction.id !== "refresh-preview" ? [
      { id: "refresh-preview", label: t(copy.refreshPreview), onSelect: () => { void loadPreview(); } },
    ] : []),
  ] as unknown as OverlayActionList;

  return <>
    {finished
      ? <p ref={(element) => { returnFocus.current = element; }} tabIndex={-1} role="status" className="swap-undo-status">
        <Check aria-hidden="true" /> {t(copy.done)}
        {state.kind === "refreshFailed" && <span>{t(copy.refreshFailed)}</span>}
      </p>
      : <button ref={(element) => { returnFocus.current = element; }} type="button" className="week-quiet-button swap-undo-trigger" aria-haspopup="dialog" onClick={() => void loadPreview()}>
        <Undo2 aria-hidden="true" />{t(copy.trigger)}
      </button>}
    <ResponsiveDialog
      open={open}
      title={<span ref={heading} tabIndex={-1}>{t(copy.title)}</span>}
      ariaLabel={t(copy.title)}
      closeLabel={t(strings.actions.cancel)}
      initialFocusRef={heading}
      returnFocusRef={returnFocus}
      onClose={close}
      size="lg"
      contentPadding="comfortable"
      panelClassName="swap-undo-dialog"
      footer={<OverlayActionBar className="swap-undo-actions" label={t(copy.title)} actions={actions} />}
    >
      {state.kind === "loading" && <p role="status" className="swap-undo-description">{t(copy.loading)}</p>}
      {issue && <div className="swap-undo-issue" role="alert"><Info aria-hidden="true" /><p>{t(copy[issue])}</p></div>}
      {preview && <UndoComparison preview={preview} />}
    </ResponsiveDialog>
  </>;
}

function isConflict(error: unknown) {
  return error instanceof ConnectError && (error.code === Code.Aborted || error.code === Code.FailedPrecondition || error.code === Code.NotFound);
}

function UndoComparison({ preview }: { preview: PlanUndoPreview }) {
  const { t } = useTranslation();
  const mealsHeading = useId();
  const groceryHeading = useId();
  const week = strings.week;
  function describeMeal(name: string, unresolved?: boolean, portions?: string, residual?: string) {
    return <>
      {name || t(unresolved ? copy.unresolved : week.unassigned)}
      {portions && <small>{t(Number(portions) === 1 ? week.portionOne : week.portionOther, { amount: portions })}</small>}
      {residual && <small>{t(strings.preparedShortfall.unresolvedCount, { amount: residual })}</small>}
    </>;
  }

  return <div className="swap-undo-comparison">
    <section aria-labelledby={mealsHeading}>
      <h3 id={mealsHeading}>{t(copy.meals)}</h3>
      <p className="swap-undo-description">{t(copy.scope, { count: preview.changes.length, amount: formatNumber(preview.changes.length) })}</p>
      <ul className="swap-undo-meals">
        {preview.changes.map(({ date, slotName, beforeName, afterName, beforeUnresolved, afterUnresolved,
          beforePortions, afterPortions, beforeResidual, afterResidual }) => <li key={JSON.stringify([date, slotName])}>
          <strong>{t(copy.slot, { date: formatLongDate(date), slot: mealSlotLabel(slotName) })}</strong>
          <div className="swap-undo-pair">
            <dl><dt>{t(copy.current)}</dt><dd>{describeMeal(beforeName, beforeUnresolved, beforePortions, beforeResidual)}</dd></dl>
            <ArrowRight aria-hidden="true" />
            <dl className="swap-undo-restored"><dt>{t(copy.restored)}</dt><dd>{describeMeal(afterName, afterUnresolved, afterPortions, afterResidual)}</dd></dl>
          </div>
        </li>)}
      </ul>
    </section>
    <section className="swap-undo-groceries" aria-labelledby={groceryHeading}>
      <h3 id={groceryHeading}>{t(copy.groceries)}</h3>
      {preview.shoppingChanges.length ? <ul className="week-swap-facts">{preview.shoppingChanges.map(({ key, before, after }) => {
        const line = after ?? before;
        if (!line) return null;
        return <li key={key}>
          <strong>{t(copy.shoppingItem, { action: t(before && after ? week.shoppingChanged : after ? week.shoppingAdded : week.shoppingRemoved), label: line.label })}</strong>
          {before && <p>{t(copy.currentShopping, { facts: t(week.shoppingLine, shoppingFacts(before)) })}</p>}
          {after && <p>{t(copy.restoredShopping, { facts: t(week.shoppingLine, shoppingFacts(after)) })}</p>}
        </li>;
      })}</ul> : <p className="swap-undo-description">{t(copy.noGroceries)}</p>}
    </section>
  </div>;
}
