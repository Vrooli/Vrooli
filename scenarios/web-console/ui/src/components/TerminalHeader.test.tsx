import { renderWithProviders as render } from "../test-utils";
import { screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import TerminalHeader from "./TerminalHeader";

vi.mock("./CodingBackup", () => ({ CodingBackup: () => null }));

describe("TerminalHeader", () => {
  it("keeps the unread count at the shared small-text role", () => {
    render(
      <TerminalHeader
        sessionId="session-1"
        name="Workspace"
        headerColor=""
        isActive
        unreadCount={3}
        onClose={() => undefined}
        onFocus={() => undefined}
      />,
    );

    const badge = screen.getByText("3");
    expect(badge).toHaveClass("text-xs", "leading-4");
    expect(badge).not.toHaveClass("text-[10px]");
  });
});
