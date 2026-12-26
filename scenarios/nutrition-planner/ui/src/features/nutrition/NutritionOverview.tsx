import { Link, useOutletContext } from "react-router-dom";
import type { CSSProperties } from "react";
import type { DailyCoverage, CoverageNutrient } from "../../api/nutrition";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { formatDate, formatNumber } from "../../i18n/format";

const fuel = strings.today.fuel;
const macros = ["protein", "carbohydrate", "fat", "fiber"] as const;
const colors = { protein: "--protein", carbohydrate: "--carbs", fat: "--fat", fiber: "--ink3" };

function number(value?: string) {
  return value && Number.isFinite(Number(value)) ? Number(value) : undefined;
}

function amounts(day: DailyCoverage, id: string) {
  const find = (item: CoverageNutrient) => item.nutrientId === id;
  const recorded = day.recorded?.nutrients.find(find);
  const plan = day.planned?.nutrients.find(find);
  const expected = day.expected?.nutrients.find(find);
  const target = plan?.targets[0];
  const lower = number(target?.lower);
  const upper = number(target?.upper);
  return {
    eaten: number(recorded?.known),
    partial: recorded && !recorded.complete,
    total: number(expected?.known) ?? number(plan?.known),
    planned: number(plan?.known),
    lower, upper, goal: lower && upper ? (lower + upper) / 2 : lower ?? upper,
  };
}

type Amounts = ReturnType<typeof amounts>;
const label = (value?: number) => value === undefined ? "—" : formatNumber(Math.round(value));

function Meter({ data, color }: { data: Amounts; color: string }) {
  const { eaten, total, lower, upper, goal } = data;
  const scale = Math.max(1, eaten ?? 0, total ?? 0, upper ?? goal ?? 0) * 1.2;
  const pct = (n: number) => `${100 * n / scale}%`;
  return <div aria-hidden className="meter" style={{ "--mc": `var(${color})` } as CSSProperties}>
    {lower !== undefined && upper !== undefined && <i className="m-band" style={{ left: pct(lower), width: pct(upper - lower) }} />}
    <i className="m-plan" style={{ width: pct(total ?? 0) }} />
    <i className="m-eat" style={{ width: pct(eaten ?? 0) }} />
    {goal !== undefined && <i className="m-goal" style={{ left: pct(goal) }} />}
  </div>;
}

function Legend({ energy }: { energy: Amounts }) {
  const { t } = useTranslation();
  return <div className="fuel-key xs mut">
    <span><i className="k-e" />{t(fuel.keyEaten)}</span>
    <span><i className="k-p" />{t(fuel.keyPlanned)}</span>
    {energy.lower !== undefined && energy.upper !== undefined &&
      <span><i className="k-g" />{t(fuel.keyRange)} {energy.lower === energy.upper ? label(energy.lower) : `${label(energy.lower)}–${label(energy.upper)}`}</span>}
  </div>;
}

