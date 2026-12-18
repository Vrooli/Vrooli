import { describe, expect, it } from "vitest";
import { screen } from "@testing-library/react";
import { renderWithProviders } from "../../../../../ui/src/test-utils";
import { EmptyState } from "../../../../components/EmptyState/versions/1.8.0/EmptyState";

describe("EmptyState 1.8.0", () => {
  it("labels its region and exposes the title, description, and next action", () => {
    renderWithProviders(
      <EmptyState
        density="compact"
        title="No chats yet"
        description="Start a conversation to see it here."
        actionLabel="Start a chat"
      />,
    );

    const region = screen.getByRole("region", { name: "No chats yet" });
    expect(region).toHaveAttribute("aria-describedby");
    expect(screen.getByText("Start a conversation to see it here.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Start a chat" })).toBeInTheDocument();
    expect(region).toHaveAttribute("data-density", "compact");
  });
});
