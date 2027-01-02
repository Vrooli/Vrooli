import { render, screen } from "@testing-library/react";
import { version as reactVersion } from "react";
import { describe, expect, it } from "vitest";
import { Presence } from "../../../../primitives/Presence/versions/1.0.9/Presence";

// A browser gives content under [inert] no Tab stop, click, focus or place in
// the screen reader tree. jsdom does none of that itself, so these tests hold
// the one thing that switches it on: the attribute reaching the DOM.
const takesInput = () => screen.getByRole("button", { name: "Action" }).closest("[inert]") === null;
const boundary = () => screen.getByTestId("motion.presence");
const subject = (present: boolean, keepMounted = false) => (
  <Presence present={present} keepMounted={keepMounted}>
    <button>Action</button>
  </Presence>
);

describe(`Presence 1.0.9-draft.1 input ownership on React ${reactVersion}`, () => {
  it("leaves open content usable", () => {
    render(subject(true));
    expect(takesInput()).toBe(true);
  });

  it("shuts closing content out at once, while it is still on screen", () => {
    const { rerender } = render(subject(true));
    rerender(subject(false));
    expect(boundary()).toHaveAttribute("data-presence-phase", "exiting");
    expect(takesInput()).toBe(false);
  });

  it("gives input back when closing is interrupted", () => {
    const { rerender } = render(subject(true));
    rerender(subject(false));
    rerender(subject(true));
    expect(takesInput()).toBe(true);
  });

  it("keeps content that stays mounted while closed shut out", () => {
    render(subject(false, true));
    expect(screen.getByText("Action").closest("[inert]")).not.toBeNull();
  });
});
