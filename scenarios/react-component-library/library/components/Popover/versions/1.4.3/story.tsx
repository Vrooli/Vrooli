import type { ReactNode } from "react";
import { Popover, PopoverParts, type PopoverProps } from "./Popover";

type StoryProps = { args: Omit<PopoverProps, "children"> };

/** Popover is a compound component: the trigger it anchors to and its content are one fixture. */
function Anchored({ args, children }: StoryProps & { children?: ReactNode }) {
  return (
    <Popover {...args}>
      <PopoverParts.Trigger aria-label="Open workspace details">
        Workspace details
      </PopoverParts.Trigger>
      <PopoverParts.Content aria-label="Workspace details" initialFocus="first">
        {children}
      </PopoverParts.Content>
    </Popover>
  );
}

const padded = { display: "grid", gap: "var(--space-xs)", padding: "var(--space-sm)" };

export function Details({ args }: StoryProps) {
  return (
    <Anchored args={args}>
      <div style={padded}>
        <strong>Design system</strong>
        <span>Shared tokens and reusable components.</span>
        <button type="button">Open workspace</button>
      </div>
    </Anchored>
  );
}

export function EmptyContent({ args }: StoryProps) {
  return <Anchored args={args}>{null}</Anchored>;
}

export function LongContent({ args }: StoryProps) {
  return (
    <Anchored args={args}>
      <div style={padded}>
        <span>
          Review and apply every pending workspace configuration change before publishing the next
          adoption report to all collaborators.
          release-2026-11-26-rollout-summary-0123456789abcdef0123456789abcdef
        </span>
      </div>
    </Anchored>
  );
}

/** An inline anchor only exists inside phrasing content, so the specimen is a bare paragraph. */
export function InlineAnchor({ args }: StoryProps) {
  return (
    <p style={{ margin: 0 }}>
      <Popover {...args}>
        <PopoverParts.Trigger aria-label="Open cutoff details">Cutoff details</PopoverParts.Trigger>
        <PopoverParts.Content aria-label="Cutoff details">
          <div style={padded}>
            <span>4:53 AM your time</span>
          </div>
        </PopoverParts.Content>
      </Popover>
    </p>
  );
}
