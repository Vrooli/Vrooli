import { useState } from "react";
import ColorPicker, { type ColorPickerProps } from "./ColorPicker";

type StoryArgs = Pick<
  ColorPickerProps,
  "palette" | "value" | "recentColors" | "labels" | "allowGradient"
>;

type StoryProps = {
  args: StoryArgs;
  log: (name: string, ...eventArgs: unknown[]) => void;
};

/** The picker as a consumer wires it: the value and the recents list live outside the control. */
export function Picker({ args, log }: StoryProps) {
  const [value, setValue] = useState(args.value);
  const [recents, setRecents] = useState<readonly string[]>(args.recentColors ?? []);
  return (
    <ColorPicker
      {...args}
      value={value}
      recentColors={recents}
      onChange={(next) => {
        setValue(next);
        log("change", next);
      }}
      onRecordRecent={(color) => {
        setRecents((current) => [color, ...current.filter((entry) => entry !== color)].slice(0, 5));
        log("recordRecent", color);
      }}
    />
  );
}
