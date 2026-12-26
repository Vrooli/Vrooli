import type { CoverageSlice } from "../../api/nutrition";
import type { DayNutritionImpact } from "../../api/planning";
import type { TFunction } from "i18next";
import { ListChecks } from "lucide-react";
import { strings } from "../../consts/strings";
import { lowerTargetLabel } from "./targetLabels";
import { useTranslation } from "../../i18n";
import { formatNumber } from "../../i18n/format";
import { isNutritionMassUnit, isNutritionScope, massUnitExponents, nutrientName, scopeLabels, unitName, type NutritionMassUnit, type NutritionScope } from "./nutrients";
import type { CoveredNutrient } from "./coverageLead";

import "./coverage.css";

export function NutritionScopeTabs({
  scope,
  onChange,
}: {
  scope: NutritionScope;
  onChange: (scope: NutritionScope) => void;
}) {
  const { t } = useTranslation();
  return (
    <div className="week-scope-tabs" role="group" aria-label={t(strings.nutritionPage.scopeSelector)}>
      {Object.keys(scopeLabels).filter(isNutritionScope).map((item) => (
        <button key={item} type="button" aria-pressed={scope === item} onClick={() => onChange(item)}>
          {t(scopeLabels[item])}
        </button>
      ))}
    </div>
  );
}

const essentials = ["energy_kcal", "protein", "carbohydrate", "fat", "fiber"];

function isMassUnit(unit: string): unit is NutritionMassUnit {
  return isNutritionMassUnit(unit);
}

function amountText(t: TFunction, value: string, unit: string, displayMassUnit?: NutritionMassUnit) {
  if (value === "unknown") return t(strings.nutritionPage.unknown);
  const number = Number(value);
  if (displayMassUnit && isMassUnit(unit) && Number.isFinite(number)) {
    const conversion = 10 ** (massUnitExponents[unit] - massUnitExponents[displayMassUnit]);
    return `${formatNumber(number * conversion, { maximumSignificantDigits: 15 })} ${unitName(displayMassUnit)}`;
  }
  const formatted = Number.isFinite(number)
    ? formatNumber(number, { maximumFractionDigits: Math.abs(number) < 0.1 ? 6 : 3 })
    : value;
  return `${formatted} ${unitName(unit)}`.trimEnd();
}

function safeReference(raw: string) {
  try {
    const url = new URL(raw);
    if (url.protocol === "https:" || url.protocol === "http:") return url.href;
  } catch {
    // Label references may be internal identifiers.
  }
}

function statusLabel(status: string) {
  if (status === "pass") return strings.nutritionPage.withinTarget;
  if (status === "fail") return strings.nutritionPage.outsideTarget;
  return strings.nutritionPage.unresolvedTarget;
}

function SupplementOverlapReview({ overlaps }: { overlaps: CoverageSlice["supplementOverlaps"] }) {
  const { t } = useTranslation();
  const copy = strings.nutritionPage.supplementOverlap;
  return (
    <details className="coverage-overlap">
      <summary>
        <ListChecks aria-hidden="true" size={16} />
        {t(copy.heading)}
      </summary>
      <p>{t(copy.description)}</p>
      {overlaps.map((overlap, index) => (
        <div key={index} className="coverage-overlap-product">
          <strong>{overlap.productName}</strong>
          <div className="coverage-overlap-sides">
            {[
              { title: copy.meals, entries: overlap.mealEntries, isMeal: true },
              { title: copy.supplements, entries: overlap.supplementEntries, isMeal: false },
            ].map(({ title, entries, isMeal }) => (
              <div key={title}>
                <small>{t(title)}</small>
                <ul aria-label={t(title)}>
                  {entries.map((entry, index) => (
                    <li key={index}>
                      <span>
                        {isMeal
                          ? entry.label
                          : t(entry.scheduled ? copy.scheduled : copy.recorded)}
                        {entry.scheduledLocalTime && <> · {entry.scheduledLocalTime}</>}
                      </span>
                      <span>{entry.quantity} {unitName(entry.unit)} · {entry.productLabel}</span>
                    </li>
                  ))}
                </ul>
              </div>
            ))}
          </div>
        </div>
      ))}
    </details>
  );
}

