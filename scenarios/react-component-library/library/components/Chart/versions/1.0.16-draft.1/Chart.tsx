/**
 * @libraryId react-component-library:Chart
 * @displayName Chart
 * @description The responsive chart framework standardizing axes, legends, tooltips, value formatting, selection, theme integration, keyboard summaries, and every generic data state around a pluggable rendering engine.
 * @version 1.0.16-draft.1
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";

/** @vrooliComponentSource react-component-library:Chart */
import { useStrings } from "@vrooli/react-component-library/useLocale/1";
import { useId, useMemo, useState, type CSSProperties, type ReactNode } from "react";
import {
  AsyncBoundary,
  type AsyncBoundaryStatus,
} from "@vrooli/react-component-library/AsyncBoundary/1";
import { useElementRect } from "@vrooli/react-component-library/useElementRect/2";
import { useLocale } from "@vrooli/react-component-library/useLocale/1";

export type ChartPresentation = "contained" | "immersive";
export type ChartLevel = "controller" | "compound" | "convenience";
export type ChartPart = "plot" | "axis" | "legend" | "tooltip" | "annotation";
export type ChartStatus = AsyncBoundaryStatus | "empty";

export interface ChartDatum {
  id: string;
  label: string;
  value: number;
  detail?: string;
  provenance?: "measured" | "cached" | "sample" | "absent";
}

export interface ChartProps {
  data: ChartDatum[];
  title: string;
  description?: string;
  status?: ChartStatus;
  presentation?: ChartPresentation;
  valueFormatter?: (value: number, locale: string) => string;
  onRetry?: () => void | Promise<void>;
  emptyMessage?: ReactNode;
  className?: string;
  style?: CSSProperties;
  height?: number;
}

const styles = `
[data-rcl-chart] { min-inline-size: min(16rem, 100%); color: var(--color-foreground); overflow-wrap: break-word; }
[data-rcl-chart-surface] { position: relative; min-inline-size: 0; overflow: hidden; border: 1px solid var(--color-border); border-radius: var(--radius-panel); background: var(--color-surface); box-shadow: var(--elev-raised); }
[data-rcl-chart-surface][data-presentation="immersive"] { border-inline: 0; border-radius: 0; box-shadow: none; background: transparent; }
[data-rcl-chart-header] { display: flex; align-items: end; justify-content: space-between; gap: var(--space-md); padding: var(--space-lg) var(--space-lg) var(--space-sm); }
[data-rcl-chart-heading] { min-inline-size: 0; flex: 1 1 0; }
[data-rcl-chart-kicker] { display: block; margin-block-end: 6px; color: var(--color-muted-foreground); font: var(--text-label); letter-spacing: .12em; text-transform: uppercase; }
[data-rcl-chart-title] { margin: 0; font: var(--text-heading); letter-spacing: -.03em; }
[data-rcl-chart-description] { max-inline-size: 38rem; margin: 6px 0 0; color: var(--color-muted-foreground); font: var(--text-body); }
[data-rcl-chart-plot] { position: relative; min-block-size: clamp(16rem, 34vh, 24rem); padding: var(--space-sm) var(--space-lg) 0; }
[data-rcl-chart-plot] svg { display: block; inline-size: 100%; block-size: clamp(16rem, 34vh, 24rem); overflow: visible; }
[data-rcl-chart-grid] { stroke: var(--color-border); stroke-opacity: .7; stroke-dasharray: 3 6; vector-effect: non-scaling-stroke; }
/* Tick labels are HTML over the stretched svg: svg text cannot wrap or end in an ellipsis, and the stretch distorts it. */
[data-rcl-chart-canvas] { --rcl-chart-gutter: 3.25rem; position: relative; padding-inline-start: var(--rcl-chart-gutter); }
[data-rcl-chart-tick] { position: absolute; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--color-muted-foreground); font: 600 var(--font-size-sm) / 1.2 var(--font-mono); pointer-events: none; }
[data-rcl-chart-tick][data-axis="y"] { inset-inline-start: 0; inline-size: calc(var(--rcl-chart-gutter) - var(--space-xs)); text-align: end; transform: translateY(-50%); }
[data-rcl-chart-tick][data-axis="x"] { inset-block-end: 0; text-align: center; transform: translateX(-50%); }
[data-rcl-chart-area] { fill: color-mix(in srgb, var(--color-primary) 12%, transparent); }
[data-rcl-chart-line] { fill: none; stroke: var(--color-primary); stroke-linecap: round; stroke-linejoin: round; stroke-width: 3; vector-effect: non-scaling-stroke; }
[data-rcl-chart-point] { fill: var(--color-surface); stroke: var(--color-primary); stroke-width: 3; vector-effect: non-scaling-stroke; }
[data-rcl-chart-point][data-provenance="sample"], [data-rcl-chart-point][data-provenance="absent"] { stroke-dasharray: 2 3; fill: transparent; }
[data-rcl-chart-point][data-selected="true"] { fill: var(--color-primary); stroke: var(--color-primary-foreground); stroke-width: 3; }
[data-rcl-chart-tooltip] { pointer-events: none; position: absolute; inset-block-start: var(--space-md); inset-inline-end: var(--space-lg); max-inline-size: 15rem; padding: var(--space-xs); border: 1px solid var(--color-border-strong); border-radius: var(--radius-control); background: var(--color-surface-raised); box-shadow: var(--elev-overlay); color: var(--color-foreground); font: var(--text-caption); }
[data-rcl-chart-tooltip] strong { display: block; margin-block-end: 2px; font-size: .8125rem; }
[data-rcl-chart-legend] { display: flex; flex-wrap: wrap; gap: var(--space-2xs); padding: var(--space-sm) var(--space-lg) var(--space-lg); border-block-start: 1px solid var(--color-border); }
[data-rcl-chart-surface][data-presentation="immersive"] [data-rcl-chart-legend] { border-block-start: 0; }
[data-rcl-chart-legend] button { min-block-size: 2.75rem; display: inline-flex; align-items: center; gap: 8px; min-inline-size: 0; max-inline-size: 100%; border: 1px solid var(--color-border); border-radius: var(--radius-control); padding: 0 10px; background: transparent; color: inherit; font: inherit; font-size: .8125rem; cursor: pointer; }
[data-rcl-chart-legend] button:hover { background: var(--color-surface-muted); }
[data-rcl-chart-legend-mark] { inline-size: 9px; block-size: 9px; border-radius: 50%; background: var(--color-primary); }
[data-rcl-chart-legend-value] { color: var(--color-muted-foreground); }
[data-rcl-chart-legend] button > span:not([data-rcl-chart-legend-mark]) { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }

/* The data table is the screen-reader twin of the plot and legend; it is visually hidden, not unstyled on screen. */
[data-rcl-chart-table] { position: absolute; inline-size: 1px; block-size: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
[data-rcl-chart-plot] > [data-rcl-chart-annotation] { margin-inline: 0; }
[data-rcl-chart-annotation] { margin: 0 var(--space-lg) var(--space-lg); padding: var(--space-xs); border-inline-start: 3px solid var(--color-primary); background: var(--color-surface-muted); color: color-mix(in srgb, var(--color-muted-foreground) 65%, var(--color-foreground)); font: var(--text-caption); }
@media (max-width: 30rem) { [data-rcl-chart-header] { display: grid; grid-template-columns: minmax(0, 1fr); align-items: start; padding: var(--space-md) var(--space-md) var(--space-sm); } [data-rcl-chart-tooltip] { position: static; max-inline-size: none; margin-block-start: var(--space-sm); } [data-rcl-chart-plot] { min-block-size: 13rem; padding-inline: var(--space-sm); } [data-rcl-chart-plot] svg { block-size: 13rem; } [data-rcl-chart-legend] { padding-inline: var(--space-md); } [data-rcl-chart-legend] button { flex: 1 1 8rem; justify-content: center; } [data-rcl-chart-annotation] { margin-inline: var(--space-md); } }


`;

