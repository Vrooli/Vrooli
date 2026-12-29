import { expect, it } from "vitest";
import { fireEvent, screen } from "@testing-library/react";
import { renderWithProviders } from "../../test-utils";
import { launchEditor, button, enter, copy as c } from "./editorFixture";

const open = launchEditor(renderWithProviders);

it("keeps secondary feedback options collapsed while preserving empty-message validation", async () => {
  open("revise");
  const note = await screen.findByRole("textbox", {
    name: c.whatShouldChangeAndWhy,
  });
  expect(button(c.suggestChanges)).toBeDisabled();
  expect(button(c.saveFeedback)).toBeDisabled();
  expect(
    screen.getByText(c.moreOptions).closest("details")?.hasAttribute("open"),
  ).toBe(false);
  fireEvent.click(screen.getByText(c.moreOptions));
  expect(
    screen.getByRole("checkbox", { name: c.requestTwoTakes }),
  ).toBeVisible();
  expect(
    screen.getByRole("checkbox", { name: c.instructionalRewrite }),
  ).toBeVisible();
  enter(c.whatShouldChangeAndWhy, "Tighten this.");
  expect(button(c.suggestChanges)).toBeEnabled();
  expect(button(c.saveFeedback)).toBeEnabled();
  expect(note).toHaveValue("Tighten this.");
});
