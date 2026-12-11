import { useMemo } from "react";
import { createFormStore } from "@vrooli/react-component-library/FormStore/1";
import { ConditionalField, type ConditionalFieldProps } from "./ConditionalField";

type Values = { plan: string; taxId: string };

type StoryArgs = Pick<ConditionalFieldProps<Values>, "field" | "mode" | "children">;

type StoryProps = { args: StoryArgs };

// Stable predicates: the field re-evaluates `when` on every store change.
const teamPlanOnly = (values: Values) => values.plan === "team";
const never = () => false;

function useStore() {
  return useMemo(
    () => createFormStore<Values>({ initialValues: { plan: "team", taxId: "DE123456789" } }),
    [],
  );
}

/** The condition holds, so the guarded content is shown. */
export function Satisfied({ args }: StoryProps) {
  return <ConditionalField {...args} store={useStore()} when={teamPlanOnly} />;
}

/** The condition fails, so the mode decides what happens to the guarded content. */
export function Unsatisfied({ args }: StoryProps) {
  return <ConditionalField {...args} store={useStore()} when={never} />;
}
