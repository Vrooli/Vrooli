import { cleanup, fireEvent, screen } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { afterEach, expect, it, vi } from "vitest";
import { PlayPage } from "./PlayPage";
vi.mock("./BusinessScope", () => ({ AppIcon: () => null }));
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("offers only saved answers and keeps text selectable when clipboard permission is denied", async () => {
  const writeText = vi.fn().mockRejectedValue(new Error("denied"));
  vi.stubGlobal("navigator", { clipboard: { writeText } });
  const back = vi.fn();
  renderWithProviders(
    <PlayPage
      name="Nooch"
      app="nutrition-planner"
      data={{
        revision: 8,
        fields: [{ label: "Name", value: "Nooch" }, { label: "Category" }],
        answers: [
          { label: "Collected?", value: "Email" },
          { label: "Shared?" },
        ],
      }}
      back={back}
      edit={vi.fn()}
    />,
  );
  expect(screen.queryByRole("button", { name: "Copy Category" })).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Copy Answers" }));
  expect(writeText).toHaveBeenCalledWith("Collected?\nEmail");
  expect(await screen.findByText(/Select the text/)).toBeVisible();
  expect(screen.getByText(/Collected\? Email/)).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "Later" }));
  expect(back).toHaveBeenCalledOnce();
});
