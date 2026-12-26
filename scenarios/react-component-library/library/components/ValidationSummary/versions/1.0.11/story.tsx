import { useState } from "react";
import { createFormStore } from "@vrooli/react-component-library/FormStore/1";
import { ValidationSummary, type ValidationSummaryProps } from "./ValidationSummary";

type StoryArgs = Pick<ValidationSummaryProps, "title" | "fieldLabels">;

type Values = { region: string; team: string };

/** The errors come from a form store, the way a real form feeds the summary, not from the `errors` prop. */
export function FromStore({ args }: { args: StoryArgs }) {
  const [store] = useState(() => {
    const created = createFormStore<Values>({ initialValues: { region: "", team: "" } });
    created.setError("region", "Pick a region.");
    created.setError("team", "Team is required.");
    return created;
  });
  return <ValidationSummary {...args} store={store} />;
}
