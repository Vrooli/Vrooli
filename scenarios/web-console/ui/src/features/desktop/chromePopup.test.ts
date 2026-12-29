import { expect, it, vi } from "vitest";
import { authenticatedRestFetch } from "../../api/client";
import { openChromeExtension } from "./chromeBridge";

vi.mock("../../api/client", () => ({ authenticatedRestFetch: vi.fn() }));

it("sends only the chosen host, extension and opaque pane handle for a run popup", async () => {
  const pane_handle = "b".repeat(48);
  vi.mocked(authenticatedRestFetch).mockResolvedValueOnce(Response.json({status:"opened"}));
  await openChromeExtension("pc", "vault", { pane_handle });
  expect(authenticatedRestFetch).toHaveBeenCalledWith("/api/v1/browser/hosts/open-extension", expect.objectContaining({
    method:"POST", mode:"same-origin", cache:"no-store", redirect:"error",
    body: JSON.stringify({ host_id:"pc", extension_id:"vault", pane_handle }),
  }));
});

it("retains target rejection codes and requires Chrome to confirm the popup", async () => {
  vi.mocked(authenticatedRestFetch)
    .mockResolvedValueOnce(Response.json({code:"popup_target_changed"}, {status:409}))
    .mockResolvedValueOnce(Response.json({status:"pending"}));
  await expect(openChromeExtension("pc", "vault", { studio_id:"current" })).rejects.toMatchObject({code:"popup_target_changed"});
  await expect(openChromeExtension("pc", "vault")).rejects.toThrow("Chrome did not confirm");
});
