import { useState } from "react";
import { NumberField, type NumberFieldProps } from "./NumberField";

type StoryArgs = Omit<
  NumberFieldProps,
  "onChange" | "decreaseIcon" | "increaseIcon" | "className" | "style" | "testId"
>;

type StoryProps = {
  args: StoryArgs;
  log: (name: string, ...eventArgs: unknown[]) => void;
};

/** The field as its owner wires it: the committed value lives outside and comes back through `onChange`. */
export function Stepper({ args, log }: StoryProps) {
  const [value, setValue] = useState(args.value);
  return (
    <NumberField
      {...args}
      value={value}
      onChange={(next) => {
        setValue(next);
        log("change", next);
      }}
    />
  );
}
