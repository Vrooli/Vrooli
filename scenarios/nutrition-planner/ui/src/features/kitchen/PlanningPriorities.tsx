import { useEffect, useRef, useState } from "react";
import { currentPageFragment } from "../../lib/currentPageFragment";
import { Link } from "react-router-dom";
import { CalendarClock, Info, ShieldCheck } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import type { Profile } from "@vrooli/proto-types/nutrition-planner/v1/profile/profile_pb";

import type { TemporaryPriorityInput } from "../../api/profile";
import { strings } from "../../consts/strings";
import { getCurrentLocale, useTranslation } from "../../i18n";
import { localDateString } from "../../lib/dates";
import { isLocalPlanningDate, planningDateInZone, type PriorityMeal } from "../../lib/priorityScope";
import { mealSlotLabel } from "../meals/mealSlot";

const copy = strings.kitchenPreferences;
export type PriorityWeights = Pick<Profile, "costWeight" | "effortWeight" | "varietyWeight">;
type Scope = "default" | "range" | "meal";
const balanced = { costWeight: .34, effortWeight: .33, varietyWeight: .33 };
const presets = [
  { label: copy.balanced, weights: balanced },
  { label: copy.saveMore, weights: { costWeight: 1, effortWeight: .4, varietyWeight: .2 } },
  { label: copy.easyMode, weights: { costWeight: .25, effortWeight: 1, varietyWeight: .4 } },
  { label: copy.moreVariety, weights: { costWeight: .35, effortWeight: .45, varietyWeight: 1 } },
];
const dimensions = [
  { key: "effortWeight", label: copy.savingTime },
  { key: "varietyWeight", label: copy.variety },
  { key: "costWeight", label: copy.lowCost },
] as const;

const sameWeights = (a: PriorityWeights, b: PriorityWeights) => dimensions.every(({ key }) => a[key] === b[key]);
const getWeights = ({ costWeight, effortWeight, varietyWeight }: PriorityWeights): PriorityWeights => ({ costWeight, effortWeight, varietyWeight });

function maxThroughDate(date: string) {
  if (!isLocalPlanningDate(date)) return "";
  const limit = new Date(`${date}T12:00:00`);
  limit.setDate(limit.getDate() + 30);
  return localDateString(limit);
}

function formatDate(date: string) {
  return new Intl.DateTimeFormat(getCurrentLocale(), { month: "long", day: "numeric", year: "numeric", timeZone: "UTC" })
    .format(new Date(`${date}T12:00:00Z`));
}

function useCalendar() {
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    let timer: ReturnType<typeof setTimeout>;
    function refresh() {
      clearTimeout(timer);
      const time = new Date();
      setNow(time);
      timer = setTimeout(refresh, 60_000 - time.getTime() % 60_000);
    }
    refresh();
    window.addEventListener("focus", refresh);
    return () => { clearTimeout(timer); window.removeEventListener("focus", refresh); };
  }, []);
  return now;
}