export function CoverageNutrientRow({ item, displayMassUnit }: { item: CoveredNutrient; displayMassUnit?: NutritionMassUnit }) {
  const { t } = useTranslation();
  const sources = [
    ...new Map(item.sources.map((source) => [`${source.kind}:${source.reference}:${source.label}`, source])).values(),
  ];
  const gaps = [...new Set(item.unresolved)];
  return (
    <div className="coverage-nutrient">
      <dt>{nutrientName(t, item.nutrientId)}</dt>
      <dd>
        <div className="coverage-value">
          <strong>{amountText(t, item.known, item.unit, displayMassUnit)}</strong>
          {Number(item.targets[0]?.lower) > 0 && Number.isFinite(Number(item.known)) && (
            <progress aria-hidden value={Number(item.known)} max={Number(item.targets[0]?.lower)} />
          )}
          {item.known !== "unknown" && !item.complete && <span>{t(strings.nutritionPage.subtotal)}</span>}
        </div>
        {item.targets.map((target, index) => (
          <div key={index} className="coverage-target">
            <span>
              {target.lower !== "unknown" &&
                lowerTargetLabel(t, target, amountText(t, target.lower, item.unit, displayMassUnit))}
              {target.lower !== "unknown" && target.upper !== "unknown" && " · "}
              {target.upper !== "unknown" &&
                t(strings.nutritionPage.maximum, { amount: amountText(t, target.upper, item.unit, displayMassUnit) })}
            </span>
            <span className={`coverage-status is-${target.status}`}>
              {t(statusLabel(target.status))}
              {target.status === "pass" && !item.complete && <> · {t(strings.nutritionPage.incompleteEvidence)}</>}
            </span>
          </div>
        ))}
        {(gaps.length > 0 || sources.length > 0 || item.targets.length > 0) && (
          <details>
            <summary>{t(strings.nutritionPage.evidenceFor, { nutrient: nutrientName(t, item.nutrientId) })}</summary>
            {item.targets.length > 0 && (
              <ul aria-label={t(strings.nutritionPage.targetEvaluation)}>
                {item.targets.map((target, index) => (
                  <li key={index}>
                    {target.reason}
                    {target.provenance && <> · {target.provenance.replace(/_/g, " ")}</>}
                  </li>
                ))}
              </ul>
            )}
            {gaps.length > 0 && (
              <ul>
                {gaps.map((gap) => (
                  <li key={gap}>{gap}</li>
                ))}
              </ul>
            )}
            {sources.length > 0 && (
              <ul aria-label={t(strings.nutritionPage.nutrientSources)}>
                {sources.map((source, index) => {
                  const href = safeReference(source.reference);
                  return (
                    <li key={index}>
                      {href ? (
                        <a href={href} target="_blank" rel="noreferrer">
                          {source.label}
                        </a>
                      ) : (
                        source.label
                      )}
                      {source.kind && <> · {source.kind.replace(/_/g, " ")}</>}
                      {!href && source.reference && <> · {source.reference}</>}
                    </li>
                  );
                })}
              </ul>
            )}
          </details>
        )}
      </dd>
    </div>
  );
}

export function CoverageTable({
  coverage,
  displayMassUnit,
  omitNutrientId,
  group,
}: {
  coverage: Pick<CoverageSlice, "nutrients" | "unresolved" | "contributions"> & Partial<Pick<CoverageSlice, "supplementOverlaps">>;
  displayMassUnit?: NutritionMassUnit;
  omitNutrientId?: string;
  group?: "essentials" | "other";
}) {
  const { t } = useTranslation();
  const nutrients = coverage.nutrients.filter((item) => item.nutrientId !== omitNutrientId);
  const unresolved = [...new Set(coverage.unresolved)];
  const primary = group ? nutrients.filter(item => essentials.includes(item.nutrientId) === (group === "essentials")) : nutrients.filter((item) => essentials.includes(item.nutrientId) || item.targets.length > 0);
  const secondary = group ? [] : nutrients.filter((item) => !primary.includes(item));
  return (
    <div className="nutrition-coverage">
      {!!coverage.supplementOverlaps?.length && <SupplementOverlapReview overlaps={coverage.supplementOverlaps} />}
      {group && !primary.length && <p>{t(strings.nutritionPage.coverageEmpty)}</p>}
      <dl className="coverage-grid">{primary.map((item) => <CoverageNutrientRow key={item.nutrientId} item={item} displayMassUnit={displayMassUnit} />)}</dl>
      {secondary.length > 0 && (
        <details className="coverage-expand">
          <summary>{t(strings.nutritionPage.moreNutrients)}</summary>
          <dl className="coverage-grid">{secondary.map((item) => <CoverageNutrientRow key={item.nutrientId} item={item} displayMassUnit={displayMassUnit} />)}</dl>
        </details>
      )}
      {unresolved.length > 0 && (
        <details className="coverage-expand">
          <summary>{t(strings.nutritionPage.contributors, { count: unresolved.length })}</summary>
          <ul>
            {unresolved.map((part) => (
              <li key={part}>{part}</li>
            ))}
          </ul>
        </details>
      )}
    </div>
  );
}

