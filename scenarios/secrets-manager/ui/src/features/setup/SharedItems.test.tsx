import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { SharedItems } from "./VaultEntry";

vi.mock("@vrooli/api-base", () => ({
  resolveApiBase: () => "/api/v1",
  buildApiUrl: (path: string) => "/api/v1" + path,
}));

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it.each(["clear", "submit"] as const)("fills a shared login and waits for explicit %s", async action => {
  const fetch = vi.fn()
    .mockResolvedValueOnce(Response.json({ items: [{ id: "1", name: "Calendar", type: "login", who: "every_agent" }] }))
    .mockResolvedValueOnce(Response.json({ status: "filled", session: "opaque-session" }))
    .mockResolvedValueOnce(Response.json({ status: action }));
  vi.stubGlobal("fetch", fetch);
  render(<SharedItems />);
  fireEvent.click(await screen.findByText("Use login"));
  const origin = screen.getByLabelText("Site origin");
  fireEvent.change(origin, {target: {value: "https://example.test/path"}});
  fireEvent.click(screen.getByText("Fill in protected browser"));
  expect(screen.getByRole("status")).toHaveTextContent("without a path");
  expect(fetch).toHaveBeenCalledTimes(1);
  fireEvent.change(origin, {target: {value: "https://example.test"}});
  fireEvent.click(screen.getByText("Fill in protected browser"));
  await screen.findByText("Submit form");
  expect(fetch).toHaveBeenCalledTimes(2);
  expect(fetch).toHaveBeenLastCalledWith("/api/v1/shared/browser", {
    credentials: "omit", cache: "no-store", method: "POST",
    headers: {"Content-Type": "application/json"},
    body: JSON.stringify({ action: "fill", item_id: "1", origin: "https://example.test" }),
  });
  expect(document.body.textContent).not.toContain("opaque-session");
  fireEvent.click(screen.getByText(action === "clear" ? "Clear form" : "Submit form"));
  await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent(action === "clear" ? "Form cleared" : "wasn’t verified"));
  expect(fetch).toHaveBeenLastCalledWith("/api/v1/shared/browser", expect.objectContaining({
    credentials: "omit", body: JSON.stringify({action, session: "opaque-session"}),
  }));
});
