import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { Form } from "../../../../components/Form/versions/1.0.8/Form";
import { createFormStore } from "@vrooli/react-component-library/FormStore/1";

describe("Form 1.0.8 idle status", () => {
  it("keeps the save-form idle default in its accessible status region", () => {
    render(<Form aria-label="Workspace settings">Fields</Form>);

    expect(screen.getByRole("status")).toHaveTextContent("Ready to save.");
    expect(screen.getByRole("status")).toHaveAttribute("aria-live", "polite");
  });

  it("uses a caller-owned idle status in the same accessible region", () => {
    render(<Form aria-label="Run tests" idleStatus="Ready to run">Fields</Form>);

    expect(screen.getByRole("status")).toHaveTextContent(/^Ready to run$/);
    expect(screen.getByRole("status")).toHaveAttribute("aria-live", "polite");
  });

  it("keeps phase status copy when the form is not idle", () => {
    const store = createFormStore({ initialValues: {} });
    store.setPhase("submitting");

    render(
      <Form aria-label="Run tests" idleStatus="Ready to run" store={store}>
        Fields
      </Form>,
    );

    expect(screen.getByRole("status")).toHaveTextContent("Saving your changes…");
  });
});
