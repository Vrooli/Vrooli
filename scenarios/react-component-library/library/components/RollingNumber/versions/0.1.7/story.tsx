import { useEffect, useState } from "react";
import { RollingNumber } from "./RollingNumber";

type Args = Parameters<typeof RollingNumber>[0];

/** Feeds the component a value that climbs, so only the changed digit rolls while the rest hold still. */
export function Ticking({ args }: { args: Args }) {
  const [step, setStep] = useState(0);
  useEffect(() => {
    const timer = window.setInterval(() => setStep((current) => current + 1), 1600);
    return () => window.clearInterval(timer);
  }, []);
  return <RollingNumber {...args} value={(args.value ?? 0) + step} />;
}
