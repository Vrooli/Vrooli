import { Code, ConnectError } from "@connectrpc/connect";
import { OverlayActionBar } from "@vrooli/react-component-library/OverlayActionBar/1";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { ArrowRight, CookingPot, TriangleAlert } from "lucide-react";
import { useCallback, useEffect, useRef, useState, type RefObject } from "react";
import { Link, useLocation } from "react-router-dom";
import {
  applyPlan, exploreRecipes, getPreparedCoverage, previewPreparedRepair,
  type ExploreRecipe, type PlanDraft, type PreparedCoverageGroup, type PreparedReservation, type PrepSlot,
} from "../../api/planning";
import { strings } from "../../consts/strings";
import { selectors } from "../../consts/selectors";
import { useTranslation } from "../../i18n";
import { formatNumber } from "../../i18n/format";
import { leftoverReviewPath, preparedResidualAmount } from "../../lib/prepLinks";
import { SwapNutrition } from "../nutrition/CoverageTable";
import { PrepImpact } from "./WeekPrep";
import { WeekMealPicker } from "./WeekMealPicker";
import { formatShortDate, mealSlotLabel, shoppingFacts } from "./weekCopy";
import "./preparedShortfall.css";

const copy = strings.preparedShortfall;
const week = strings.week;
const panelId = "prepared-shortfall";
const amountText = (value: string) => formatNumber(Number(value || "0"), { maximumFractionDigits: 12 });
const slotKey = ({ date, slotName }: PrepSlot) => `${date}:${slotName}`;
const slotTitle = ({ date, slotName }: PrepSlot) => `${formatShortDate(date)} · ${mealSlotLabel(slotName)}`;
const sameSlot = (left: PrepSlot, right: PrepSlot) => slotKey(left) === slotKey(right);
type Repair = "reduce" | "replace" | "unresolved";
type Selection = { group: PreparedCoverageGroup; row: PreparedReservation };
type Coverage = Awaited<ReturnType<typeof getPreparedCoverage>>;
type Preview = Awaited<ReturnType<typeof previewPreparedRepair>>;

