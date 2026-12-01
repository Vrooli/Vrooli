import { useEffect, useMemo } from "react";
import { createFormStore } from "@vrooli/react-component-library/FormStore/1";
import { ComputedField, type ComputedFieldProps } from "./ComputedField";

type Values = { subtotal: number; taxRate: number };

type StoryArgs = Pick<ComputedFieldProps<Values>, "field" | "label" | "description" | "override">;

type StoryProps = { args: StoryArgs };

const total = (values: Values) => values.subtotal * (1 + values.taxRate);
const dollars = (value: unknown) =>
  `$${typeof value === "number" ? value.toFixed(2) : String(value)}`;

function useStore(editedSubtotal?: number) {
  const store = useMemo(
    () => createFormStore<Values>({ initialValues: { subtotal: 240, taxRate: 0.2 } }),
    [],
  );
  useEffect(() => {
    if (editedSubtotal !== undefined) store.setValue("subtotal", editedSubtotal);
  }, [store, editedSubtotal]);
  return store;
}

/** The field over a store holding a subtotal of 240 and a tax rate of 20%. */
export function Total({ args }: StoryProps) {
  return <ComputedField {...args} store={useStore()} compute={total} format={dollars} />;
}

/** The same field after the user has edited the value the field derives from. */
export function EditedTotal({ args }: StoryProps) {
  return <ComputedField {...args} store={useStore(300)} compute={total} format={dollars} />;
}
