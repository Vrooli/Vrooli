/**
 * @libraryId react-component-library:CartesianCharts
 * @displayName CartesianCharts
 * @description The line, area, bar, stacked bar, scatter, and histogram family sharing one data, axis, interaction, animation, and accessibility model.
 * @version 1.0.8
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:CartesianCharts */
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";

import { Chart, type ChartDatum, type ChartProps } from "@vrooli/react-component-library/Chart/1";
import { useStrings } from "@vrooli/react-component-library/useLocale/1";

export type CartesianChartKind = "line" | "area" | "bar" | "stacked-bar" | "scatter" | "histogram";
export interface CartesianChartsProps extends Omit<ChartProps, "data" | "title"> {
  data: ChartDatum[];
  title: string;
  kind?: CartesianChartKind;
}

export const CartesianCharts = withClassName(function CartesianCharts({
  kind = "line",
  description,
  ...props
}: CartesianChartsProps) {
  const libraryStrings = useStrings();
  const kindDescription = `${kind} chart. ${description ?? "Select a value from the keyboard-readable legend."}`;
  return (
    <Chart
      data-testid="visualization.cartesian-charts"
      {...props}
      status={props.status ?? (props.data.length === 0 ? "empty" : undefined)}
      emptyMessage={
        props.emptyMessage ??
        libraryStrings("visualization.cartesian-charts.empty", "No data to chart yet.")
      }
      description={kindDescription}
    />
  );
});