const defaultFormatter = (value: number, locale: string) =>
  new Intl.NumberFormat(locale, { maximumFractionDigits: 1 }).format(value);

export const Chart = withClassName(function Chart({
  data,
  title,
  description,
  status = "success",
  presentation = "contained",
  valueFormatter = defaultFormatter,
  onRetry,
  emptyMessage = "There is not enough information to draw this view yet.",
  className,
  style,
  height = 320,
}: ChartProps) {
  const libraryStrings = useStrings();
  description =
    description ??
    libraryStrings(
      "visualization.chart.explore-the-trend-and-select-a-point-for-its-exa",
      "Explore the trend and select a point for its exact value.",
    );
  const strings = useStrings();
  const locale = useLocale();
  const [plotElement, setPlotElement] = useState<HTMLElement | null>(null);
  const rect = useElementRect(plotElement);
  const [selected, setSelected] = useState<string | null>(data.at(-1)?.id ?? null);
  const titleId = useId();
  const boundaryStatus = status === "empty" ? "success" : status;
  const max = Math.max(...data.map((point) => point.value), 1);
  const min = Math.min(...data.map((point) => point.value), 0);
  const range = Math.max(max - min, 1);
  const width = Math.max(480, Math.round(rect?.width ?? 640));
  const padding = { left: 8, right: 16, top: 18, bottom: 34 };
  const plotWidth = width - padding.left - padding.right;
  const plotHeight = height - padding.top - padding.bottom;
  const points = data.map((point, index) => ({
    ...point,
    x: padding.left + (data.length <= 1 ? plotWidth / 2 : (index / (data.length - 1)) * plotWidth),
    y: padding.top + ((max - point.value) / range) * plotHeight,
  }));
  const line = points
    .map((point, index) => `${index === 0 ? "M" : "L"} ${point.x} ${point.y}`)
    .join(" ");
  const area =
    points.length > 0
      ? `${line} L ${points.at(-1)?.x ?? 0} ${height - padding.bottom} L ${points[0]?.x ?? 0} ${height - padding.bottom} Z`
      : "";
  const selectedPoint = points.find((point) => point.id === selected);
  const yTicks = useMemo(() => [max, min + range / 2, min], [max, min, range]);

  return (
    <div data-rcl-chart data-testid="visualization.chart" className={className} style={style}>
      <StyleSheet libraryId="react-component-library:Chart" version="1.0.16-draft.1" css={styles} />
      <AsyncBoundary
        status={boundaryStatus}
        retry={onRetry}
        errorTitle="Chart unavailable"
        error="We could not load this data. Try again when the source is available."
        offline={status === "offline"}
      >
        {status === "success" ||
        status === "refreshing" ||
        status === "stale" ||
        status === "partial-error" ? (
          <div data-rcl-chart-surface data-presentation={presentation}>
            <div data-rcl-chart-header>
              <div data-rcl-chart-heading>
                <span data-rcl-chart-kicker>
                  {strings("visualization.chart.performance-overview", "Performance overview")}
                </span>
                <h2 id={titleId} data-rcl-chart-title>
                  {title}
                </h2>
                <p data-rcl-chart-description>{description}</p>
              </div>
              {selectedPoint && (
                <div data-rcl-chart-tooltip role="status">
                  <strong>{selectedPoint.label}</strong>
                  {valueFormatter(selectedPoint.value, locale)}
                  {selectedPoint.detail ? ` · ${selectedPoint.detail}` : ""}
                </div>
              )}
            </div>
            <div ref={setPlotElement} data-rcl-chart-plot data-rcl-chart-part="plot">
              {data.length > 0 ? (
                <div data-rcl-chart-canvas>
                  <svg
                    role="img"
                    aria-labelledby={titleId}
                    viewBox={`0 0 ${width} ${height}`}
                    preserveAspectRatio="none"
                  >
                    {yTicks.map((tick) => {
                      const y = padding.top + ((max - tick) / range) * plotHeight;
                      return (
                        <g key={tick} data-rcl-chart-part="axis">
                          <line
                            data-rcl-chart-grid
                            x1={padding.left}
                            x2={width - padding.right}
                            y1={y}
                            y2={y}
                          />
                        </g>
                      );
                    })}
                    <path data-rcl-chart-area d={area} aria-hidden="true" />
                    <path data-rcl-chart-line d={line} />
                    {points.map((point) => (
                      <circle
                        key={point.id}
                        data-rcl-chart-point
                        data-provenance={point.provenance ?? "measured"}
                        data-rcl-chart-part="plot"
                        data-selected={point.id === selected ? "true" : "false"}
                        cx={point.x}
                        cy={point.y}
                        r={point.id === selected ? 6 : 4}
                        aria-hidden="true"
                      />
                    ))}
                  </svg>
                  <div aria-hidden="true">
                    {yTicks.map((tick) => (
                      <span
                        key={`y-${tick}`}
                        data-rcl-chart-tick
                        data-axis="y"
                        style={{
                          insetBlockStart: `${((padding.top + ((max - tick) / range) * plotHeight) / height) * 100}%`,
                        }}
                      >
                        {valueFormatter(tick, locale)}
                      </span>
                    ))}
                    {points.map((point) => (
                      <span
                        key={`${point.id}-label`}
                        data-rcl-chart-tick
                        data-axis="x"
                        style={{
                          insetInlineStart: `calc(var(--rcl-chart-gutter) + (100% - var(--rcl-chart-gutter)) * ${point.x / width})`,
                          inlineSize: `calc((100% - var(--rcl-chart-gutter)) * ${plotWidth / Math.max(points.length, 1) / width})`,
                        }}
                      >
                        {point.label}
                      </span>
                    ))}
                  </div>
                </div>
              ) : (
                <div data-rcl-chart-annotation data-rcl-chart-part="annotation">
                  {emptyMessage}
                </div>
              )}
            </div>
            {data.length > 0 && (
              <div
                data-rcl-chart-legend
                data-rcl-chart-part="legend"
                aria-label={strings("visualization.chart.chart-values", "Chart values")}
              >
                {data.map((point) => (
                  <button
                    data-testid="visualization.chart.point"
                    key={point.id}
                    type="button"
                    aria-pressed={point.id === selected}
                    onClick={() => setSelected(point.id)}
                  >
                    <span data-rcl-chart-legend-mark aria-hidden="true" />
                    <span>{point.label}</span>
                    <span data-rcl-chart-legend-value>{valueFormatter(point.value, locale)}</span>
                  </button>
                ))}
              </div>
            )}
            <table data-rcl-chart-table>
              <caption>{title} data</caption>
              <thead>
                <tr>
                  <th scope="col">{strings("visualization.chart.period", "Period")}</th>
                  <th scope="col">{strings("visualization.chart.value", "Value")}</th>
                </tr>
              </thead>
              <tbody>
                {data.map((point) => (
                  <tr key={point.id}>
                    <th scope="row">{point.label}</th>
                    <td>{valueFormatter(point.value, locale)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : status === "empty" ? (
          <div data-rcl-chart-annotation role="status">
            {emptyMessage}
          </div>
        ) : null}
      </AsyncBoundary>
    </div>
  );
});
