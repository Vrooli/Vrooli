import { fireEvent, render } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import type { FormEvent } from "react";
import { Form } from "../../../../components/Form/versions/1.0.9/Form";

describe("Form native mode", () => {
  it("passes submit and reset events through and leaves content layout untouched", () => {
    let submittedForm: HTMLFormElement | null = null;
    let submittedDefaultPrevented = true;
    let resetForm: HTMLFormElement | null = null;
    let resetDefaultPrevented = true;
    const onSubmit = vi.fn((event: FormEvent<HTMLFormElement>) => {
      submittedForm = event.currentTarget;
      submittedDefaultPrevented = event.defaultPrevented;
    });
    const onReset = vi.fn((event: FormEvent<HTMLFormElement>) => {
      resetForm = event.currentTarget;
      resetDefaultPrevented = event.defaultPrevented;
    });
    const { getByRole, queryByRole } = render(
      <Form
        mode="native"
        aria-label="Capture an issue"
        className="capture-grid"
        onSubmit={onSubmit}
        onReset={onReset}
      >
        <label htmlFor="issue-summary">Summary</label>
        <input id="issue-summary" name="summary" />
        <button type="submit">Capture</button>
      </Form>,
    );
    const form = getByRole("form", { name: "Capture an issue" });

    expect(form).toHaveClass("capture-grid");
    expect(Array.from(form.children).map((child) => child.tagName)).toEqual([
      "LABEL",
      "INPUT",
      "BUTTON",
    ]);
    expect(form).not.toHaveAttribute("aria-describedby");
    expect(form.querySelector("[data-rcl-form-body]")).toBeNull();
    expect(queryByRole("status")).toBeNull();

    fireEvent.submit(form);
    expect(onSubmit).toHaveBeenCalledOnce();
    expect(submittedForm).toBe(form);
    expect(submittedDefaultPrevented).toBe(false);

    fireEvent.reset(form);
    expect(onReset).toHaveBeenCalledOnce();
    expect(resetForm).toBe(form);
    expect(resetDefaultPrevented).toBe(false);
  });

  it("keeps managed submission and status behavior as the default", () => {
    const onSubmit = vi.fn();
    const onReset = vi.fn();
    const { getByRole } = render(
      <Form aria-label="Managed form" onSubmit={onSubmit} onReset={onReset}>
        <input name="value" />
      </Form>,
    );
    const form = getByRole("form", { name: "Managed form" });

    expect(form.querySelector("[data-rcl-form-body]")).toBeTruthy();
    expect(getByRole("status")).toHaveTextContent("Ready to save.");
    fireEvent.submit(form);
    expect(onSubmit).toHaveBeenCalledOnce();
    expect(onSubmit.mock.calls[0][0]).toEqual({});
    fireEvent.reset(form);
    expect(onReset).toHaveBeenCalledOnce();
  });
});
