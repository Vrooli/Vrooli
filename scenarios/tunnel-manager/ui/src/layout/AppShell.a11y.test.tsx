/**
 * AppShell accessibility regression test. Renders the full route table through
 * the test-only memory router so axe sees the actual structural composition
 * (header + landmark nav + main + bottom landmark nav). Feature cards keep
 * their own a11y tests.
 */
import { afterEach, beforeEach, describe, it } from "vitest";
import { act, cleanup, screen } from "@testing-library/react";

import { expectNoA11yViolations, renderWithProviders } from "../test-utils";
import { setLocale } from "../i18n";
import { selectors } from "../consts/selectors";
import { TestAppRouter } from "../app/routes";

describe("AppShell accessibility", () => {
  beforeEach(async () => {
    await setLocale("en");
  });

  afterEach(() => {
    cleanup();
  });

  it("renders the shell without axe violations in English", { timeout: 20000 }, async () => {
    const { container } = renderWithProviders(
      <TestAppRouter initialEntries={["/admin/overview"]} />,
      { withoutRouter: true },
    );
    await screen.findByTestId(selectors.pages.overview, {}, { timeout: 8000 });
    await act(async () => {
      await expectNoA11yViolations(container);
    });
  });
});
