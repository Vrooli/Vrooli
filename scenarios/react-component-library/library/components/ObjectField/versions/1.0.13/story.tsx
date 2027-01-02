import { useState } from "react";
import { createFormStore } from "@vrooli/react-component-library/FormStore/1";
import { FormField } from "@vrooli/react-component-library/FormField/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { ObjectField, type ObjectFieldContext } from "./ObjectField";

type Address = { city: string; country: string };
type StoryArgs = { args: Partial<Parameters<typeof ObjectField>[0]> & { title: string } };

/** Two ordinary inputs bound to the group's value, each showing the error the group hands down. */
function AddressFields({ value, setValue, getError }: ObjectFieldContext<Record<string, unknown>>) {
  return (
    <>
      <FormField
        label="City"
        error={getError("city")}
        control={
          <Input
            value={typeof value.city === "string" ? value.city : ""}
            onChange={(event) => setValue("city", event.target.value)}
          />
        }
      />
      <FormField
        label="Country"
        error={getError("country")}
        control={
          <Input
            value={typeof value.country === "string" ? value.country : ""}
            onChange={(event) => setValue("country", event.target.value)}
          />
        }
      />
    </>
  );
}

function usePreparedStore(rootError?: string) {
  return useState(() => {
    const store = createFormStore<{ address: Address }>({
      initialValues: { address: { city: rootError ? "" : "Brooklyn", country: "United States" } },
    });
    if (rootError) store.setError("address", rootError);
    return store;
  })[0];
}

/** The group over a store holding an address; every group prop comes from the story args. */
export function Address({ args }: StoryArgs) {
  const store = usePreparedStore();
  return (
    <ObjectField {...args} store={store} field="address">
      {(context) => <AddressFields {...context} />}
    </ObjectField>
  );
}

/** The same group when the store itself reports an error on the whole object. */
export function RootError({ args }: StoryArgs) {
  const store = usePreparedStore("Add a city before saving.");
  return (
    <ObjectField {...args} store={store} field="address">
      {(context) => <AddressFields {...context} />}
    </ObjectField>
  );
}
