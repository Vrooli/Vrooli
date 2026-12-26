import { cleanup, fireEvent, screen } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { afterEach, expect, it, vi } from "vitest";
import { BuildShop } from "./BuildShop";

afterEach(cleanup);
function show() {
  const listing = vi.fn(),
    office = vi.fn();
  const shop = {
    id: "ios",
    name: "App Store",
    building: "flat",
    completed_fields: ["name", "short", "help", "question:age"],
    questions: { age: "Age range" },
    parts: [
      {
        what: "Set the policy",
        who: "you",
        waits_for: "",
        proof: "",
        minutes: 2,
        field: "privacy",
      },
      {
        what: "Confirm payout",
        who: "you",
        waits_for: "",
        proof: "",
        minutes: 3,
        office_id: "paper:bank",
      },
      {
        what: "Prepare an installer",
        who: "agent",
        waits_for: "",
        proof: "",
        minutes: 50,
      },
    ],
  };
  renderWithProviders(
    <BuildShop
      shop={shop}
      name="Beans & <script>"
      app="notes"
      listing={listing}
      office={office}
      back={vi.fn()}
    />,
  );
  return { listing, office };
}
it("keeps evidence, operator time and unassigned checks distinct", () => {
  const { office } = show();
  expect(
    screen.getByRole("button", { name: "Your part · 5 min" }),
  ).toBeVisible();
  expect(screen.getByRole("button", { name: "Sign. Checked" })).toBeVisible();
  expect(
    screen.getByRole("button", { name: "Window. No checks listed" }),
  ).toBeVisible();
  expect(screen.getByRole("button", { name: "Door. To do" })).toBeVisible();
  expect(
    screen.getByRole("button", { name: "Letterbox. Needs you" }),
  ).toBeVisible();
  expect(screen.getByText("Confirm payout")).toBeVisible();
  fireEvent.click(screen.getByText("Review Confirm payout"));
  expect(office).toHaveBeenCalledWith("bank");
  expect(document.querySelector(".site script")).toBeNull();
  expect(document.querySelector(".site text")).toHaveTextContent(
    "BEANS & <SCRIPT>",
  );
});
it("opens the listing answers for a missing policy even when help passed", () => {
  const { listing } = show();
  fireEvent.click(screen.getByText("Letterbox", { selector: "b" }));
  expect(screen.getByText("Help")).toBeVisible();
  expect(screen.getByText("Set the policy")).toBeVisible();
  fireEvent.click(screen.getByText("Review listing"));
  expect(listing).toHaveBeenCalledWith("answers");
});
