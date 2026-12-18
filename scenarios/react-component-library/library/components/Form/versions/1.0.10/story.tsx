import { useState } from "react";
import { Form, type FormProps } from "./Form";
import { Button } from "@vrooli/react-component-library/Button/2";
import { FormField } from "@vrooli/react-component-library/FormField/1";
import { createFormStore, type FormPhase } from "@vrooli/react-component-library/FormStore/1";
import { Input } from "@vrooli/react-component-library/Input/1";

type StoryArgs = Pick<FormProps, "mode" | "title" | "description" | "aria-label" | "idleStatus">;

type StoryProps = { args: StoryArgs };

type Settings = { workspace: string };

function createSettingsStore(phase?: FormPhase, error?: string) {
  const store = createFormStore<Settings>({
    initialValues: { workspace: error ? "" : "Aurora" },
  });
  if (error) store.setError("workspace", error);
  if (phase) store.setPhase(phase);
  return store;
}

type SettingsFormProps = StoryProps & {
  phase?: FormPhase;
  error?: string;
  withStore?: boolean;
};

/** The form around the one field it exists to hold, bound to a store in the given phase. */
function SettingsForm({ args, phase, error, withStore = true }: SettingsFormProps) {
  const [store] = useState(() => createSettingsStore(phase, error));
  return (
    <Form
      {...args}
      mode={withStore ? "controlled" : "uncontrolled"}
      store={withStore ? store : undefined}
      onSubmit={() => undefined}
      footer={withStore ? <Button type="submit">Save changes</Button> : undefined}
    >
      <FormField
        label="Workspace name"
        required
        error={error ? store.getField("workspace").error : undefined}
        control={<Input defaultValue={error ? "" : "Aurora"} />}
      />
    </Form>
  );
}

export function Idle({ args }: StoryProps) {
  return <SettingsForm args={args} />;
}

/** No store: the form owns nothing and only lays out its children. */
export function IdleRun({ args }: StoryProps) {
  return <SettingsForm args={args} />;
}

export function Uncontrolled({ args }: StoryProps) {
  return <SettingsForm args={args} withStore={false} />;
}

export function Submitting({ args }: StoryProps) {
  return <SettingsForm args={args} phase="submitting" />;
}

export function Invalid({ args }: StoryProps) {
  return <SettingsForm args={args} phase="error" error="Enter a workspace name before saving." />;
}

export function Offline({ args }: StoryProps) {
  return <SettingsForm args={args} phase="offline" />;
}

export function Native({ args }: StoryProps) {
  return (
    <Form {...args} mode="native" onSubmit={(event) => event.preventDefault()}>
      <label htmlFor="capture-summary">Issue summary</label>
      <input id="capture-summary" name="summary" />
      <button type="submit">Submit capture</button>
    </Form>
  );
}
