import type { ReactNode } from "react";

import { HandednessProvider } from "@vrooli/react-component-library/useHandedness/1";
import { SwipeActions, type SwipeAction, type SwipeActionsProps } from "./SwipeActions";

type ActionArg = Omit<SwipeAction, "icon" | "onSelect">;
type StoryProps = {
  args: Omit<SwipeActionsProps, "actions"> & { actions: ActionArg[] };
  log: (name: string, ...eventArgs: unknown[]) => void;
};

/** Marks are React nodes, which args cannot carry; the action id picks one. */
const marks: Record<string, ReactNode> = {
  unread: <circle cx="12" cy="12" r="5" fill="currentColor" />,
  close: <path d="M6 6l12 12M18 6L6 18" />,
  archive: <path d="M4 7h16v4H4zM6 11v8h12v-8" />,
};

function Mark({ id }: { id: string }) {
  return (
    <svg
      viewBox="0 0 24 24"
      width="20"
      height="20"
      fill="none"
      stroke="currentColor"
      strokeWidth={2}
      aria-hidden="true"
    >
      {marks[id] ?? <circle cx="12" cy="12" r="4" />}
    </svg>
  );
}

/** Actions need select handlers and marks; the specimen logs the handlers. */
export function Row({ args, log }: StoryProps) {
  const actions = args.actions.map((action) => ({
    ...action,
    icon: <Mark id={action.id} />,
    onSelect: () => log("select", action.id),
  }));
  return <SwipeActions {...args} actions={actions} />;
}

/** Reveal follows the reach side, so the specimen is the handedness provider. */
export function EndAnchored(props: StoryProps) {
  return (
    <HandednessProvider value="inline-end">
      <Row {...props} />
    </HandednessProvider>
  );
}
