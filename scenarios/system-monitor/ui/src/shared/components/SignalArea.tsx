interface SignalAreaProps {
  id: string;
  width: number;
  baseline: number;
  color: string;
  area: string;
}

// Apply the spectrum and fading bands once, independent of sample count.
// Only closed runs participate in the fill. The measured line stays separate.
export function SignalArea({ id, width, baseline, color, area }: SignalAreaProps) {
  return <>
    <defs>
      <linearGradient id={id + '-spectrum'} gradientUnits="userSpaceOnUse" x2={width}>
        <stop stopColor="var(--color-gpu)" />
        <stop offset=".42" stopColor="var(--focus-blue)" />
        <stop offset=".65" stopColor="var(--color-primary)" />
        <stop offset="1" stopColor={color} />
      </linearGradient>
      <linearGradient id={id + '-fade'} x2="0" y2="1">
        <stop stopColor="white" stopOpacity=".68" />
        <stop offset="1" stopColor="white" stopOpacity="0" />
      </linearGradient>
      <pattern id={id + '-bands'} patternUnits="userSpaceOnUse" width={width} height={baseline / 32}>
        <rect width={width} height={baseline / 32} fill="white" fillOpacity=".57" />
        <rect width={width} height={baseline / 160} fill="white" />
      </pattern>
      {/* Fade over the observed extent, including low-utilization windows. */}
      <mask id={id + '-falloff'} maskContentUnits="objectBoundingBox">
        <rect width="1" height="1" fill={`url(#${id}-fade)`} />
      </mask>
      <mask id={id + '-wash'}>
        <rect width={width} height={baseline} fill={`url(#${id}-bands)`} />
      </mask>
    </defs>
    {area && <g mask={`url(#${id}-falloff)`}>
      <path d={area} fill={`url(#${id}-spectrum)`} mask={`url(#${id}-wash)`} />
    </g>}
  </>;
}
