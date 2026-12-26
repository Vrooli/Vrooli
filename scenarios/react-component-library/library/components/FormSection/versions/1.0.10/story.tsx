import { FormField } from "@vrooli/react-component-library/FormField/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { FormSection, type FormSectionProps } from "./FormSection";

type StoryArgs = Omit<FormSectionProps, "children" | "onOpenChange" | "className" | "style">;

type StoryProps = { args: StoryArgs };

/** A section that reports the invalid field it contains; `errorCount` is the owner's tally of such fields. */
export function WithInvalidField({ args }: StoryProps) {
  return (
    <FormSection {...args}>
      <FormField
        label="Billing email"
        error="Enter a valid email address."
        control={<Input defaultValue="billing@" />}
      />
    </FormSection>
  );
}
