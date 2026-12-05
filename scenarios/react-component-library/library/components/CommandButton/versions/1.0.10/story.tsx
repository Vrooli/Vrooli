import { CommandButton } from "./CommandButton";

type Args = StoryHarnessProps<{ label?: string }>;

const label = (args: Args["args"]) => args.label ?? "Save changes";

export function Idle({ args }: Args) {
  return <CommandButton>{label(args)}</CommandButton>;
}

export function Succeeds({ args }: Args) {
  return <CommandButton action={() => Promise.resolve("saved")}>{label(args)}</CommandButton>;
}

export function Fails({ args }: Args) {
  return (
    <CommandButton action={() => Promise.reject(new Error("Could not save"))}>
      {label(args)}
    </CommandButton>
  );
}

/** An action that never settles holds the pending state for inspection. */
export function Pending({ args }: Args) {
  return <CommandButton action={() => new Promise(() => undefined)}>{label(args)}</CommandButton>;
}
