import type { ReactNode } from "react";
import { Tooltip, TooltipContent, TooltipTrigger, type TooltipProps } from "./Tooltip";

type StoryProps = { args: Omit<TooltipProps, "children"> };

/** Tooltip is a compound component: the trigger it describes and its content are one fixture. */
function Described({ args, children }: StoryProps & { children?: ReactNode }) {
  return (
    <Tooltip {...args}>
      <TooltipTrigger>Maya Chen</TooltipTrigger>
      <TooltipContent>{children}</TooltipContent>
    </Tooltip>
  );
}

export function Identity({ args }: StoryProps) {
  return <Described args={args}>Maya Chen · Online</Described>;
}

export function EmptyContent({ args }: StoryProps) {
  return <Described args={args}>{null}</Described>;
}

export function LongContent({ args }: StoryProps) {
  return (
    <Described args={args}>
      Maya Chen is the owner of this workspace, signed in on three devices, and last active a few
      minutes ago from the Berlin office network.
    </Described>
  );
}
