import { PreviewDock } from "./PreviewDock";

type StoryProps = { args: { label?: string } };

/** The dock's controls are slot content: plain buttons, left unstyled. */
const CONTROLS = ["Focus", "Canvas", "Desktop · 100%"];
const MANY_CONTROLS = [
  ...CONTROLS,
  "Tablet · 100%",
  "Phone · 100%",
  "Fit width",
  "Zoom in",
  "Zoom out",
];

function Dock({ args, controls }: StoryProps & { controls: readonly string[] }) {
  return (
    <PreviewDock {...args}>
      {controls.map((control) => (
        <button key={control} type="button">
          {control}
        </button>
      ))}
    </PreviewDock>
  );
}

export const Controls = ({ args }: StoryProps) => <Dock args={args} controls={CONTROLS} />;
export const ManyControls = ({ args }: StoryProps) => <Dock args={args} controls={MANY_CONTROLS} />;
