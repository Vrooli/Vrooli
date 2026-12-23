import { expect, it, vi } from "vitest";
import { authenticatedRestFetch } from "../api/client";
import { updateGoal } from "../api/sessionGoal";

vi.mock("../api/client", () => ({ authenticatedRestFetch: vi.fn() }));

it("binds steering to the exact session and revision in one authenticated request", async () => {
  const view = { revision: 8, managed: true, builtin: false };
  vi.mocked(authenticatedRestFetch).mockResolvedValue(Response.json(view));
  const command = { action: "guide" as const, message: "Keep the evidence" };
  await expect(updateGoal("tab/one", 7, command)).resolves.toEqual(view);
  expect(authenticatedRestFetch).toHaveBeenCalledTimes(1);
  expect(authenticatedRestFetch).toHaveBeenCalledWith(
    "/api/v1/sessions/tab%2Fone/goal",
    {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ revision: 7, ...command }),
    },
  );
});

it("exposes a display challenge without automatically retrying", async () => {
  vi.mocked(authenticatedRestFetch).mockResolvedValueOnce(
    Response.json({ displayConfirmation: "turn" }, { status: 409 }),
  );
  await expect(
    updateGoal("tab", 7, { action: "resume" }),
  ).rejects.toMatchObject({ confirmation: "turn" });
});
