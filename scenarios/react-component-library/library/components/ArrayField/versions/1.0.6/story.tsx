import { useMemo } from "react";
import { createFormStore } from "@vrooli/react-component-library/FormStore/1";
import { ArrayField, type ArrayFieldProps } from "./ArrayField";

type Values = { reviewers: string[] };

type StoryProps = {
  args: Pick<
    ArrayFieldProps<Values, "reviewers">,
    "label" | "description" | "emptyState" | "addLabel" | "minItems" | "maxItems" | "disabled"
  > & {
    /** The array the form store holds for the field; the component reads it through the store. */
    items: string[];
  };
};

/** The field over a store seeded from `args.items`, rendering each item as a text input. */
export function Reviewers({ args }: StoryProps) {
  const { items, ...props } = args;
  const seed = JSON.stringify(items);
  const store = useMemo(
    () => createFormStore<Values>({ initialValues: { reviewers: JSON.parse(seed) as string[] } }),
    [seed],
  );
  return (
    <ArrayField
      {...props}
      store={store}
      field="reviewers"
      createItem={() => ""}
      itemLabel={(index) => `Reviewer ${index + 1}`}
      itemError={(item) => (item === "" ? "Enter a name for this reviewer." : undefined)}
      renderItem={({ item, actions }) => (
        <input value={item} onChange={(event) => actions.setValue(event.target.value)} />
      )}
    />
  );
}
