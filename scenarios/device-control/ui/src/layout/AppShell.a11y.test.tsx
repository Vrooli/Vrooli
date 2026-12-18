import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, screen } from "@testing-library/react";
import { expectNoA11yViolations, renderWithProviders } from "../test-utils";
import { setLocale } from "../i18n";
import { AppRouter } from "../app/routes";

describe("studio accessibility", () => {
  beforeEach(async () => {
    await setLocale("en");
  });
  afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
  });

  it("keeps the example keyboard accessible and independent of server access", async () => {
    const fetch = vi.fn();
    vi.stubGlobal("fetch", fetch);
    const { container } = renderWithProviders(<AppRouter initialEntries={["/example"]} />, {
      withoutRouter: true,
    });
    const heading = await screen.findByRole("heading", { level: 1 });
    expect(heading).toHaveFocus();
    expect(screen.queryByRole("navigation")).not.toBeInTheDocument();
    await expectNoA11yViolations(container);
    expect(fetch).not.toHaveBeenCalled();
  });

  it.each([true, false])("keeps the inventory navigable with owner access %s", async (allowed) => {
    vi.stubGlobal(
      "fetch",
      vi.fn(() =>
        Promise.resolve(
          allowed
            ? Response.json({
                surfaces: [
                  {
                    id: "studio",
                    kind: "desktop",
                    name: "Studio",
                    driver: "idle",
                    availability: "ready",
                    capabilities: ["frame"],
                  },
                ],
              })
            : Response.json({ code: "owner_required" }, { status: 403 }),
        ),
      ),
    );
    const { container } = renderWithProviders(<AppRouter initialEntries={["/"]} />, { withoutRouter: true });
    await screen.findByText(allowed ? "Studio" : "Explore an example");
    expect(screen.queryAllByRole("navigation")).toHaveLength(allowed ? 1 : 0);
    await expectNoA11yViolations(container);
  });
});
