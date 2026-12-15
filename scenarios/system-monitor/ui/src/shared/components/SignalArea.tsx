interface SignalAreaProps {
  id: string;
  width: number;
  color: string;
  area: string;
}

// Apply the spectrum and fade once, independent of sample count.
// Only closed runs participate in the fill. The measured line stays separate.
export function SignalArea({ id, width, color, area }: SignalAreaProps) {
  return <>
    <defs>
      <linearGradient id={id + '-spectrum'} gradientUnits="userSpaceOnUse" x2={width}>
        <stop stopColor="var(--color-gpu)" />
        <stop offset=".42" stopColor="var(--focus-blue)" />
        <stop offset=".65" stopColor="var(--color-primary)" />
        <stop offset="1" stopColor={color} />
      </linearGradient>
      {area && <>
        <linearGradient id={id + '-fade'} x2="0" y2="1">
          <stop stopColor="white" stopOpacity=".54" />
          <stop offset=".68" stopColor="white" stopOpacity=".28" />
          <stop offset="1" stopColor="white" stopOpacity=".015" />
        </linearGradient>
        {/* Fade across the measured height, even in low-utilization windows. */}
        <mask id={id + '-falloff'} maskContentUnits="objectBoundingBox">
          <rect width="1" height="1" fill={`url(#${id}-fade)`} />
        </mask>
      </>}
    </defs>
    {area && <path d={area} fill={`url(#${id}-spectrum)`} mask={`url(#${id}-falloff)`} />}
  </>;
}
