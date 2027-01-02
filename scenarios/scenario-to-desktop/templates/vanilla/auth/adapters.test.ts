import { expect, it, vi } from "vitest";
import { createElectronAuthHttpClient } from "./manager";

it("limits validation headers to the allowed request origin", async () => {
    const fetch = vi.fn(async () => ({ ok: true, status: 200 }));
    const net = { fetch } as unknown as typeof import("electron").net;
    const client = createElectronAuthHttpClient(net, { "X-Fixture-Validation": "synthetic" },
        new Set(["https://allowed.example.invalid"]));

    await client.fetch("https://allowed.example.invalid/check", { headers: { Accept: "application/json" } });
    await client.fetch("https://elsewhere.example.invalid/check", { headers: { Accept: "application/json" } });

    expect(fetch).toHaveBeenNthCalledWith(1, "https://allowed.example.invalid/check", {
        headers: { "X-Fixture-Validation": "synthetic", Accept: "application/json" },
    });
    expect(fetch).toHaveBeenNthCalledWith(2, "https://elsewhere.example.invalid/check", {
        headers: { Accept: "application/json" },
    });
});
