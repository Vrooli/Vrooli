import { SCENES } from "@vrooli/compute-ui/fixtures";
import { act, screen } from "@testing-library/react";
import { beforeEach, describe, it } from "vitest";

import { expectNoA11yViolations, openApp } from "../test-utils";

beforeEach(() => { sessionStorage.clear(); });

// Panels both apps share are checked in their own package. These are the pages and this app's own panels.
const names = Object.entries(SCENES).filter(([, scene]) => !scene.panels?.length || scene.panels.some((panel) => panel.kind === "app")).map(([name]) => name);

describe("every page", () => {
  it.each(names)("%s has no accessibility faults", async (name) => {
    await openApp(name);
    await screen.findByRole("heading", { level: 1 });
    // Everything a page asks for on opening arrives well within this.
    await act(() => new Promise((resolve) => { setTimeout(resolve, 80); }));
    await act(() => expectNoA11yViolations(document.body));
  });
});
