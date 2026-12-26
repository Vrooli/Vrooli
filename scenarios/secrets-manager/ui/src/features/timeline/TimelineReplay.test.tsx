import { renderWithProviders } from "../../test-utils";
import { cleanup, fireEvent, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { TimelineReplay } from "./TimelineReplay";
import type { Replay } from "./replay";

const replay: Replay = {
  steps: [
    {
      id: "a",
      actor: "agent-echo",
      placeId: "item-1",
      place: "GitHub",
      verb: "was let in",
      refused: false,
      at: "2026-12-24T20:00:00Z",
      joined: 1,
      says: "sign in",
    },
    {
      id: "b",
      actor: "agent-nova",
      placeId: "item-2",
      place: "Stripe",
      verb: "read a value",
      refused: true,
      at: "2026-12-24T21:00:00Z",
      joined: 1,
      says: "",
    },
  ],
  visits: 1,
  refusals: 1,
};

afterEach(() => cleanup());

describe("Last night, played", () => {
  // [REQ:SEC-REPLAY-002]
  it("tells the night one beat at a time and ends on 'That was the night'", () => {
    renderWithProviders(<TimelineReplay replay={replay} onClose={() => {}} reducedMotion />);
    // First beat: the agent has flown to the place, the door is not open yet.
    expect(screen.getByText(/went to/)).toHaveTextContent("agent-echo went to GitHub");
    expect(screen.getByTestId("replay-stage")).toHaveAttribute("data-beat", "fly");
    expect(screen.queryByTestId("replay-says")).not.toBeInTheDocument();
    // Second beat: the door opens and the agent's words appear.
    fireEvent.click(screen.getByTestId("replay-next"));
    expect(screen.getByTestId("replay-stage")).toHaveAttribute("data-beat", "door");
    expect(screen.getByTestId("replay-says")).toHaveTextContent("sign in");
    // Through the refusal, then the ending.
    fireEvent.click(screen.getByTestId("replay-next"));
    expect(screen.getByText(/went to/)).toHaveTextContent("agent-nova went to Stripe");
    fireEvent.click(screen.getByTestId("replay-next"));
    fireEvent.click(screen.getByTestId("replay-next"));
    expect(screen.getByTestId("replay-end")).toHaveTextContent("That was the night");
    expect(screen.getByTestId("replay-end")).toHaveTextContent("1 visits · 1 refusals");
  });

  // [REQ:SEC-REPLAY-002]
  it("says it waits for you when less movement is on", () => {
    renderWithProviders(<TimelineReplay replay={replay} onClose={() => {}} reducedMotion />);
    expect(screen.getByText(/it waits for you: press Next/)).toBeInTheDocument();
  });

  // [REQ:SEC-PICTURE-004]
  it("shows the sky at that hour and lights the agent in this step", () => {
    renderWithProviders(<TimelineReplay replay={replay} onClose={() => {}} reducedMotion />);
    expect(screen.getByTestId("sky")).toHaveAttribute("data-phase", "fly");
    expect(screen.getByTestId("sky-planet-agent-echo")).toHaveClass("active");
    expect(screen.getByTestId("sky-caption")).toHaveTextContent("agent-echo is flying to GitHub");
    fireEvent.click(screen.getByTestId("replay-next"));
    expect(screen.getByTestId("sky")).toHaveAttribute("data-phase", "door");
  });

  // [REQ:SEC-REPLAY-002]
  it("lets a piece of the bar jump to that step, and a twice-as-fast control", () => {
    renderWithProviders(<TimelineReplay replay={replay} onClose={() => {}} reducedMotion />);
    fireEvent.click(screen.getByLabelText("Step 2: agent-nova to Stripe"));
    expect(screen.getByText(/went to/)).toHaveTextContent("agent-nova went to Stripe");
    const speed = screen.getByTestId("replay-speed");
    expect(speed).toHaveTextContent("1×");
    fireEvent.click(speed);
    expect(speed).toHaveTextContent("2×");
  });

  it("closes on request", () => {
    const onClose = vi.fn();
    renderWithProviders(<TimelineReplay replay={replay} onClose={onClose} reducedMotion />);
    fireEvent.click(screen.getByLabelText("Close replay"));
    expect(onClose).toHaveBeenCalled();
  });
});
// [REQ:SEC-REPLAY-002]
it("supports the keyboard, skipping silent time and pausing at the end", () => {
  const close = vi.fn();
  renderWithProviders(<TimelineReplay replay={replay} onClose={close} reducedMotion />);
  const key = (key: string) => fireEvent.keyDown(window, { key });
  key(" ");
  expect(screen.getByTestId("replay-play")).toHaveAttribute("aria-label", "Pause");
  key(" ");
  key("ArrowRight");
  key("ArrowRight");
  expect(screen.getByText(/went to/)).toHaveTextContent("Stripe");
  key("ArrowLeft");
  expect(screen.getByText(/went to/)).toHaveTextContent("GitHub");
  key("ArrowRight");
  key("ArrowLeft");
  expect(screen.getByTestId("replay-stage")).toHaveAttribute("data-beat", "fly");
  key("Escape");
  expect(close).toHaveBeenCalledOnce();
});

it("restarts at the first visit after reaching the end", () => {
  renderWithProviders(<TimelineReplay replay={replay} onClose={vi.fn()} reducedMotion />);
  fireEvent.click(screen.getByLabelText("Step 2: agent-nova to Stripe"));
  fireEvent.click(screen.getByTestId("replay-next"));
  fireEvent.click(screen.getByTestId("replay-next"));
  expect(screen.getByTestId("replay-end")).toBeVisible();
  fireEvent.click(screen.getByTestId("replay-play"));
  expect(screen.getByTestId("sky-caption")).toHaveTextContent("GitHub");
});
