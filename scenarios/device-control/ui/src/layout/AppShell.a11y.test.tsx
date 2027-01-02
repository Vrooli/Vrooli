import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createTestQueryClient } from "@vrooli/api-base/testing";
import { expectNoA11yViolations, renderWithProviders } from "../test-utils";
import { act, cleanup, screen, waitFor } from "@testing-library/react";
import { setLocale } from "../i18n";
import { AppRouter } from "../app/routes";
import { setOperatorScope } from "../app/operator";

describe("studio accessibility", () => {
  beforeEach(async () => {
    await setLocale("en");
  });
  afterEach(() => {
    cleanup();
    setOperatorScope(null);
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

  it("keeps the inventory navigable with owner access", async () => {
    vi.stubGlobal("fetch", vi.fn());
    const queryClient = createTestQueryClient();
    queryClient.setQueryData(["surfaces"], {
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
    });
    queryClient.setQueryData(["linked-computers"], { computers: [] });
    queryClient.setQueryData(["compute", 0, false], { online: false, offers: [] });
    const { container } = renderWithProviders(<AppRouter initialEntries={["/"]} />, {
      withoutRouter: true,
      queryClient,
    });
    expect(await screen.findByText("Studio")).toBeInTheDocument();
    expect(screen.queryAllByRole("navigation")).toHaveLength(1);
    await expectNoA11yViolations(container);
  });

  it("keeps a denied inventory free of navigation", async () => {
    const fetch = vi.fn(() => Promise.resolve(Response.json({ code: "owner_required" }, { status: 403 })));
    vi.stubGlobal("fetch", fetch);
    const { container, queryClient } = renderWithProviders(<AppRouter initialEntries={["/"]} />, {
      withoutRouter: true,
    });
    expect(await screen.findByText("Explore an example")).toBeInTheDocument();
    await waitFor(() => expect(queryClient.getQueryState(["surfaces"])?.status).toBe("error"));
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    expect(screen.queryAllByRole("navigation")).toHaveLength(0);
    await expectNoA11yViolations(container);
  });
});
