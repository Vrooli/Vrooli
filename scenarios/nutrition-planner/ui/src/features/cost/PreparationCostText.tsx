import type { PreparationCost } from "../../api/inventory";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { formatCurrency, formatNumber } from "../../i18n/format";

export function PreparationCostText({ cost }: { cost?: PreparationCost }) {
  const { t } = useTranslation();
  const copy = strings.preparationCost;
  if (cost?.mixedCurrencies) return t(copy.mixed);
  if (!cost?.knownAmount) return t(cost ? copy.unavailable : copy.notSaved);
  const [value = "", currency = ""] = cost.knownAmount.split(" ");
  const digits = value.split(".")[1]?.length ?? 0;
  const amount = Number.isFinite(Number(value)) && String(Number(value)) === value && /^[A-Z]{3}$/.test(currency)
    ? formatCurrency(Number(value), currency, { currencyDisplay: "code", maximumFractionDigits: Math.max(3, digits) })
    : cost.knownAmount;
  if (cost.pricedIngredients === cost.totalIngredients) return <bdi>{amount}</bdi>;
  return t(copy.partial, { amount, priced: formatNumber(cost.pricedIngredients), total: formatNumber(cost.totalIngredients) });
}
