import { fireEvent, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { AppShell } from "../../../library/components/AppShell/versions/2.1.10/AppShell";
import { expectNoA11yViolations, renderWithProviders } from "../test-utils";

const destinations = [
  { id: "home", label: "Home", href: "/home", icon: null, current: true },
  { id: "work", label: "Work", href: "/work", icon: null },
  { id: "search", label: "Search", href: "/search", icon: null },
  { id: "team", label: "Team", href: "/team", icon: null },
  { id: "settings", label: "Settings", href: "/settings", icon: null, mobile: false },
  { id: "files", label: "Files", href: "/files", icon: null, mobile: false },
  { id: "history", label: "History", href: "/history", icon: null, mobile: false },
] as const;

describe("AppShell menu-tabs navigation", () => {
  it("keeps every destination in the menu while limiting phone tabs to selected items", async () => {
    const { container } = renderWithProviders(
      <AppShell brand="Product" items={destinations} mobileNav="menu-tabs" testId="shell">
        Content
      </AppShell>,
    );

    const tabs = screen.getByTestId("shell-tabs");
    expect(tabs.querySelectorAll("a[href]")).toHaveLength(4);
    await expectNoA11yViolations(container);

    fireEvent.click(screen.getByTestId("shell-menu"));
    const menu = screen.getByTestId("shell-menu-panel");
    const menuLinks = Array.from(menu.querySelectorAll<HTMLAnchorElement>("a[href]"));
    expect(menuLinks).toHaveLength(destinations.length);
    expect(menuLinks.map((link) => link.getAttribute("href"))).toEqual(
      destinations.map((destination) => destination.href),
    );

    await expectNoA11yViolations(container);

    fireEvent.keyDown(document, { key: "Escape" });
    expect(screen.queryByTestId("shell-menu-panel")).not.toBeInTheDocument();
    expect(screen.getByTestId("shell-menu")).toHaveFocus();
  });
});
