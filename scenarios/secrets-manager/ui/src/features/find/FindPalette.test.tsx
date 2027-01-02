import {renderWithProviders} from "../../test-utils";
import { cleanup, fireEvent, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { VaultItem } from "../../lib/passwordManagerApi";
import { FindPalette } from "./FindPalette";

function item(overrides: Partial<VaultItem> = {}): VaultItem {
  return { id: "i1", vault_id: "personal", type: "login", name: "GitHub", username: "alice", uri: "https://github.com", tags: [], favorite: false, trashed: false, revision: 1, created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-01T00:00:00Z", ...overrides };
}

afterEach(cleanup);

describe("the find sheet", () => {
  // [REQ:SEC-FIND-001]
  it("narrows as you type and signs in on Enter", () => {
    const pick = vi.fn(); const page = vi.fn(); const close = vi.fn();
    renderWithProviders(<FindPalette open items={[item()]} onClose={close} onPickLogin={pick} onPickPage={page} />);

    fireEvent.change(screen.getByRole("textbox", { name: "Find" }), { target: { value: "git" } });
    expect(screen.getByTestId("find-login-i1")).toHaveTextContent("GitHub");

    fireEvent.keyDown(screen.getByRole("textbox", { name: "Find" }), { key: "Enter" });
    expect(pick).toHaveBeenCalledWith("i1");
    expect(close).toHaveBeenCalled();
  });

  // [REQ:SEC-FIND-001]
  it("moves with the arrow keys", () => {
    const page = vi.fn();
    renderWithProviders(<FindPalette open items={[]} onClose={() => undefined} onPickLogin={() => undefined} onPickPage={page} />);

    fireEvent.keyDown(screen.getByRole("textbox", { name: "Find" }), { key: "ArrowDown" });
    fireEvent.keyDown(screen.getByRole("textbox", { name: "Find" }), { key: "Enter" });
    expect(page).toHaveBeenCalled();
  });

  // [REQ:SEC-FIND-001]
  it("goes to a page", () => {
    const page = vi.fn();
    renderWithProviders(<FindPalette open items={[]} onClose={() => undefined} onPickLogin={() => undefined} onPickPage={page} />);

    fireEvent.change(screen.getByRole("textbox", { name: "Find" }), { target: { value: "checkup" } });
    fireEvent.click(screen.getByTestId("find-page-checkup"));
    expect(page).toHaveBeenCalledWith("checkup");
  });

  // [REQ:SEC-FIND-001]
  it("closes on Escape", () => {
    const close = vi.fn();
    renderWithProviders(<FindPalette open items={[]} onClose={close} onPickLogin={() => undefined} onPickPage={() => undefined} />);
    fireEvent.keyDown(screen.getByRole("textbox", { name: "Find" }), { key: "Escape" });
    expect(close).toHaveBeenCalled();
  });

  // [REQ:SEC-FIND-001]
  it("says plainly when nothing matches", () => {
    renderWithProviders(<FindPalette open items={[item()]} onClose={() => undefined} onPickLogin={() => undefined} onPickPage={() => undefined} />);
    fireEvent.change(screen.getByRole("textbox", { name: "Find" }), { target: { value: "zzzzz" } });
    expect(screen.getByTestId("find-empty")).toBeInTheDocument();
  });

  // [REQ:SEC-FIND-001]
  it("renders nothing when closed", () => {
    const { container } = renderWithProviders(<FindPalette open={false} items={[]} onClose={() => undefined} onPickLogin={() => undefined} onPickPage={() => undefined} />);
    expect(container).toBeEmptyDOMElement();
  });
});
