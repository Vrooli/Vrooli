import { createFormStore } from "@vrooli/react-component-library/FormStore/1";
import { Form } from "../../../../components/Form/versions/1.0.10/Form";

const store = createFormStore({ initialValues: { name: "" } });

export const managed = <Form store={store} onSubmit={({ name }) => {
  name.trim();
  // @ts-expect-error The store supplies strings, not numbers or any.
  name.toFixed();
}}>Rename</Form>;

export const native = <Form mode="native" onSubmit={event => {
  event.preventDefault();
  // @ts-expect-error Native forms receive an event, not store values.
  event.name.trim();
}}>Send</Form>;
