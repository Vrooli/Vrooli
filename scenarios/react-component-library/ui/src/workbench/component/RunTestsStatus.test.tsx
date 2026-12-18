import { cleanup, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { setLocale } from "../../i18n";
import { renderWithProviders } from "../../test-utils";
import { RunTestsStatus } from "./RunTestsStatus";

describe("RunTestsStatus", () => {
  beforeEach(async () => {
    await setLocale("en");
  });
  afterEach(cleanup);

  it("says a run is waiting its turn, with its place, rather than leaving it to read as stuck or failed", () => {
    renderWithProviders(
      <RunTestsStatus error={null} outcome={null} queue={{ state: "waiting", position: 3 }} />,
      { withoutRouter: true },
    );
    expect(
      screen.getByText(/^Waiting for the test browser: place 3 in the queue\.$/),
    ).toBeInTheDocument();
  });

  it("says nothing extra once the run has the browser", () => {
    const { container } = renderWithProviders(
      <RunTestsStatus error={null} outcome={null} queue={{ state: "running" }} />,
      { withoutRouter: true },
    );
    expect(container).toBeEmptyDOMElement();
  });

  it("says nothing extra when the API did not say where the run stands", () => {
    const { container } = renderWithProviders(<RunTestsStatus error={null} outcome={null} />, {
      withoutRouter: true,
    });
    expect(container).toBeEmptyDOMElement();
  });
});
