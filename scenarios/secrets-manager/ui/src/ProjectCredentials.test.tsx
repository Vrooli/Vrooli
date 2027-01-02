import { cleanup, fireEvent, screen } from "@testing-library/react";
import { renderWithProviders } from "./test-utils";
import { afterEach, expect, it, vi } from "vitest";
import { ProjectCredentials } from "./ProjectCredentials";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

// [REQ:SEC-CRED-001]
it("checks project keys on demand and clears outdated results after a store failure", async () => {
  const credentials = ["configured", "missing", "unavailable"].map((state) => ({
    identity: "vrooli/example",
    field: state,
    consumers: state === "configured" ? ["Calendar", "Mail"] : [],
    state,
    value: "synthetic-open-value",
  }));
  const fetch = vi
    .fn()
    .mockResolvedValueOnce(Response.json({ credentials }))
    .mockRejectedValueOnce(new Error("offline"));
  vi.stubGlobal("fetch", fetch);
  renderWithProviders(<ProjectCredentials />);
  expect(fetch).not.toHaveBeenCalled();
  fireEvent.click(screen.getByText("Check project keys"));
  await screen.findByText("Your project credentials (1)");
  expect(String(fetch.mock.calls[0]?.[0])).toContain("/project-credentials");
  screen.getByText("Not set");
  screen.getByText("Declared for Calendar, Mail");
  screen.getByText("Couldn’t check");
  // Open mode: the value is shown for the operator.
  expect(screen.getAllByText("synthetic-open-value").length).toBeGreaterThan(0);
  fireEvent.click(screen.getByText("Check again"));
  await screen.findByRole("alert");
  expect(screen.queryByText("Configured")).toBeNull();
});
