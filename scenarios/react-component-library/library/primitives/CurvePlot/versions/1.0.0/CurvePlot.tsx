/**
 * @libraryId react-component-library:CurvePlot
 * @displayName CurvePlot
 * @description Plots a cubic-bezier easing curve and its animated progress point.
 * @version 1.0.0
 * @tags ["motion","visualization"]
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:CurvePlot
 * @vrooliComponentSourceSlot motion.curve-plot */
import type { SVGProps } from "react";
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";

export type CubicBezier = readonly [x1: number, y1: number, x2: number, y2: number];

export interface CurvePlotProps extends Omit<SVGProps<SVGSVGElement>, "children" | "role" | "viewBox" | "points"> {
  points: CubicBezier;
  label: string;
}

const styles = `
[data-rcl-curve-plot] { display: block; inline-size: 100%; max-inline-size: 20rem; overflow: visible; color: var(--color-primary); }
[data-rcl-curve-plot] [data-curve-grid] { stroke: var(--color-border); stroke-width: 1; vector-effect: non-scaling-stroke; }
[data-rcl-curve-plot] [data-curve-path] { fill: none; stroke: currentColor; stroke-linecap: round; stroke-width: 2.5; vector-effect: non-scaling-stroke; }
[data-rcl-curve-plot] [data-curve-handle] { fill: var(--color-muted-foreground); }
[data-rcl-curve-plot] [data-curve-endpoint] { fill: var(--color-surface); stroke: currentColor; stroke-width: 2; vector-effect: non-scaling-stroke; }
[data-rcl-curve-plot] [data-curve-dot] { fill: currentColor; }
@media (prefers-reduced-motion: reduce) { [data-rcl-curve-plot] animate { display: none; } }
`;

const inset = 9;
const span = 82;
const coordinate = (value: number) => Number(value.toFixed(2));

function xAt(value: number): number {
  return coordinate(inset + value * span);
}

function yAt(value: number, [, y1, , y2]: CubicBezier): number {
  const minY = Math.min(0, y1, y2, 1);
  const maxY = Math.max(0, y1, y2, 1);
  return coordinate(inset + ((maxY - value) / (maxY - minY || 1)) * span);
}

function curvePath(points: CubicBezier): string {
  const [x1, y1, x2, y2] = points;
  return `M ${xAt(0)} ${yAt(0, points)} C ${xAt(x1)} ${yAt(y1, points)} ${xAt(x2)} ${yAt(y2, points)} ${xAt(1)} ${yAt(1, points)}`;
}

function bezier(a: number, b: number, t: number): number {
  const inverse = 1 - t;
  return 3 * inverse * inverse * t * a + 3 * inverse * t * t * b + t * t * t;
}

function progressSamples([x1, y1, x2, y2]: CubicBezier): { times: string; xs: string; ys: string } {
  const samples = Array.from({ length: 21 }, (_, index) => {
    const time = index / 20;
    let low = 0;
    let high = 1;
    for (let step = 0; step < 16; step += 1) {
      const middle = (low + high) / 2;
      if (bezier(x1, x2, middle) < time) low = middle;
      else high = middle;
    }
    const parameter = (low + high) / 2;
    return [time, xAt(time), yAt(bezier(y1, y2, parameter), [x1, y1, x2, y2])];
  });
  return {
    times: samples.map(([time]) => time).join(";"),
    xs: samples.map(([, x]) => x).join(";"),
    ys: samples.map(([, , y]) => y).join(";"),
  };
}

export function CurvePlot({ points, label, ...props }: CurvePlotProps) {
  const [x1, , x2] = points;
  if (!points.every(Number.isFinite) || x1 < 0 || x1 > 1 || x2 < 0 || x2 > 1) {
    throw new RangeError("CurvePlot requires finite points and x control points from 0 to 1.");
  }
  const path = curvePath(points);
  const samples = progressSamples(points);
  const curveName = `cubic-bezier(${points.join(", ")})`;
  return (
    <>
      <StyleSheet libraryId="react-component-library:CurvePlot" version="1.0.0" css={styles} />
      <svg
        {...props}
        role="img"
        aria-label={`${label}: ${curveName}`}
        data-testid="motion.curve-plot"
        data-rcl-curve-plot
        viewBox="0 0 100 100"
      >
        <path data-curve-grid d={`M ${inset} ${inset} V ${inset + span} H ${inset + span}`} />
        <path data-curve-grid d={`M ${inset} ${inset + span / 2} H ${inset + span}`} strokeDasharray="2 4" />
        <path data-curve-path d={path} />
        <circle data-curve-endpoint cx={xAt(0)} cy={yAt(0, points)} r="3" />
        <circle data-curve-endpoint cx={xAt(1)} cy={yAt(1, points)} r="3" />
        <circle data-curve-dot cx={xAt(0)} cy={yAt(0, points)} r="3">
          <animate attributeName="cx" values={samples.xs} keyTimes={samples.times} dur="1600ms" repeatCount="indefinite" />
          <animate attributeName="cy" values={samples.ys} keyTimes={samples.times} dur="1600ms" repeatCount="indefinite" />
        </circle>
      </svg>
    </>
  );
}
