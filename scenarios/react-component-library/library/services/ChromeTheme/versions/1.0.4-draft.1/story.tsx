import { useEffect, useSyncExternalStore, type CSSProperties, type ReactNode } from "react";
import { chromeTheme, StatusBarFill, useChromeContribution } from "./ChromeTheme";

/** The service is a module singleton, so every specimen releases what it claimed when it unmounts. */
const SAFE_TOP = { "--rcl-safe-top": "24px" } as CSSProperties;

/**
 * The strip is decorative (aria-hidden), so on its own a page holds nothing
 * for assistive technology or a test to read. This announces which claim owns
 * the status bar without painting any text next to the subject.
 */
function Owner() {
  const resolved = useSyncExternalStore(
    (listener) => chromeTheme.subscribe(listener),
    () => chromeTheme.current(),
    () => chromeTheme.current(),
  );
  return (
    <output
      aria-label={`Status bar owner: ${resolved ? (resolved.source ?? "base") : "unclaimed"}`}
    />
  );
}

function Base({ color }: { color: string }) {
  useEffect(() => {
    chromeTheme.setBase({ statusColor: color });
    return () => chromeTheme.setBase(null);
  }, [color]);
  return null;
}

function Claim({
  id,
  priority,
  color,
  fill,
}: {
  id: string;
  priority: number;
  color: string;
  fill?: string;
}) {
  useChromeContribution({ statusColor: color, fillColor: fill }, { key: id, priority });
  return null;
}

/** The strip a host renders first in its frame. The resolved colour lands in the page head and on the document element, not in the strip. */
function Frame({ children }: { children?: ReactNode }) {
  return (
    <>
      <StatusBarFill testId="services.chrome-theme" style={SAFE_TOP} />
      {children}
      <Owner />
    </>
  );
}

/** A base colour with one higher-priority contributor over it: resting chrome underneath, an urgent surface claiming the notch. */
export function Default() {
  return (
    <Frame>
      <Base color="#0f172a" />
      <Claim id="story-danger" priority={90} color="#3f0d0d" fill="rgb(69 10 10 / 0.55)" />
    </Frame>
  );
}

/** Nothing outranks the base, so the resting colour shows. */
export function BaseOnly() {
  return (
    <Frame>
      <Base color="#0f172a" />
    </Frame>
  );
}

/** Two claims at once: the more urgent surface wins, not the most recent one. */
export function HighestPriorityWins() {
  return (
    <Frame>
      <Base color="#0f172a" />
      <Claim id="urgent" priority={90} color="#3f0d0d" />
      <Claim id="info" priority={10} color="#082f49" />
    </Frame>
  );
}

/** Equal priorities break on key, so the result does not depend on registration order. */
export function TieBreaksOnKey() {
  return (
    <Frame>
      <Claim id="b-claim" priority={50} color="#082f49" />
      <Claim id="a-claim" priority={50} color="#3f0d0d" />
    </Frame>
  );
}

/** No base and no claim: the strip stays transparent and nothing is written to the page. */
export function Unclaimed() {
  return <Frame />;
}