export function PreparedShortfall({ workspaceId, fromDate, toDate, draft, disabled, onRefresh, onSelectMeal }: {
  workspaceId: string;
  fromDate: string;
  toDate: string;
  draft: PlanDraft;
  disabled: boolean;
  onRefresh: () => Promise<void>;
  onSelectMeal: (meal: PrepSlot) => void;
}) {
  const { t } = useTranslation();
  const location = useLocation();
  const returnPath = `${location.pathname}${location.search}#${panelId}`;
  const followsCook = location.hash === `#${panelId}`;
  const [coverage, setCoverage] = useState<Coverage>();
  const [loadFailed, setLoadFailed] = useState(false);
  const [target, setTarget] = useState<Selection>();
  const [applied, setApplied] = useState<PrepSlot>();
  const [refresh, setRefresh] = useState(0);
  const panel = useRef<HTMLElement>(null);
  const repairTrigger = useRef<HTMLElement | null>(null);
  const focused = useRef(false);
  const groups = (coverage?.groups ?? []).filter((group) => group.reservations.some((row) =>
    Number(row.shortfall) > 0 || (group.batchIds.length > 0 && row.state === "unknown") || preparedResidualAmount(draft, row.meal)));
  const planChanged = Boolean((groups.length || followsCook) && coverage && coverage.revision !== draft.currentRevision);
  const needsAttention = groups.some((group) => group.reservations.some((row) => Number(row.shortfall) > 0 || row.state === "unknown"));

  useEffect(() => {
    let current = true;
    void getPreparedCoverage({ workspaceId, fromDate, toDate }, { fresh: true }).then((result) => {
      if (!current) return;
      setCoverage(result);
      setLoadFailed(false);
    }).catch(() => {
      if (!current) return;
      setCoverage(undefined);
      setLoadFailed(true);
    });
    return () => { current = false; };
  }, [workspaceId, fromDate, toDate, draft.currentRevision, refresh]);

  useEffect(() => {
    if (followsCook && groups.length && !focused.current) {
      focused.current = true;
      panel.current?.focus();
    }
    if (!followsCook) focused.current = false;
  }, [followsCook, groups.length]);

  const close = useCallback(() => setTarget(undefined), []);
  async function reload() {
    try {
      await onRefresh();
      setRefresh((value) => value + 1);
    } catch {
      setCoverage(undefined);
      setLoadFailed(true);
    }
  }

  async function finish(meal: PrepSlot) {
    setApplied(meal);
    setTarget(undefined);
    setCoverage(undefined);
    await reload();
    requestAnimationFrame(() => panel.current?.focus());
  }

  if (!groups.length && !loadFailed && !planChanged && !applied) return null;

  return <section className="prepared-shortfall" id={panelId} data-testid={selectors.weekActions.preparedShortfall} tabIndex={-1} ref={panel} aria-labelledby="prepared-shortfall-title">
    <div className="prepared-shortfall-heading">
      {needsAttention ? <TriangleAlert aria-hidden="true" /> : <CookingPot aria-hidden="true" />}
      <h2 id="prepared-shortfall-title">{t(needsAttention ? copy.heading : copy.reservations)}</h2>
    </div>
    {applied && <p className="prepared-shortfall-status" role="status">{t(copy.saved, { meal: slotTitle(applied) })}</p>}
    {(loadFailed || planChanged) && <div className="prepared-shortfall-status">
      <p role="alert">{t(planChanged ? copy.stale : copy.readFailed)}</p>
      <button type="button" className="week-quiet-button" onClick={() => void reload()}>{t(week.reviewLatest)}</button>
    </div>}
    {groups.map((group) => <article className="prepared-shortfall-group" key={slotKey(group.source)}>
      <div className="prepared-shortfall-donor">
        <h3>{group.recipeName}</h3>
        <p>{group.actual && Number.isFinite(Number(group.actual))
          ? t(copy.donor, { meal: slotTitle(group.source), actual: amountText(group.actual), planned: amountText(group.planned), unit: group.unit })
          : t(copy.unknownDonor, { meal: slotTitle(group.source) })}</p>
        <Link to={leftoverReviewPath(group.source, returnPath, workspaceId)}>{t(copy.reviewBatch)} <ArrowRight aria-hidden="true" size={15} /></Link>
      </div>
      <ul className="prepared-shortfall-rows">
        {group.reservations.map((row) => {
          const residual = preparedResidualAmount(draft, row.meal);
          const short = Number(row.shortfall) > 0;
          return <li key={slotKey(row.meal)}>
            <div>
              <strong>{slotTitle(row.meal)}{row.locked && <small>{t(week.locked)}</small>}</strong>
              <p>{row.state === "unknown" ? t(copy.unknownCoverage) : t(copy.coverage, { covered: amountText(row.covered), planned: amountText(row.planned) })}
                {Number(row.taken) > 0 && <> · {t(copy.served, { amount: amountText(row.taken) })}</>}
                {short && <> · <span className="prepared-shortfall-warning">{t(copy.short, { amount: amountText(row.shortfall) })}</span></>}
                {residual && <> · <span className="prepared-shortfall-warning">{t(copy.unresolvedCount, { amount: amountText(residual) })}</span></>}
              </p>
            </div>
            {short && row.canRepair
              ? <button type="button" className="week-primary-button" disabled={disabled || planChanged}
                data-testid={selectors.weekActions.preparedRepairButton}
                aria-label={t(copy.reviewNamed, { meal: slotTitle(row.meal) })}
                onClick={(event) => { repairTrigger.current = event.currentTarget; onSelectMeal(row.meal); setTarget({ group, row }); }}>{t(copy.review)}</button>
              : !short && !sameSlot(group.source, row.meal)
                ? Number(row.covered) > Number(row.taken) && <Link to={leftoverReviewPath(row.meal, returnPath, workspaceId)}>{t(copy.reviewPortion)}</Link>
                : null}
          </li>;
        })}
      </ul>
    </article>)}
    {target && coverage && <RepairDialog workspaceId={workspaceId} revision={coverage.revision} target={target} onClose={close} returnFocusRef={repairTrigger}
      onApplied={() => void finish(target.row.meal)} onReload={reload} />}
  </section>;
}

