import { DirtyStateGuard, type DirtyStateGuardProps } from "./DirtyStateGuard";

type StoryArgs = Omit<
  DirtyStateGuardProps,
  "onLeave" | "onSave" | "onDiscard" | "onAction" | "onOpenChange" | "renderPrompt"
>;

type StoryProps = {
  args: StoryArgs;
  log: (name: string, ...eventArgs: unknown[]) => void;
};

// A save that never settles keeps the guard in its saving state.
const neverSettles = () => new Promise<void>(() => undefined);

/** The guard with its handlers wired to the story log. */
export function Guard({ args, log }: StoryProps) {
  return (
    <DirtyStateGuard
      {...args}
      onAction={(action) => log("action", action)}
      onLeave={() => log("leave")}
    />
  );
}

/** The guard while the host's save request is still in flight. */
export function SavingGuard({ args, log }: StoryProps) {
  return (
    <DirtyStateGuard {...args} onSave={neverSettles} onAction={(action) => log("action", action)} />
  );
}
