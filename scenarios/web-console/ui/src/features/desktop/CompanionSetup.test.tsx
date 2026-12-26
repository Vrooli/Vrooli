import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders as render } from "../../test-utils";
import { CompanionSetup } from "./CompanionSetup";

afterEach(() => vi.unstubAllGlobals());

describe("Bridge companion approval", () => {
  it("starts only on confirmation for the selected computer and waits for the same receipt", async () => {
    const fetcher = vi
      .fn<typeof fetch>()
      .mockResolvedValueOnce(
        Response.json({
          operationId: "op",
          nodeId: "device",
          state: "COMPANION_STATE_INSTALLING",
        }),
      )
      .mockResolvedValueOnce(
        Response.json({
          operationId: "op",
          nodeId: "device",
          state: "COMPANION_STATE_READY",
        }),
      );
    vi.stubGlobal("fetch", fetcher);
    const refresh = vi.fn().mockResolvedValue(undefined);
    render(<CompanionSetup nodeId="device" targetName="Test laptop" onRefresh={refresh} />);
    fireEvent.click(screen.getByRole("button", { name: "Set up desktop" }));
    expect(screen.getByText("Test laptop")).toBeVisible();
    expect(fetcher).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Start companion" }));
    await waitFor(() => { expect(refresh).toHaveBeenCalledOnce(); }, { timeout: 2500 });
    const calls = fetcher.mock.calls.map(([url, init]) => {
      if (typeof url !== "string" || typeof init?.body !== "string") throw new Error("Expected a JSON request");
      return [url.split("/").at(-1), JSON.parse(init.body) as unknown];
    });
    expect(calls).toEqual([
      ["Install", { nodeId: "device", confirmed: true }],
      ["Inspect", { nodeId: "device", confirmed: false }],
    ]);
  });

  it("never promises a connection for an unrelated receipt", async () => {
    vi.stubGlobal(
      "fetch",
      vi
        .fn()
        .mockResolvedValue(Response.json({ operationId: "op", nodeId: "other", state: "COMPANION_STATE_READY" })),
    );
    const refresh = vi.fn();
    render(<CompanionSetup nodeId="device" onRefresh={refresh} />);
    fireEvent.click(screen.getByRole("button", { name: "Set up desktop" }));
    fireEvent.click(screen.getByRole("button", { name: "Start companion" }));
    expect(await screen.findByText(/No confirmation from Bridge/)).toBeVisible();
    expect(refresh).not.toHaveBeenCalled();
  });
});
