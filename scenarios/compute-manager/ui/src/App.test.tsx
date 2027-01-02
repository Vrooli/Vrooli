import { createFixture } from "@vrooli/compute-ui/fixtures";
import { render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import App from "./App";
import { selectors } from "./consts/selectors";

afterEach(() => { window.history.replaceState(null, "", "/"); });

describe("the app at its real address", () => {
  it("opens on the computers", async () => {
    const { clients, clock, timeZone } = await createFixture("home");
    render(<App start={{ clients, clock, timeZone }} />);
    expect(await screen.findByTestId(selectors.home.computers)).toBeInTheDocument();
  });

  it("opens straight on one computer, whatever its id holds", async () => {
    window.history.replaceState(null, "", `/computers/${encodeURIComponent("found:cobalt/42")}`);
    const { clients, clock, timeZone, controls } = await createFixture("home");
    render(<App start={{ clients, clock, timeZone }} />);
    expect(await screen.findByRole("heading", { level: 1 })).toBeInTheDocument();
    expect(controls.calls).toContain("GetComputer");
  });
});
