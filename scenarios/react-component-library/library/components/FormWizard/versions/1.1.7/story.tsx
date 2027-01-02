import { FormWizard, type FormWizardProps } from "./FormWizard";

type StoryArgs = Omit<
  FormWizardProps,
  "onComplete" | "onStepChange" | "footerActions" | "className"
>;

type StoryProps = { args: StoryArgs };

/** A form whose primary action is its own keeps the wizard's arrangement but not its verbs. */
export function OwnPrimary({ args }: StoryProps) {
  return (
    <FormWizard
      {...args}
      footerActions={
        <button type="button" data-testid="own-primary">
          Start onboarding
        </button>
      }
    />
  );
}
