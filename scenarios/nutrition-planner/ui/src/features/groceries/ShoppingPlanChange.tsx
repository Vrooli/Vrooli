import { ChevronDown } from "lucide-react";
import type { ShoppingAddedQuantity, ShoppingDemandChange, ShoppingLine } from "../../api/planning";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { formatList } from "../../i18n/format";
import "./shoppingPlanChange.css";

export function ShoppingPlanChange({ additions, changes = [], lines }: { additions: ShoppingAddedQuantity[]; changes?: ShoppingDemandChange[]; lines: ShoppingLine[] }) {
  const { t } = useTranslation();
  if (!additions.length && !changes.length) return null;

  const copy = strings.shoppingPlanChange;
  const rows = changes.length ? changes : additions.map(({ lineKey, label, amount, unit }) => ({
    lineKey, label, kind: "added" as const, beforeNeed: "0", afterNeed: amount, changeAmount: amount, unit,
  }));
  const changeLabels = rows.map((change) => {
    if (change.kind === "removed") return t(copy.removedItem, { label: change.label, amount: change.beforeNeed, unit: change.unit });
    if (change.kind === "increased") return t(copy.increasedItem, { label: change.label, before: change.beforeNeed, after: change.afterNeed, amount: change.changeAmount, unit: change.unit });
    if (change.kind === "decreased") return t(copy.decreasedItem, { label: change.label, before: change.beforeNeed, after: change.afterNeed, amount: change.changeAmount, unit: change.unit });
    return t(copy.addedItem, { label: change.label, amount: change.changeAmount, unit: change.unit });
  });
  const recorded = lines.flatMap((line) => line.actualQuantity && line.actualUnit && !line.purchaseOmitted
    ? [t(copy.quantityItem, { label: line.label, amount: line.actualQuantity, unit: line.actualUnit })] : []);
  const manual = lines.filter((line) => line.manual).map((line) => line.label);

  return <section className="groceries-plan-change" aria-labelledby="groceries-plan-change-heading">
    <details>
      <summary>
        <span id="groceries-plan-change-heading">{t(copy.heading)}</span>
        <span>{rows.length}</span>
        <span>{t(copy.review)}</span> <ChevronDown size={16} aria-hidden="true" />
      </summary>
      <p>{rows.length <= 4 && t(copy.changesSummary, { items: formatList(changeLabels) })} {t(copy.kept)}</p>
      {recorded.length > 0 && <p>{t(copy.recorded, { items: formatList(recorded) })}</p>}
      {manual.length > 0 && <p>{t(copy.manual, { items: formatList(manual) })}</p>}
      <dl aria-label={t(copy.additions)}>{rows.map(({ lineKey, label, kind, beforeNeed, afterNeed, unit }) => <div key={lineKey}>
        <dt>{label}</dt><dd>{kind === "removed"
          ? t(copy.removedDetail, { amount: beforeNeed, unit })
          : t(copy.changeDetail, { before: beforeNeed, after: afterNeed, unit })}</dd>
      </div>)}</dl>
    </details>
  </section>;
}
