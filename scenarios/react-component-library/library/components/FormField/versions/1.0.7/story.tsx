import { FormField, type FormFieldProps } from "./FormField";
import { Input } from "@vrooli/react-component-library/Input/1";

type StoryArgs = Omit<FormFieldProps, "control" | "id" | "className" | "style">;

type StoryProps = { args: StoryArgs };

/** The field around a text input, which is the control it exists to label and describe. */
export function Field({ args }: StoryProps) {
  return <FormField {...args} control={<Input defaultValue="Aurora" />} />;
}
