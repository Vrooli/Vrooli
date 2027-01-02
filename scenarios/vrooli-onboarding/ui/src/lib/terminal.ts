/** The same product in a terminal. Its lines come from its own list of commands, so this page cannot promise one that is gone. */
export interface Command {
  line: string;
  says: string;
}

const SHOWN: readonly [group: string, commands: string[]][] = [
  ["setup", ["show", "export", "recovery"]],
  ["library", ["overview", "list", "changes"]],
  ["job", ["repeats"]],
];

export async function terminalLines(): Promise<Command[]> {
  const { name, groups } = await import("../../../cli/manifest.json");
  return SHOWN.flatMap(([id, wanted]) => {
    const commands: { name: string; description: string }[] = groups.find((group) => group.name === id)?.commands ?? [];
    return wanted.flatMap((one) => commands.filter((command) => command.name === one).map(({ description }) => ({ line: `${name} ${id} ${one}`, says: description })));
  });
}
