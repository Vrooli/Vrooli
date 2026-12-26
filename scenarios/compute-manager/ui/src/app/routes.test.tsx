import { screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { selectors } from "../consts/selectors";
import { openApp } from "../test-utils";

const title = (name: string) => screen.findByRole("heading", { level: 1, name });

describe("going around", () => {
  it.each([
    ["/", "Your computers"],
    ["/computers/studio", "Studio PC"],
    ["/get-more", "Get more"],
    ["/costs", "Costs"],
    ["/accounts", "Accounts"],
    ["/an/old/address", "Your computers"],
  ])("%s shows %s", async (path, name) => {
    await openApp("home", { path });
    expect(await title(name)).toBeInTheDocument();
  });

  it("marks where the person is, and puts the focus on the new page’s name", async () => {
    const { user } = await openApp();
    await title("Your computers");
    const pages = screen.getByTestId(selectors.layout.navigation);
    await user.click(within(pages).getByRole("link", { name: "Costs" }));
    await waitFor(() => { expect(screen.getByRole("heading", { level: 1, name: "Costs" })).toHaveFocus(); });
    expect(within(pages).getByRole("link", { name: "Costs" })).toHaveAttribute("aria-current", "page");
    expect(document.title).toBe("Costs · Compute Manager");
  });

  it("keeps Computers marked while one is open", async () => {
    await openApp("own");
    await title("Studio PC");
    expect(within(screen.getByTestId(selectors.layout.navigation)).getByRole("link", { name: "Computers" })).toHaveAttribute("aria-current", "page");
  });
});
