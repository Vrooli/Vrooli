import {renderWithProviders} from "../../test-utils";
import { cleanup, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import type { Sky } from "./sky";
import { SkyPicture } from "./SkyPicture";

const SKY: Sky = {
  planets: [
    { id: "agent-echo", angle: 0.5, colour: "#6aa9ff", active: true },
    { id: "agent-nova", angle: 2.1, colour: "#8ee0b0", active: false }
  ],
  actor: "agent-echo",
  place: "GitHub",
  phase: "fly",
  refused: false,
  joined: 1
};

afterEach(cleanup);

describe("the sky picture", () => {
  // [REQ:SEC-PICTURE-004]
  it("shows a planet per agent and lights the active one", () => {
    renderWithProviders(<SkyPicture sky={SKY} />);
    expect(screen.getByTestId("sky-planet-agent-echo")).toHaveClass("active");
    expect(screen.getByTestId("sky-planet-agent-nova")).not.toHaveClass("active");
    expect(screen.getByTestId("sky-caption")).toHaveTextContent("agent-echo is flying to GitHub");
  });

  // [REQ:SEC-PICTURE-004]
  it("puts the ship at the door on the second beat", () => {
    renderWithProviders(<SkyPicture sky={{ ...SKY, phase: "door" }} />);
    expect(screen.getByTestId("sky")).toHaveAttribute("data-phase", "door");
    expect(screen.getByTestId("sky-caption")).toHaveTextContent("is at");
  });

  // [REQ:SEC-PICTURE-004]
  it("turns the ship away on a refusal", () => {
    renderWithProviders(<SkyPicture sky={{ ...SKY, refused: true }} />);
    expect(screen.getByTestId("sky")).toHaveAttribute("data-refused", "true");
    expect(screen.getByTestId("sky-ship")).toHaveTextContent("↩");
    expect(screen.getByTestId("sky-caption")).toHaveTextContent("turned away from");
  });

  // [REQ:SEC-PICTURE-004]
  it("says how many visits were joined into the step", () => {
    renderWithProviders(<SkyPicture sky={{ ...SKY, joined: 3 }} />);
    expect(screen.getByTestId("sky-caption")).toHaveTextContent("3 visits");
  });
});
