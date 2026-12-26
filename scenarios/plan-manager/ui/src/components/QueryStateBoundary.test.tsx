/**
 * AsyncBoundary tests — the three non-happy states (loading / error / empty)
 * each render their own role + test id, and children render only when settled.
 */
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, screen } from "@testing-library/react";

import { QueryStateBoundary } from "./QueryStateBoundary";
import { selectors } from "../consts/selectors";
import { makeApiError } from "../api/client";
import { renderWithProviders } from "../test-utils";

const wrap = (ui: React.ReactElement) =>
  renderWithProviders(ui);

describe("AsyncBoundary", () => {
  afterEach(() => {
    cleanup();
  });

  it("renders the loading state with a status role", () => {
    wrap(
      <QueryStateBoundary isLoading error={null} testIdPrefix="x">
        <span>child</span>
      </QueryStateBoundary>,
    );
    expect(screen.getByTestId(`x-${selectors.asyncSuffix.loading}`)).toContainElement(screen.getByRole("status"));
  });

  it("renders a translated error with an alert role", () => {
    wrap(
      <QueryStateBoundary isLoading={false} error={makeApiError("not_found", "missing", 404)} testIdPrefix="x">
        <span>child</span>
      </QueryStateBoundary>,
    );
    expect(screen.getByTestId(`x-${selectors.asyncSuffix.error}`)).toContainElement(screen.getByRole("alert"));
  });

  it("renders the empty state when isEmpty is set", () => {
    wrap(
      <QueryStateBoundary isLoading={false} error={null} isEmpty testIdPrefix="x">
        <span>child</span>
      </QueryStateBoundary>,
    );
    expect(screen.getByTestId(`x-${selectors.asyncSuffix.empty}`)).toBeInTheDocument();
  });

  it("renders children when settled and non-empty", () => {
    wrap(
      <QueryStateBoundary isLoading={false} error={null} testIdPrefix="x">
        <span data-testid="child" />
      </QueryStateBoundary>,
    );
    expect(screen.getByTestId("child")).toBeInTheDocument();
  });
});
