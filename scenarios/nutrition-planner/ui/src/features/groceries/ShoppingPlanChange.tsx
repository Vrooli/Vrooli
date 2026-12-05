import { ChevronDown } from "lucide-react";
import type { ShoppingAddedQuantity, ShoppingLine } from "../../api/planning";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { formatList } from "../../i18n/format";
import "./shoppingPlanChange.css";

export function ShoppingPlanChange({ additions, lines }: { additions: ShoppingAddedQuantity[]; lines: ShoppingLine[] }) {
  const { t } = useTranslation();
  if (!additions.length) return null;

  const copy = strings.shoppingPlanChange;
  const addedLabels = additions.map(({ label, amount, unit }) => t(copy.addedItem, { label, amount, unit }));
  const recorded = lines.flatMap((line) => line.actualQuantity && line.actualUnit && !line.purchaseOmitted
    ? [t(copy.quantityItem, { label: line.label, amount: line.actualQuantity, unit: line.actualUnit })] : []);
  const manual = lines.filter((line) => line.manual).map((line) => line.label);

  return <section className="groceries-plan-change" aria-labelledby="groceries-plan-change-heading">
    <div>
      <h2 id="groceries-plan-change-heading">{t(copy.heading)}</h2>
      <p>{t(copy.additionsSummary, { items: formatList(addedLabels) })} {t(copy.kept)}</p>
      {recorded.length > 0 && <p>{t(copy.recorded, { items: formatList(recorded) })}</p>}
      {manual.length > 0 && <p>{t(copy.manual, { items: formatList(manual) })}</p>}
    </div>
    <details>
      <summary className="groceries-quiet-button">
        {t(copy.review)} <ChevronDown size={16} aria-hidden="true" />
      </summary>
      <dl aria-label={t(copy.additions)}>{additions.map(({ lineKey, label, amount, unit }) => <div key={lineKey}>
        <dt>{label}</dt><dd>{t(copy.quantity, { amount, unit })}</dd>
      </div>)}</dl>
    </details>
  </section>;
}
