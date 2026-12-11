import { CommandButton, type CommandButtonProps } from "./CommandButton";

type Args = { args: CommandButtonProps };

/**
 * Each specimen binds the one thing args cannot carry, an async action, to the
 * outcome the story is about. Everything else is the story's own args.
 */
export function Succeeds({ args }: Args) {
  return <CommandButton {...args} action={() => Promise.resolve("saved")} />;
}

export function Fails({ args }: Args) {
  return <CommandButton {...args} action={() => Promise.reject(new Error("Could not save"))} />;
}

/** An action that never settles holds the pending state for inspection. */
export function Pending({ args }: Args) {
  return <CommandButton {...args} action={() => new Promise(() => undefined)} />;
}
