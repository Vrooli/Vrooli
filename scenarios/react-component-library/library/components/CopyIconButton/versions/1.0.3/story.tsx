import { CopyIconButton, type CopyIconButtonProps } from "./CopyIconButton";

type StoryProps = {
  args: CopyIconButtonProps;
  log: (name: string, ...eventArgs: unknown[]) => void;
};

/**
 * The clipboard write is the one thing a preview must not do for real, so a press
 * resolves through a stub that reports the outcome the story is about.
 */
function Writing({ args, log, succeeds }: StoryProps & { succeeds: boolean }) {
  return (
    <CopyIconButton
      {...args}
      writeText={(text) => {
        log(succeeds ? "copy" : "copy-failed", text);
        return succeeds;
      }}
    />
  );
}

/** A press whose write succeeds. */
export function Copies(props: StoryProps) {
  return <Writing {...props} succeeds />;
}

/** A press whose write is refused. */
export function CopyRefused(props: StoryProps) {
  return <Writing {...props} succeeds={false} />;
}