export function NutritionOverview({ days, today, selectedDate, selectDate }: {
  days: DailyCoverage[]; today: string; selectedDate: string; selectDate: (date: string) => void;
}) {
  const { t } = useTranslation();
  const tools = useOutletContext<{ openCapture: () => void } | undefined>();
  const current = days.find(day => day.date === today);
  if (!current) return null;
  const energy = amounts(current, "energy_kcal");
  const chart = days.map(day => {
    const data = amounts(day, "energy_kcal");
    const total = day.date < today ? data.eaten ?? data.planned : day.date > today ? data.planned : data.total;
    return { day, ...data, total, eaten: day.date > today ? undefined : data.eaten };
  });
  const peak = Math.max(1, energy.upper ?? 0, ...chart.map(d => Math.max(d.total ?? 0, d.eaten ?? 0))) * 1.15;
  const pct = (n: number) => `${100 * n / peak}%`;
  const selected = chart.find(d => d.day.date === selectedDate);
  const amount = selected?.total ?? selected?.eaten;
  return <>
    <section className="card nutrition-summary">
      <div>
        <b className="sm mut">{t(strings.layout.nav.today)}</b>
        {energy.eaten === undefined && energy.planned === undefined ? <div className="nutrition-no-data">
          <p>{t(strings.nutritionPage.coverageEmpty)}</p>
          <div className="row wrap">
            {tools && <button type="button" className="btn pri" onClick={tools.openCapture}>{t(strings.today.board.addAte)}</button>}
            <Link className="btn line" to="/week">{t(strings.groceries.openWeek)}</Link>
          </div>
        </div> : <div className="nutrition-kcal">
          <strong className="num">{energy.partial && energy.eaten !== undefined && "≥"}{label(energy.eaten)}</strong>
          <div><b>{energy.goal !== undefined ? t(fuel.eatenOf, { goal: label(energy.goal) }) : t(fuel.keyEaten)}</b>
            {energy.planned !== undefined && <p className="mut">{t(fuel.landsAt, { value: label(energy.planned) })}</p>}
          </div>
        </div>}
        <Meter data={energy} color="--energy" />
        <Legend energy={energy} />
      </div>
      <div className="nutrition-macros">
        {macros.map(id => {
          const data = amounts(current, id);
          return <div key={id}>
            <b><i className="dot" style={{ color: `var(${colors[id]})` }} /> {t(fuel[id])}</b>
            <div><Meter data={data} color={colors[id]} />
              <p className="xs mut">{data.eaten !== undefined && <b>{data.partial && "≥"}{label(data.eaten)} {t(fuel.keyEaten)}</b>}
                {data.eaten !== undefined && " · "}
                {data.total !== undefined && <>{label(data.total)} {t(fuel.rowUnit)}</>}
                {data.goal !== undefined && (data.total === undefined
                  ? <>{t(fuel.targets)} · {label(data.goal)} {t(fuel.rowUnit)}</>
                  : <> · {t(fuel.rowOf, { goal: label(data.goal) })}</>)}
              </p>
            </div>
          </div>;
        })}
      </div>
    </section>
    {days.length > 1 && <section className="card nutrition-history">
      <div>
        <h2>{t(strings.nutritionPage.fortnight)}</h2>
        <Legend energy={energy} />
        <div className="nutrition-plot">
          {energy.lower !== undefined && energy.upper !== undefined && <i className="nutrition-band" style={{ bottom: pct(energy.lower), height: pct(energy.upper - energy.lower) }} />}
          {energy.goal !== undefined && <i className="nutrition-line" style={{ bottom: pct(energy.goal) }} />}
          {chart.map(({ day, eaten, total, partial }) => {
            const date = new Date(day.date + "T12:00:00");
            const value = total ?? eaten;
            const description = value === undefined ? t(strings.nutritionPage.unknown)
              : `${label(value)} kcal · ${t(day.date < today && eaten !== undefined ? fuel.keyEaten : strings.nutritionPage.planned)}`;
            return <button key={day.date} type="button" aria-pressed={day.date === selectedDate}
              aria-label={`${formatDate(date, { dateStyle: "full" })} · ${description}`} title={description}
              onClick={() => selectDate(day.date)}>
              <i className="k-p" style={{ height: pct(total ?? 0) }} />
              <i className={partial ? "k-u" : "k-e"} style={{ height: pct(eaten ?? 0) }} />
              <span>{day.date === today ? t(strings.layout.nav.today) : formatDate(date, { weekday: "short" })}<br />{date.getDate()}</span>
            </button>;
          })}
        </div>
      </div>
      {selected && <div aria-live="polite">
        <b className="sm">{formatDate(new Date(selectedDate + "T12:00:00"), { weekday: "long", month: "short", day: "numeric" })}</b>
        {amount === undefined ? <p className="mut">{t(strings.nutritionPage.coverageEmpty)}</p> : <>
        <p className="num">{t(strings.layout.capture.kcal, { amount: label(amount) })}</p>
        <p className="mut sm">{t(fuel.keyEaten)} {label(selected.eaten)} · {t(strings.nutritionPage.planned)} {label(selected.planned)}</p>
        {macros.map(id => {
          const data = amounts(selected.day, id);
          return <div key={id} className="nutrition-detail"><b>{t(fuel[id])}</b>
            <span>{label(selectedDate < today ? data.eaten ?? data.planned : selectedDate > today ? data.planned : data.total)} {t(fuel.rowUnit)}</span>
          </div>;
        })}
        </>}
      </div>}
    </section>}
  </>;
}