function RepairDialog({ workspaceId, revision, target, onClose, returnFocusRef, onApplied, onReload }: {
  workspaceId: string; revision: bigint; target: Selection; onClose: () => void; returnFocusRef: RefObject<HTMLElement | null>; onApplied: () => void; onReload: () => Promise<void>;
}) {
  const { t } = useTranslation();
  const { group, row } = target;
  const [action, setAction] = useState<Repair>();
  const [replacementId, setReplacementId] = useState("");
  const [choices, setChoices] = useState<ExploreRecipe[]>();
  const [choicesFailed, setChoicesFailed] = useState(false);
  const [choiceAttempt, setChoiceAttempt] = useState(0);
  const [preview, setPreview] = useState<Preview>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [stale, setStale] = useState(false);
  const writing = useRef(false);
  const active = useRef(true);
  const heading = useRef<HTMLHeadingElement>(null);
  const suggested = choices?.filter((item) => item.recipeId !== group.recipeId) ?? [];
  const replacement = suggested.find((item) => item.recipeId === replacementId);
  const selectingReplacement = action === "replace" && !preview;

  useEffect(() => {
    active.current = true;
    return () => { active.current = false; };
  }, []);

  useEffect(() => {
    if (!selectingReplacement) return;
    let current = true;
    void exploreRecipes(workspaceId, row.meal.date, row.meal.slotName).then((result) => {
      if (current) setChoices(result.candidates);
    }).catch(() => { if (current) setChoicesFailed(true); });
    return () => { current = false; };
  }, [selectingReplacement, workspaceId, row.meal.date, row.meal.slotName, choiceAttempt]);

  const dismiss = useCallback(() => {
    if (writing.current) return;
    onClose();
    requestAnimationFrame(() => returnFocusRef.current?.focus());
  }, [onClose, returnFocusRef]);
  useEffect(() => { if (preview) heading.current?.focus(); }, [preview]);

  async function proceed() {
    if (writing.current || busy || !action) return;
    setError("");
    setBusy(true);
    try {
      if (preview) {
        writing.current = true;
        await applyPlan({ workspaceId, expectedRevision: preview.revision, draft: preview.preview.draft });
        onApplied();
      } else {
        const result = await previewPreparedRepair({ workspaceId, expectedRevision: revision, source: group.source, meal: row.meal, action,
          ...(action === "replace" && replacement && { replacementRecipeId: replacement.recipeId, replacementRecipeRevision: replacement.recipeRevision }),
        });
        if (active.current) setPreview(result);
      }
    } catch (err) {
      if (!active.current) return;
      const changed = err instanceof ConnectError && [Code.Aborted, Code.FailedPrecondition].includes(err.code);
      setStale(changed);
      setError(t(changed ? copy.stale : preview ? copy.applyFailed : copy.previewFailed));
    } finally {
      writing.current = false;
      if (active.current) setBusy(false);
    }
  }

  const options = [
    { value: "reduce", label: copy.reduce, description: copy.reduceHelp, enabled: Number(row.covered) > 0 },
    { value: "replace", label: copy.replace, description: copy.replaceHelp, enabled: true },
    { value: "unresolved", label: copy.leaveOpen, description: copy.leaveOpenHelp, enabled: true },
  ] as const;

  const title = t(preview ? copy.reviewChanges : copy.chooseRepair);
  return <ResponsiveDialog open onClose={dismiss} title={<span tabIndex={-1} ref={heading}>{title}</span>} ariaLabel={title}
    closeLabel={t(strings.actions.cancel)} testId={selectors.weekActions.preparedRepairDialog}
    returnFocusRef={returnFocusRef}
    panelClassName="week-swap-dialog prepared-repair-dialog" contentClassName="week-swap-dialog-content"
    footer={<OverlayActionBar className="week-swap-action-bar" label={title} actions={[
      { id: "review-prepared-repair", testId: selectors.weekActions.preparedRepairPreview, label: t(busy ? week.saving : stale ? week.reviewLatest : preview ? week.applySwap : copy.preview),
        onSelect: () => { if (stale) { onClose(); void onReload(); } else void proceed(); },
        disabled: busy || (!stale && (!action || (action === "replace" && !replacement))), primary: true },
      { id: "keep-prepared-plan", label: t(preview && !stale ? copy.changeChoice : strings.actions.cancel), disabled: busy,
        onSelect: () => { if (preview && !stale) { setPreview(undefined); setError(""); } else dismiss(); } },
    ]} />}>
        <p className="prepared-repair-meal">{slotTitle(row.meal)} · {t(copy.short, { amount: amountText(row.shortfall) })}</p>
        {error && <p role="alert" data-testid={selectors.weekActions.preparedRepairError} className="prepared-shortfall-warning">{error}</p>}
        {!preview && <fieldset className="prepared-repair-options" disabled={busy}>
          <legend className="sr-only">{t(copy.chooseRepair)}</legend>
          {options.filter((option) => option.enabled).map((option) => <label key={option.value} htmlFor={`prepared-choice-${option.value}`}>
            <input type="radio" name="prepared-repair" id={`prepared-choice-${option.value}`} value={option.value}
              data-testid={option.value === "unresolved" ? selectors.weekActions.preparedRepairChoiceUnresolved : undefined} checked={action === option.value}
              onChange={() => { setAction(option.value); setError(""); }} />
            <span>{t(option.label)}<small>{t(option.description, { covered: amountText(row.covered), short: amountText(row.shortfall), planned: amountText(row.planned) })}</small></span>
          </label>)}
        </fieldset>}
        {selectingReplacement && <>
          <WeekMealPicker id="prepared-repair-replacement" slot={row.meal.slotName} suggested={suggested.map((item) => ({ id: item.recipeId, name: item.name }))}
            value={replacementId} disabled={busy} onChange={setReplacementId} />
          {choicesFailed ? <button type="button" className="week-quiet-button mt-2" onClick={() => { setChoicesFailed(false); setChoiceAttempt((value) => value + 1); }}>{t(copy.retryMeals)}</button>
            : <p className="prepared-repair-note" role="status">{t(!choices ? copy.loadingMeals : suggested.length ? copy.replacementPinned : week.noReviewedReplacement)}</p>}
        </>}
        {preview && <RepairPreview target={target} review={preview} replacement={replacement} />}
  </ResponsiveDialog>;
}

