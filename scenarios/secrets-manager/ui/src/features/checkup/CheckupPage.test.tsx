import { renderWithProviders } from "../../test-utils";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { CheckupPage } from "./CheckupPage";

const api = vi.hoisted(() => ({ checkup: vi.fn() }));
vi.mock("../../lib/passwordManagerApi", () => ({ getCheckup: api.checkup }));

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe("the checkup page", () => {
  // [REQ:SEC-CHECKUP-002]
  it("lists the logins that share a password, by name", async () => {
    api.checkup.mockResolvedValue({
      scanned: 2,
      reused_passwords: [{ item_ids: ["a", "b"], count: 2 }],
      old_passwords: [],
      generated_at: "2026-01-01T00:00:00Z",
    });
    renderWithProviders(
      <CheckupPage
        itemNames={
          new Map([
            ["a", "Notion"],
            ["b", "Figma"],
          ])
        }
      />,
    );

    const chore = await screen.findByTestId("chore-reused-0");
    expect(chore).toHaveTextContent("2 logins share one password");
    expect(chore).toHaveTextContent("Notion");
    expect(screen.getByTestId("checkup-scanned")).toHaveTextContent("2 logins checked");
  });

  // [REQ:SEC-CHECKUP-002]
  it("opens the login it names", async () => {
    api.checkup.mockResolvedValue({
      scanned: 1,
      reused_passwords: [],
      old_passwords: ["a"],
      generated_at: "2026-01-01T00:00:00Z",
    });
    const opened: string[] = [];
    renderWithProviders(
      <CheckupPage itemNames={new Map([["a", "Bank"]])} onOpenItem={(id) => opened.push(id)} />,
    );

    fireEvent.click(await screen.findByTestId("chore-item-a"));
    expect(opened).toEqual(["a"]);
  });

  // [REQ:SEC-PICTURE-003]
  it("shows the workbench with the doors to put right", async () => {
    api.checkup.mockResolvedValue({
      scanned: 2,
      reused_passwords: [{ item_ids: ["a", "b"], count: 2 }],
      old_passwords: [],
      generated_at: "2026-01-01T00:00:00Z",
    });
    renderWithProviders(
      <CheckupPage
        itemNames={
          new Map([
            ["a", "Notion"],
            ["b", "Figma"],
          ])
        }
        onOpenItem={() => undefined}
      />,
    );

    expect(await screen.findByTestId("bench")).toHaveTextContent("2 doors to put right");
    expect(screen.getByTestId("bench-door-a")).toHaveTextContent("Notion");
    expect(screen.getByTestId("bench-flaw-a")).toHaveTextContent("shares a password");
  });

  it("says plainly when there is nothing to put right", async () => {
    api.checkup.mockResolvedValue({
      scanned: 1,
      reused_passwords: [],
      old_passwords: [],
      generated_at: "2026-01-01T00:00:00Z",
    });
    renderWithProviders(<CheckupPage itemNames={new Map()} />);
    expect(await screen.findByTestId("checkup-clear")).toBeInTheDocument();
  });

  it("reports a locked vault instead of a blank page", async () => {
    api.checkup.mockRejectedValue(new Error("vault is locked"));
    renderWithProviders(<CheckupPage itemNames={new Map()} />);
    await waitFor(() => expect(screen.getByTestId("checkup-error")).toHaveTextContent("vault is locked"));
  });
});
// [REQ:SEC-CHECKUP-002]
it("distinguishes no local list, unavailable data, a clean check and a matched leak", async () => {
  const empty = { scanned: 1, old_passwords: [], reused_passwords: [] };
  api.checkup
    .mockResolvedValueOnce({ ...empty, breach_check: "not_configured" })
    .mockResolvedValueOnce({ ...empty, breach_check: "unavailable" })
    .mockResolvedValueOnce({ ...empty, breach_check: "checked", breached_passwords: [] })
    .mockResolvedValueOnce({ ...empty, breach_check: "checked", breached_passwords: ["id"] });
  renderWithProviders(<CheckupPage itemNames={new Map([["id", "Notion"]])} />);
  const again = () => fireEvent.click(screen.getByTestId("checkup-again"));
  expect(await screen.findByText(/No local list/)).toBeVisible();
  again();
  expect(await screen.findByText(/Couldn’t read the local list/)).toBeVisible();
  again();
  expect(await screen.findByText(/No matches in your local list/)).toBeVisible();
  again();
  expect(await screen.findByTestId("chore-breached")).toHaveTextContent("Notion");
  expect(screen.getByTestId("bench-flaw-id")).toHaveTextContent("in a password leak");
  expect(screen.queryByTestId("checkup-clear")).toBeNull();
});
