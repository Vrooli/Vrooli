/**
 * @libraryId react-component-library:SampleSeries
 * @displayName SampleSeries
 * @description A six-point series beside a figure; authored series are stamped illustrative and drawn dashed with hollow points.
 * @version 0.1.3
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:SampleSeries */
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";

export interface SampleSeriesProps {
  series: number[];
  /** An authored series draws dashed with hollow points; it is a drawing, not a trend. */
  illustrative: boolean;
  /** Text alternative. Without it the drawing is decorative and hidden from assistive technology, because a figure beside it says what it means. */
  label?: string;
  className?: string;
}

const styles = `
  [data-rcl-sample-series] { display: block; margin: 0.35em 0 0.3em; color: var(--color-muted-foreground); }
  [data-rcl-sample-series="illustrative"] { color: color-mix(in srgb, var(--color-foreground) 55%, var(--provenance-sample)); }
`;

/** A six-point series beside a figure. Authored series are stamped illustrative and drawn dashed so nothing downstream mistakes them for a trend. */
export const SampleSeries = withClassName(function SampleSeries({
  series,
  illustrative,
  label,
  className,
}: SampleSeriesProps) {
  if (series.length < 2) return null;
  const width = 120;
  const height = 28;
  const min = Math.min(...series);
  const max = Math.max(...series);
  const span = max - min || 1;
  const points = series.map(
    (value, i) =>
      [
        4 + (i / (series.length - 1)) * (width - 8),
        height - 4 - ((value - min) / span) * (height - 8),
      ] as const,
  );
  const path = points
    .map(([x, y], i) => `${i === 0 ? "M" : "L"}${x.toFixed(1)} ${y.toFixed(1)}`)
    .join(" ");
  return (
    <>
      <StyleSheet libraryId="react-component-library:SampleSeries" version="0.1.3" css={styles} />
      <svg
        data-rcl-sample-series={illustrative ? "illustrative" : "measured"}
        data-illustrative={illustrative || undefined}
        className={className}
        viewBox={`0 0 ${width} ${height}`}
        width={width}
        height={height}
        role={label ? "img" : undefined}
        aria-label={label}
        aria-hidden={label ? undefined : "true"}
      >
        <path
          d={path}
          fill="none"
          stroke="currentColor"
          strokeWidth="1.4"
          strokeDasharray={illustrative ? "3 4" : undefined}
          strokeLinecap="round"
        />
        {points.map(([x, y], i) => (
          <circle
            key={i}
            cx={x}
            cy={y}
            r="2"
            fill={illustrative ? "none" : "currentColor"}
            stroke="currentColor"
            strokeWidth="1"
          />
        ))}
      </svg>
    </>
  );
});