type CoverageValues = Pick<CoverageSlice, "nutrients" | "unresolved">;

function SwapNutritionComparison({ before, after }: { before: CoverageValues; after: CoverageValues }) {
  const { t } = useTranslation();
  const beforeById = new Map(before.nutrients.map((item) => [item.nutrientId, item]));
  const afterIDs = new Set(after.nutrients.map((item) => item.nutrientId));
  const changes = after.nutrients.filter((item) => {
    const previous = beforeById.get(item.nutrientId);
    if (item.targets.length > 0) return true;
    if (!previous) return item.known !== "unknown";
    return item.known !== previous.known || item.complete !== previous.complete;
  });
  const removed = before.nutrients.filter((item) => !afterIDs.has(item.nutrientId) && item.known !== "unknown");
  const rows = [...changes, ...removed.map((item) => ({ ...item, known: "unknown", complete: false, targets: [] }))];
  const main = rows.filter(
    (item) =>
      essentials.includes(item.nutrientId) ||
      item.targets.length > 0 ||
      beforeById.get(item.nutrientId)?.targets.length,
  );
  const other = rows.filter((item) => !main.includes(item));
  function renderRows(items: typeof rows) {
    return (
      <dl className="swap-nutrition-grid">
        {items.map((item) => {
          const previous = beforeById.get(item.nutrientId);
          return (
            <div key={item.nutrientId}>
              <dt>{nutrientName(t, item.nutrientId)}</dt>
              <dd>
                {amountText(t, previous?.known ?? "unknown", previous?.unit ?? item.unit)} →{" "}
                <strong>{amountText(t, item.known, item.unit)}</strong>
                {(!previous?.complete || !item.complete) && (
                  <small>{t(strings.nutritionPage.incompleteEvidence)}</small>
                )}
                {item.targets.map((target, index) => (
                  <small key={index}>{t(statusLabel(target.status))}</small>
                ))}
              </dd>
            </div>
          );
        })}
      </dl>
    );
  }
  return (
    <>
      {main.length > 0 && renderRows(main)}
      {other.length > 0 && (
        <details className="coverage-expand">
          <summary>{t(strings.nutritionPage.otherNutrientChanges)}</summary>
          {renderRows(other)}
        </details>
      )}
      {rows.length === 0 && <p>{t(strings.nutritionPage.swapNoChange)}</p>}
      {(before.unresolved.length > 0 || after.unresolved.length > 0) && (
        <details className="coverage-expand">
          <summary>{t(strings.nutritionPage.reviewGaps)}</summary>
          <ul>
            {before.unresolved.length > 0 && (
              <li>
                {t(strings.nutritionPage.before)}: {[...new Set(before.unresolved)].join(" · ")}
              </li>
            )}
            {after.unresolved.length > 0 && (
              <li>
                {t(strings.nutritionPage.after)}: {[...new Set(after.unresolved)].join(" · ")}
              </li>
            )}
          </ul>
        </details>
      )}
    </>
  );
}

export function SwapNutrition({ changes }: { changes?: DayNutritionImpact[] }) {
  const { t } = useTranslation();
  if (!changes?.length) return null;
  return (
    <section aria-label={t(strings.nutritionPage.nutritionImpact)} className="swap-nutrition">
      <h3>{t(strings.nutritionPage.afterSwap)}</h3>
      {changes.map(({ date, before, after, expectedBefore, expectedAfter }) => (
        <div key={date} className="swap-nutrition-date">
          <h4>
            {new Intl.DateTimeFormat(undefined, { month: "short", day: "numeric" }).format(
              new Date(`${date}T12:00:00`),
            )}{" "}
            · {t(scopeLabels.planned)}
          </h4>
          <SwapNutritionComparison before={before} after={after} />
          {expectedBefore && expectedAfter && (
            <details className="coverage-expand">
              <summary>{t(strings.nutritionPage.expectedImpact)}</summary>
              <SwapNutritionComparison before={expectedBefore} after={expectedAfter} />
            </details>
          )}
        </div>
      ))}
    </section>
  );
}
