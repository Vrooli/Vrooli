import { CommandPalette, type CommandPaletteProps } from "./CommandPalette";

type StoryProps = {
  args: Omit<CommandPaletteProps, "commands"> & {
    commands?: Array<Omit<NonNullable<CommandPaletteProps["commands"]>[number], "run">>;
  };
  log: (name: string, ...eventArgs: unknown[]) => void;
};

/**
 * Commands in args are plain data; the specimen supplies the callbacks args
 * cannot carry, so running a command or retrying is observable in the log.
 */
export function Palette({ args, log }: StoryProps) {
  return (
    <CommandPalette
      {...args}
      commands={args.commands?.map((command) => ({
        ...command,
        run: () => log("run", command.id),
      }))}
      onRetry={() => log("retry")}
    />
  );
}