export function PlanningPriorities({ profile, meal, disabled, reviewPath, onEdit, onSaveBaseline, onSaveTemporary }: {
  profile: Profile;
  meal?: PriorityMeal;
  disabled: boolean;
  reviewPath?: string;
  onEdit: () => void;
  onSaveBaseline: (weights: PriorityWeights) => Promise<boolean>;
  onSaveTemporary: (priorities?: TemporaryPriorityInput) => Promise<boolean>;
}) {
  const { t } = useTranslation();
  const [requestedScope, setScope] = useState<Scope>();
  const [baselineEdit, setBaselineEdit] = useState<PriorityWeights>();
  const [temporaryEdit, setTemporaryEdit] = useState<PriorityWeights>();
  const [editedFrom, setFrom] = useState<string>();
  const [editedThrough, setThrough] = useState<string>();
  const balancedPreset = useRef<HTMLButtonElement>(null);

  const now = useCalendar();
  const today = localDateString(now);
  const override = profile.temporaryPriorities;
  const saved = override && { ...override, throughDate: override.throughDate || override.fromDate };
  const expired = Boolean(saved && saved.throughDate < planningDateInZone(saved.timeZone, now));
  const current = expired ? undefined : saved;
  const scopedMeal = meal && meal.date >= today ? meal : current?.slotName ? { date: current.fromDate, slotName: current.slotName } : undefined;
  const scope = requestedScope === "meal" && !scopedMeal ? "default" : requestedScope ?? (scopedMeal ? "meal" : current ? "range" : "default");
  const temporary = scope !== "default";
  const rangeStart = current && !current.slotName && current.fromDate > today ? current.fromDate : today;
  const from = editedFrom ?? rangeStart;
  const through = editedThrough ?? (current && !current.slotName ? current.throughDate : from);
  const maxThrough = maxThroughDate(from);
  const validRange = Boolean(maxThrough && isLocalPlanningDate(through) && from >= today && through >= from && through <= maxThrough);
  const weights = temporary ? temporaryEdit ?? getWeights(current ?? profile) : baselineEdit ?? getWeights(profile);
  const hasPriorities = dimensions.some(({ key }) => weights[key] > 0);
  const selectedPreset = presets.find((preset) => sameWeights(weights, preset.weights));
  const temporaryScope = scope === "meal" && scopedMeal
    ? { fromDate: scopedMeal.date, throughDate: scopedMeal.date, slotName: scopedMeal.slotName }
    : scope === "range" && validRange ? { fromDate: from, throughDate: through, slotName: "" } : undefined;
  const unchanged = temporaryScope && current && sameWeights(weights, current) && current.throughDate === temporaryScope.throughDate
    && current.slotName === temporaryScope.slotName && (current.fromDate < today ? today : current.fromDate) === temporaryScope.fromDate;
  const cannotSave = disabled || (temporary ? !temporaryScope || Boolean(unchanged) : sameWeights(weights, profile));
  const saveLabel = scope === "meal" ? t(copy.useForMeal)
    : scope === "range" && validRange ? t(copy.useThroughDate, { date: formatDate(through) })
      : temporary ? t(copy.saveTemporary) : t(copy.savePriorities);

  function editWeights(next: PriorityWeights) {
    (temporary ? setTemporaryEdit : setBaselineEdit)(next);
    onEdit();
  }

  async function save() {
    if (!temporary) {
      if (await onSaveBaseline(weights)) setBaselineEdit(undefined);
    } else if (temporaryScope && temporaryScope.fromDate >= localDateString()
      && await onSaveTemporary({ ...temporaryScope, ...weights, timeZone: Intl.DateTimeFormat().resolvedOptions().timeZone })) {
      setTemporaryEdit(undefined);
      setFrom(undefined);
      setThrough(undefined);
    }
  }

  async function clear() {
    if (await onSaveTemporary()) {
      setScope("default");
      setTemporaryEdit(undefined);
      setFrom(undefined);
      setThrough(undefined);
    }
  }

  return <section className="kitchen-card kitchen-priorities" aria-labelledby="kitchen-priorities-heading">
    <h2 id="kitchen-priorities-heading">{t(copy.priorities)}</h2>
    <p className="kitchen-preferences-description">{t(copy.prioritiesHelp)}</p>
    {saved && <div className="kitchen-priority-summary">
      <CalendarClock size={20} aria-hidden="true" />
      <div>
        <strong>{t(expired ? copy.temporaryEnded : copy.temporarySaved)}</strong>
        <p>{t(saved.slotName ? copy.mealAndDate : saved.fromDate === saved.throughDate ? copy.oneDay : copy.dateSpan, {
          slot: mealSlotLabel(t, saved.slotName), date: formatDate(saved.fromDate), through: formatDate(saved.throughDate),
        })}</p>
      </div>
      <Button type="button" size="sm" variant="outline" disabled={disabled} onClick={() => void clear()}>{t(copy.clearTemporary)}</Button>
    </div>}
    {reviewPath && <div className="kitchen-priority-review">
      <p>{t(copy.affectedDraftHelp)}</p>
      <Link to={reviewPath}>{t(copy.reviewAffectedDraft)}</Link>
    </div>}
    <fieldset className="kitchen-priority-scope" disabled={disabled}>
      <legend>{t(copy.chooseScope)}</legend>
      <div>
        <label><input type="radio" name="priority-scope" value="default" checked={scope === "default"} onChange={() => { setScope("default"); onEdit(); }} />{t(copy.defaultScope)}</label>
        <label><input type="radio" name="priority-scope" value="range" checked={scope === "range"} onChange={() => { setScope("range"); onEdit(); }} />{t(copy.throughScope)}</label>
        {scopedMeal && <label><input type="radio" name="priority-scope" value="meal" checked={scope === "meal"} onChange={() => { setScope("meal"); onEdit(); }} />{t(copy.mealScope)}</label>}
      </div>
    </fieldset>
    {scope === "range" && <>
      <div className="kitchen-priority-dates">
        <label>{t(copy.startsOn)}<input type="date" min={today} value={from} disabled={disabled} aria-describedby="kitchen-priority-range-detail" onChange={(event) => {
          const next = event.target.value;
          const limit = maxThroughDate(next);
          setFrom(next);
          if (limit && (through < next || through > limit)) setThrough(next);
          onEdit();
        }} /></label>
        <label>{t(copy.throughDate)}<input type="date" min={from || today} max={maxThrough || undefined} value={through} disabled={disabled} aria-describedby="kitchen-priority-range-detail" onChange={(event) => { setThrough(event.target.value); onEdit(); }} /></label>
      </div>
      <p id="kitchen-priority-range-detail" className="kitchen-priority-context">{t(validRange ? copy.expiresAfterDay : copy.invalidRange, { date: validRange ? formatDate(through) : "" })}</p>
    </>}
    {scope === "meal" && scopedMeal && <p className="kitchen-priority-context">{t(copy.expiresAfterMeal, { date: formatDate(scopedMeal.date), slot: mealSlotLabel(t, scopedMeal.slotName) })}</p>}
    <div className="kitchen-priorities-presets" role="group" aria-label={t(copy.presets)}>
      {presets.map(({ label, weights: preset }) => <button type="button" key={label} ref={preset === balanced ? balancedPreset : undefined}
        aria-pressed={selectedPreset?.label === label} disabled={disabled} onClick={() => editWeights(preset)}>{t(label)}</button>)}
    </div>
    <div className="kitchen-priorities-ranges">
      {dimensions.map(({ key, label }) => <div key={key}>
        <label htmlFor={`kitchen-priority-${key}`}>{t(label)}</label>
        <span className="kitchen-priority-weight" aria-hidden="true">{t(copy.weight, { value: Math.round(weights[key] * 100) })}</span>
        <input id={`kitchen-priority-${key}`} type="range" min="0" max="100" step="1" value={Math.round(weights[key] * 100)} disabled={disabled}
          aria-valuetext={t(copy.weight, { value: Math.round(weights[key] * 100) })}
          onChange={(event) => editWeights({ ...weights, [key]: Number(event.target.value) / 100 })} />
      </div>)}
      <div className="kitchen-priority-endpoints" aria-hidden="true"><span>{t(copy.lessImportant)}</span><span>{t(copy.moreImportant)}</span></div>
    </div>
    {!selectedPreset && hasPriorities && <p className="kitchen-priority-custom">{t(copy.customBalance)}</p>}
    {!hasPriorities && <div className="kitchen-rule-warning">
      <Info size={20} aria-hidden="true" />
      <p role="status"><strong>{t(copy.neutralRanking)}</strong>{" "}{t(copy.zeroWeights)}</p>
    </div>}
    <div className="kitchen-preferences-actions kitchen-priority-actions">
      <Button type="button" disabled={cannotSave} onClick={() => void save()}>
        <span className="kitchen-priority-action-label">{hasPriorities ? saveLabel : t(copy.useNeutralRanking)}</span>
      </Button>
      {!hasPriorities && <Button type="button" variant="secondary" disabled={disabled} onClick={() => {
        editWeights(balanced);
        balancedPreset.current?.focus();
      }}>
        <span className="kitchen-priority-action-label">{t(copy.restoreBalanced)}</span>
      </Button>}
    </div>
    <div className="kitchen-rules-note">
      <ShieldCheck aria-hidden="true" size={20} />
      <p>{t(temporary ? copy.temporaryImpact : copy.prioritiesScope)}{" "}
        <a href={currentPageFragment("kitchen-food-rules-heading")}>{t(copy.foodRules)}</a>
      </p>
    </div>
  </section>;
}
