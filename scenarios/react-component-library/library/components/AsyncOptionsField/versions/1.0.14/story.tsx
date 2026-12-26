import { useCallback } from "react";
import { AsyncOptionsField, type AsyncOptionsFieldProps } from "./AsyncOptionsField";

type StoryArgs = Omit<AsyncOptionsFieldProps, "loadOptions" | "onChange">;

type StoryProps = {
  args: StoryArgs;
  log: (name: string, ...eventArgs: unknown[]) => void;
};

// The field reloads whenever `loadOptions` changes identity, so the remote
// stand-ins are stable references rather than inline closures.
const neverAnswers = () => new Promise<never>(() => undefined);
const alwaysRejects = () => Promise.reject(new Error("The options service is unavailable."));

/** The remote answers with the options the story supplies. */
export function Field({ args, log }: StoryProps) {
  const loadOptions = useCallback(
    () => Promise.resolve(args.initialOptions ?? []),
    [args.initialOptions],
  );
  return (
    <AsyncOptionsField
      {...args}
      loadOptions={loadOptions}
      onChange={(value) => log("change", value)}
    />
  );
}

/** The remote has not answered yet, so the request stays in flight. */
export function PendingField({ args }: StoryProps) {
  return <AsyncOptionsField {...args} loadOptions={neverAnswers} />;
}

/** The remote rejects every attempt. */
export function FailingField({ args }: StoryProps) {
  return <AsyncOptionsField {...args} loadOptions={alwaysRejects} />;
}
