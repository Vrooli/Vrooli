import { fireEvent, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { renderWithProviders } from "../test-utils/renderWithProviders";
import { ErrorBoundary } from "./AppErrorBoundary";

it("offers deliberate stale-module recovery without clearing drafts or reloading automatically", () => {
  localStorage.setItem("gct.commitMessage", "Operator draft");
  sessionStorage.setItem(
    "gct.proposals.draft.example",
    "Retained proposal wording",
  );
  const reload = vi.fn();
  renderWithProviders(
    <ErrorBoundary onReload={reload}>
      <div>Workspace</div>
    </ErrorBoundary>,
  );
  const failure = new Event("vite:preloadError", { cancelable: true });
  fireEvent(window, failure);
  expect(failure.defaultPrevented).toBe(true);
  expect(screen.getByRole("alert")).toHaveTextContent("An updated UI is available");
  expect(reload).not.toHaveBeenCalled();
  expect(
    screen.queryByRole("button", { name: /reset/i }),
  ).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Reload updated UI" }));
  expect(reload).toHaveBeenCalledOnce();
  expect(localStorage.getItem("gct.commitMessage")).toBe("Operator draft");
  expect(sessionStorage.getItem("gct.proposals.draft.example")).toBe(
    "Retained proposal wording",
  );
});

it("shows safe preference reset only for a render failure and keeps the saved message", () => {
  localStorage.setItem("gct.commitMessage", "Operator draft");
  function Broken() {
    throw new Error("render failed");
    return null;
  }
  renderWithProviders(<ErrorBoundary><Broken /></ErrorBoundary>);

  expect(screen.getByRole("alert")).toHaveTextContent("Something went wrong");
  expect(screen.getByRole("button", { name: "Reload" })).toBeInTheDocument();
  expect(screen.getByRole("button", { name: /Reset UI preferences/ })).toBeInTheDocument();
  expect(localStorage.getItem("gct.commitMessage")).toBe("Operator draft");
});
