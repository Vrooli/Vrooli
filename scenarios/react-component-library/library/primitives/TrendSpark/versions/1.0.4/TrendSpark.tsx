/**
 * @libraryId react-component-library:TrendSpark
 * @displayName TrendSpark
 * @description Accessible compact trend visualization with a text alternative for version history and adoption signals.
 * @version 1.0.4
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:TrendSpark
 * @vrooliComponentSourceSlot data-display.trend-spark */
import { forwardRef, type SVGAttributes } from "react";
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";

export interface TrendSparkProps
  extends Omit<SVGAttributes<SVGSVGElement>, "children" | "role" | "values"> {
  values: number[];
  label: string;
  tone?: "neutral" | "success" | "warning" | "danger";
}

const toneClass: Record<NonNullable<TrendSparkProps["tone"]>, string> = {
  neutral: "rcl-trend-spark-neutral",
  success: "rcl-trend-spark-success",
  warning: "rcl-trend-spark-warning",
  danger: "rcl-trend-spark-danger",
};

const styles = `
[data-rcl-trend-spark] { display: block; inline-size: 6rem; block-size: 2rem; min-inline-size: 0; overflow: visible; }
[data-rcl-trend-spark] polyline { stroke: var(--rcl-trend-spark-stroke); stroke-linecap: round; stroke-linejoin: round; stroke-width: 2.5; }
.rcl-trend-spark-neutral { --rcl-trend-spark-stroke: var(--color-muted-foreground); }
.rcl-trend-spark-success { --rcl-trend-spark-stroke: var(--color-success); }
.rcl-trend-spark-warning { --rcl-trend-spark-stroke: var(--color-warning); }
.rcl-trend-spark-danger { --rcl-trend-spark-stroke: var(--color-danger); }

`;

function pointsFor(values: number[]): string {
  const points =
    values.slice(-12).length >= 2 ? values.slice(-12) : [values[0] ?? 0, values[0] ?? 0];
  const min = Math.min(...points);
  const max = Math.max(...points);
  const range = max - min || 1;
  return points
    .map(
      (value, index) =>
        `${(index / (points.length - 1)) * 100},${28 - ((value - min) / range) * 24}`,
    )
    .join(" ");
}

export const TrendSpark = forwardRef<SVGSVGElement, TrendSparkProps>(function TrendSpark(
  { values, label, tone = "neutral", className, ...props },
  ref,
) {
  const points = pointsFor(values);
  return (
    <>
      <StyleSheet libraryId="react-component-library:TrendSpark" version="1.0.4" css={styles} />
      <svg
        {...props}
        ref={ref}
        role="img"
        aria-label={label}
        viewBox="0 0 100 32"
        preserveAspectRatio="none"
        className={`${toneClass[tone]} ${className ?? ""}`.trim()}
        data-rcl-trend-spark
      >
        <polyline points={points} fill="none" vectorEffect="non-scaling-stroke" />
      </svg>
    </>
  );
});
