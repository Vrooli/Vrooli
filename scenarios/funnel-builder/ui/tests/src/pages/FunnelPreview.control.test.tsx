import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";
import FunnelPreview from "../../../src/pages/FunnelPreview";
import type { Funnel } from "../../../src/types";
import { expectNoA11yViolations } from "../../../../../react-component-library/ui/src/test-utils";

vi.mock("react-router-dom", () => ({ useParams: () => ({ id: "form-contract" }) }));
vi.mock("@vrooli/react-component-library/StyleSheet/1", async (importOriginal) => {
  const original = await importOriginal<typeof import("@vrooli/react-component-library/StyleSheet/1")>();
  return { ...original, StyleSheet: () => null };
});

const funnel: Funnel = {
  id: "form-contract",
  name: "Form contract",
  slug: "form-contract",
  status: "draft",
  createdAt: "2026-01-01T00:00:00Z",
  updatedAt: "2026-01-01T00:00:00Z",
  settings: { theme: { primaryColor: "#0284c7" } },
  steps: [{
    id: "contact-step",
    type: "form",
    position: 0,
    title: "Contact",
    content: {
      fields: [
        { id: "contact", type: "text", label: "Contact name", required: true },
        { id: "updates", type: "checkbox", label: "Send me updates", required: true },
        { id: "response", type: "select", label: "Response mode", options: ["Standard", "Express"], required: true },
      ],
      submitText: "Continue",
    },
  }],
};

it("renders dynamic fields with accessible labels and preserves required form values", async () => {
  window.localStorage.setItem("funnel-preview:form-contract", JSON.stringify(funnel));
  const user = userEvent.setup();
  const { container } = render(<FunnelPreview />);

  const text = await screen.findByRole("textbox", { name: /Contact name/ });
  const checkbox = screen.getByRole("checkbox", { name: /Send me updates/ });
  expect(text).toBeRequired();
  expect(checkbox).toBeRequired();
  const select = screen.getByRole("button", { name: "Response mode" });
  expect(container.querySelector<HTMLSelectElement>('select[name="response"]')!).toBeRequired();
  fireEvent.change(text, { target: { value: "Avery" } });
  await user.click(checkbox);
  await user.click(select);
  fireEvent.click(screen.getByRole("option", { name: "Express" }));

  const formData = new FormData(container.querySelector("form")!);
  expect(formData.get("contact")).toBe("Avery");
  expect(formData.get("updates")).toBe("on");
  expect(formData.get("response")).toBe("Express");
  await expectNoA11yViolations(container);
});
