/**
 * AppShell accessibility regression test. Renders the full route table through
 * the test-only memory router so axe sees the actual structural composition
 * (header + landmark nav + main + bottom landmark nav). Feature cards keep
 * their own a11y tests.
 */
import { afterEach, beforeEach, describe, it, vi } from "vitest";
import { act, cleanup, screen } from "@testing-library/react";
import { create } from "@bufbuild/protobuf";
import { ResponseSchema } from "@vrooli/proto-types/asset-studio/v1/shared/health_pb";

import { expectNoA11yViolations, renderWithProviders } from "../test-utils";
import { setLocale } from "../i18n";
import { TestAppRouter } from "../app/routes";
import { Providers } from "../app/providers";
import { selectors } from "../consts/selectors";
import * as studioApi from "../api/studio";
import * as healthApi from "../api/health";

describe("AppShell accessibility", () => {
  beforeEach(async () => {
    await setLocale("en");
    vi.spyOn(studioApi, "listIdentities").mockResolvedValue([]);
    vi.spyOn(healthApi, "fetchHealth").mockResolvedValue(create(ResponseSchema, {
      status: "healthy",
      service: "asset-studio",
      timestamp: "2026-01-01T00:00:00Z",
    }));
  });

  afterEach(() => {
    cleanup();
    vi.mocked(studioApi.listIdentities).mockRestore();
    vi.mocked(healthApi.fetchHealth).mockRestore();
  });

  it("renders the shell without axe violations in English", async () => {
    const { container } = await act(async () => renderWithProviders(
      <Providers><TestAppRouter initialEntries={["/"]} /></Providers>,
      { withoutRouter: true },
    ));
    await screen.findByTestId(selectors.health.serviceValue);
    await expectNoA11yViolations(container);
  });

  it("exposes exactly one primary navigation landmark", async () => {
    await act(async () => renderWithProviders(
      <Providers><TestAppRouter initialEntries={["/"]} /></Providers>,
      { withoutRouter: true },
    ));
    await screen.findByTestId(selectors.health.serviceValue);

    expect(screen.getByRole("navigation", { name: "Primary navigation" })).toBeInTheDocument();
    expect(screen.getByTestId(`${selectors.layout.shell}-tabs`)).toBeInTheDocument();
  });
});
