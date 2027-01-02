// Direct fixtures cover ordinary variants; one specimen checks host token fallback.
import { useEffect, useRef, type CSSProperties } from "react";
import { Progress } from "./Progress";

/** The track falls back to the host's canonical border token when no subtle token exists. */
export function BorderTokenFallback() {
  const container = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const frame = requestAnimationFrame(() => {
      const progress = container.current?.querySelector<HTMLElement>(
        "[data-testid='primitives.progress']",
      );
      const track = container.current?.querySelector<HTMLElement>("[data-rcl-progress-track]");
      if (progress && track)
        progress.dataset.trackBackground = getComputedStyle(track).backgroundColor;
    });
    return () => cancelAnimationFrame(frame);
  }, []);

  return (
    <div
      ref={container}
      data-testid="primitives.progress.border-fallback"
      style={
        { "--color-border": "rgb(7, 11, 13)", "--color-border-subtle": "initial" } as CSSProperties
      }
    >
      <Progress label="Disk utilization" value={70} showValue={false} />
    </div>
  );
}
export {};
