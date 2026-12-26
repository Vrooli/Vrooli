import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { renderWithProviders } from "../test-utils";
import {
  OverlayActionBar,
  type OverlayActionList,
} from "../../../library/components/OverlayActionBar/versions/1.0.6-draft.1/OverlayActionBar";
import { fiveGermanOverlayActions } from "../../../library/usage-contracts/adversarial-fixtures";

describe("OverlayActionBar 1.0.6 draft focus boundary", () => {
  it("closes overflow when focus leaves the menu trigger and its items", async () => {
    vi.spyOn(console, "warn").mockImplementation(() => undefined);
    renderWithProviders(
      <OverlayActionBar actions={fiveGermanOverlayActions as unknown as OverlayActionList} />,
    );

    fireEvent.click(screen.getByRole("button", { name: "More 3 actions" }));
    expect(screen.getAllByRole("menuitem")).toHaveLength(3);

    act(() => {
      screen.getByRole("button", { name: "Änderungen dauerhaft speichern" }).focus();
    });

    await waitFor(() => expect(screen.queryByRole("menu")).not.toBeInTheDocument());
  });
});
