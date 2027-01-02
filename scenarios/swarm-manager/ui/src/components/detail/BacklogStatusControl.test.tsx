import { describe, it, expect, vi } from "vitest";
import { screen } from "@testing-library/react";
import { renderWithProviders as renderWithCanonicalProviders } from "../../test-utils/renderWithProviders";
import userEvent from "@testing-library/user-event";
import { BacklogStatusControl } from "./BacklogStatusControl";

describe("BacklogStatusControl", () => {
  it("renders status text as a span when onStatusChange is not provided", () => {
    renderWithCanonicalProviders(<BacklogStatusControl status="ready" />);
    const badge = screen.getByTestId("status-badge");
    expect(badge.tagName).toBe("SPAN");
    expect(badge).toHaveTextContent("ready");
  });

  it("renders as a button when onStatusChange is provided", () => {
    renderWithCanonicalProviders(<BacklogStatusControl status="ready" onStatusChange={vi.fn()} />);
    const badge = screen.getByTestId("status-badge");
    expect(badge.tagName).toBe("BUTTON");
  });

  it("opens popover on click and calls onStatusChange", async () => {
    const user = userEvent.setup();
    const onStatusChange = vi.fn();
    renderWithCanonicalProviders(<BacklogStatusControl status="ready" onStatusChange={onStatusChange} />);

    await user.click(screen.getByTestId("status-badge"));
    expect(screen.getByTestId("status-badge-popover")).toBeInTheDocument();

    await user.click(screen.getByTestId("status-badge-option-researching"));
    expect(onStatusChange).toHaveBeenCalledWith("researching");
  });

  it("does not call onStatusChange when clicking the current status", async () => {
    const user = userEvent.setup();
    const onStatusChange = vi.fn();
    renderWithCanonicalProviders(<BacklogStatusControl status="ready" onStatusChange={onStatusChange} />);

    await user.click(screen.getByTestId("status-badge"));
    await user.click(screen.getByTestId("status-badge-option-ready"));
    expect(onStatusChange).not.toHaveBeenCalled();
  });

  it("does not open popover when statusChangePending is true", async () => {
    const user = userEvent.setup();
    renderWithCanonicalProviders(<BacklogStatusControl status="ready" onStatusChange={vi.fn()} statusChangePending />);

    await user.click(screen.getByTestId("status-badge"));
    expect(screen.queryByTestId("status-badge-popover")).not.toBeInTheDocument();
  });

  // in_review signals the review agent is running; the user can't act yet.
  // A pulsing dot makes that visible at a glance across list and detail views.
  it("renders a pulsing dot when status is in_review", () => {
    const { container } = renderWithCanonicalProviders(<BacklogStatusControl status="in_review" />);
    const ping = container.querySelector(".animate-ping");
    expect(ping).toBeTruthy();
  });

  it("does not render a pulsing dot for review_pending", () => {
    const { container } = renderWithCanonicalProviders(<BacklogStatusControl status="review_pending" />);
    expect(container.querySelector(".animate-ping")).toBeNull();
  });

  it("does not render a pulsing dot for non-review statuses", () => {
    const { container } = renderWithCanonicalProviders(<BacklogStatusControl status="ready" />);
    expect(container.querySelector(".animate-ping")).toBeNull();
  });
});
