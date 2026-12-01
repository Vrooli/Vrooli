import { useCallback } from "react";
import { Combobox, type ComboboxProps } from "./Combobox";

type StoryArgs = Omit<ComboboxProps, "loadOptions" | "onChange" | "onCreate">;

type StoryProps = {
  args: StoryArgs;
  log: (name: string, ...eventArgs: unknown[]) => void;
};

/** The field with a creation handler, which "Create" needs before it offers the action. */
export function Creatable({ args, log }: StoryProps) {
  return (
    <Combobox
      {...args}
      onChange={(value) => log("change", value)}
      onCreate={(label) => log("create", label)}
    />
  );
}

/** The remote path: the same options arrive through `loadOptions` instead of the `options` prop. */
export function Remote({ args, log }: StoryProps) {
  const { options = [], ...props } = args;
  const loadOptions = useCallback(() => Promise.resolve(options), [options]);
  return (
    <Combobox {...props} loadOptions={loadOptions} onChange={(value) => log("change", value)} />
  );
}
