/**
 * @libraryId react-component-library:BudgetBar
 * @displayName BudgetBar
 * @description A runtime budget bar for mount and rerender cost.
 * @version 1.0.16
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { useStrings } from "@vrooli/react-component-library/useLocale/1";
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";
import { useLibraryStyleSheet } from "@vrooli/react-component-library/StyleSheet/1";

/** @vrooliComponentSource react-component-library:BudgetBar */
import { BoundedMeter } from "@vrooli/react-component-library/BoundedMeter/1";
// The meter is a separate asset that does not wrap its own text, so the bar
// supplies the wrapping a long label or unit needs (numeric Text is nowrap).
const styleSheet = `
[data-testid="data-display.budget-bar"] { min-inline-size: 0; max-inline-size: 100%; overflow-wrap: break-word; }
[data-testid="data-display.budget-bar"] .rcl-text[data-text-numeric="true"] { white-space: normal; }
[data-testid="data-display.budget-bar"] [data-rcl-bounded-meter-value] { flex-wrap: wrap; min-inline-size: 0; }
[data-testid="data-display.budget-bar"] [data-rcl-bounded-meter-value] > *, [data-testid="data-display.budget-bar"] .rcl-text { min-inline-size: 0; max-inline-size: 100%; }
`;

export const BudgetBar = withClassName(function BudgetBar({
  label,
  value = 42,
  budget = 100,
  unit = "ms",
}: {
  label?: string;
  value?: number;
  budget?: number;
  unit?: string;
}) {
  useLibraryStyleSheet("react-component-library:BudgetBar", "1.0.16", styleSheet);
  const libraryStrings = useStrings();
  // A blank label would leave the meter without a name, so it falls back too.
  label = label?.trim() ? label : libraryStrings("data-display.budget-bar.mount", "Mount");
  // The meter clamps its own fill; the budget verdict needs the unclamped ratio.
  const overBudget = value > budget;
  return (
    <BoundedMeter
      label={label}
      value={value}
      max={budget}
      valueText={`${value}${unit}`}
      description={`${value}${unit} / ${budget}${unit} budget`}
      status={overBudget ? "over-budget" : "within-budget"}
      tone={overBudget ? "danger" : "success"}
      ariaLabel={`${label} budget`}
      meterLabel={`${label} cost`}
      assetId="data-display.budget-bar"
      assetVersion="1.0.6"
      testId="data-display.budget-bar"
    />
  );
});
