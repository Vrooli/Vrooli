import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { usePlansList } from "../features/plans/usePlans";
import { Select as RclSelect } from "@vrooli/react-component-library/Select/2";

/**
 * Shared plan picker used by the Execution, Validation, and Velocity boards.
 * Backed by the same `usePlansList` query (so it shares the cache) and emits the
 * selected plan id. Renders a labelled native <select> for full keyboard support.
 */
export function PlanSelect({
  value,
  onChange,
  label,
  testId,
}: {
  value: string;
  onChange: (planId: string) => void;
  label: string;
  testId: string;
}) {
  const { t } = useTranslation();
  const plans = usePlansList();

  return (
    <label className="flex flex-col gap-1 text-sm">
      <span className="text-xs font-medium text-app-muted-foreground">{label}</span>
      <RclSelect options={[{ value: "", label: String(t(strings.common.selectPlaceholder)) }, ...(plans.data ?? []).map((plan) => ({ value: String(plan.id), label: String(plan.title) }))]}
        data-testid={testId}
        value={value}
        onValueChange={(selectedValue) => onChange(selectedValue)}
        className="h-10 rounded-control border border-app-border bg-app-surface px-3 text-app-foreground"
      ></RclSelect>
    </label>
  );
}
