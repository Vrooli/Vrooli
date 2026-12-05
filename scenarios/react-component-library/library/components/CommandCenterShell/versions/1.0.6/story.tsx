import { CommandCenterShell, type CommandCenterShellProps } from "./CommandCenterShell";

/** Controls are buttons, which JSON args cannot carry: two beside the title. */
export function WithControls({ args }: { args: CommandCenterShellProps }) {
  return (
    <CommandCenterShell
      {...args}
      controls={
        <>
          <button type="button">Refresh</button>
          <button type="button">Export</button>
        </>
      }
    />
  );
}
