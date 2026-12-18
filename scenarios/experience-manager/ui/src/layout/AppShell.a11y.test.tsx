/**
 * AppShell accessibility regression test. Renders the full route table through
 * the test-only memory router so axe sees the actual structural composition
 * (header + landmark nav + main + bottom landmark nav). Feature cards keep
 * their own a11y tests.
 */
import { afterEach, beforeEach, describe, it } from "vitest";
import { cleanup } from "@testing-library/react";
import { Route, Routes } from "react-router-dom";

import { expectNoA11yViolations, renderWithProviders } from "../test-utils";
import { setLocale } from "../i18n";
import { AppShell } from "./AppShell";

describe("AppShell accessibility", () => {
  beforeEach(async () => {
    await setLocale("en");
  });

  afterEach(() => {
    cleanup();
  });

  it("renders the shell without axe violations in English", async () => {
    const { container } = renderWithProviders(
      <Routes><Route element={<AppShell />}><Route path="/" element={<p>Content</p>} /></Route></Routes>,
    );
    expect(container.querySelector("main")).not.toBeNull();
    await expectNoA11yViolations(container);
  });
});