function RepairPreview({ target, review, replacement }: { target: Selection; review: Preview; replacement?: ExploreRecipe }) {
  const { t } = useTranslation();
  const { row, group } = target;
  const { preview } = review;
  const next = preview.after?.reservations.find((entry) => sameSlot(entry.meal, row.meal));
  const residual = preparedResidualAmount(preview.draft, row.meal);
  const savedReplacement = preview.draft.occurrences.find((entry) => entry.date === row.meal.date && (entry.slotName ?? "meal") === row.meal.slotName);
  return <>
    <dl className="prepared-repair-result">
      <div><dt>{t(copy.donorLabel)}</dt><dd>{group.recipeName} · {slotTitle(group.source)}</dd></div>
      <div><dt>{t(copy.actualLabel)}</dt><dd>{t(copy.amount, { amount: amountText(preview.before.actual), unit: preview.before.unit })}</dd></div>
      <div><dt>{t(copy.afterLabel)}</dt><dd>
        {replacement && savedReplacement?.recipeId === replacement.recipeId
          ? <>{savedReplacement.recipeName} · {t(copy.revision, { revision: formatNumber(replacement.recipeRevision) })}</>
          : next ? t(copy.coverage, { covered: amountText(next.covered), planned: amountText(next.planned) }) : t(copy.leaveOpen)}
        {residual && <span className="prepared-shortfall-warning"> · {t(copy.unresolvedCount, { amount: amountText(residual) })}</span>}
      </dd></div>
    </dl>
    <p className="prepared-repair-note">{t(copy.stockEffect)}</p>
    <details className="week-swap-detail">
      <summary tabIndex={0}>{t(week.shoppingImpact)}</summary>
      {preview.shoppingChanges.length ? <ul className="week-swap-facts">{preview.shoppingChanges.map(({ key, before, after }) => {
        const line = after ?? before;
        if (!line) return null;
        return <li key={key}><strong>{t(before && after ? week.shoppingChanged : after ? week.shoppingAdded : week.shoppingRemoved)} {line.label}</strong>
          {before && after && <p>{t(week.shoppingBefore, { facts: t(week.shoppingLine, shoppingFacts(before)) })}</p>}
          <p>{t(week.shoppingLine, shoppingFacts(line))}</p></li>;
      })}</ul> : <p>{t(week.noShoppingChanges, { dates: slotTitle(row.meal) })}</p>}
    </details>
    {Boolean(preview.prepChanges?.length || preview.nutritionChanges?.length) && <details className="week-swap-detail">
      <summary tabIndex={0}>{t(week.moreSwapImpact)}</summary>
      <PrepImpact changes={preview.prepChanges} />
      <SwapNutrition changes={preview.nutritionChanges} />
    </details>}
  </>;
}
