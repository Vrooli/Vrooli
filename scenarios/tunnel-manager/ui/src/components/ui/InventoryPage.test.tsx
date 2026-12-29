import { fireEvent, screen } from "@testing-library/react";
import { expect, it } from "vitest";
import { renderWithProviders } from "../../test-utils";
import { InventoryPage } from "./InventoryPage";

it("reaches the last host, clamps after removal and resets on a filter change", () => {
  function list(length: number, filter = "") {
    return (
      <InventoryPage
        key={filter}
        rows={Array.from({ length }, (_, i) => i + 1)}
      >
        {(visible) => <output data-testid="items">{visible.join(",")}</output>}
      </InventoryPage>
    );
  }
  const view = renderWithProviders(list(21));
  const advance = () => fireEvent.click(screen.getByRole("button", { name: /next/i }));
  advance();
  advance();
  expect(screen.getByTestId("items").textContent).toBe("21");
  view.rerender(list(20));
  expect(screen.getByTestId("items").textContent).toMatch(/^11,/);
  view.rerender(list(20, "managed"));
  expect(screen.getByTestId("items").textContent).toMatch(/^1,/);
});
