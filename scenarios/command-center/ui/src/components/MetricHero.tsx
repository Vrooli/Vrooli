import { forwardRef } from "react";
import { HeroReadout } from "@vrooli/react-component-library/HeroReadout/0";
import type { Reading } from "../lib/api";
import { SetpointTarget } from "./SetpointTarget";
import { TrendIndicator } from "./TrendIndicator";

interface MetricHeroProps {
  reading: Reading | null;
  emptyReason?: string;
}

export const MetricHero = forwardRef<HTMLDivElement, MetricHeroProps>(function MetricHero({ reading, emptyReason }, ref) {
  return (
    <div ref={ref} className="cc-hero">
      <HeroReadout reading={reading} emptyReason={emptyReason} />
      {reading && <SetpointTarget reading={reading} />}
      {reading && <TrendIndicator trend={reading.trend} />}
    </div>
  );
});
