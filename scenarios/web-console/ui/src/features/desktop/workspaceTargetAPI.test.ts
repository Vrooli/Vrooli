import { afterEach, expect, it, vi } from "vitest";
import { route, workspaceTargetRequest } from "./workspaceTargetAPI";

vi.mock("../../lib/auth", () => ({ getAccessToken: async () => null }));

afterEach(() => vi.unstubAllGlobals());

it("warns about uncertain device input without sending it again", async () => {
  const fetch = vi.fn(async () => Response.json({ code: "input_uncertain" }, { status: 422 }));
  vi.stubGlobal("fetch", fetch);

  await expect(workspaceTargetRequest("device", route("device-fixture", "input"), {
    method: "POST",
    data: { kind: "back" },
    lease: "fixture-lease",
  })).rejects.toMatchObject({
    status: 422,
    message: "Input may have been applied. Check the device before repeating it.",
  });
  expect(fetch).toHaveBeenCalledTimes(1);
  expect(fetch).toHaveBeenCalledWith(expect.stringMatching(/\/device\/targets\/device-fixture\/input$/),
    expect.objectContaining({ method: "POST" }));
});
