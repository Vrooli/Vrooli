import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { AppErrorBoundary, SectionErrorBoundary } from "./AppErrorBoundary";

function Broken({ fail }: { fail: boolean }) {
  if (fail) throw new Error("panel failed");
  return <p>Panel recovered</p>;
}

beforeEach(() => vi.spyOn(console, "error").mockImplementation(() => undefined));
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe("Scenario to Desktop error recovery", () => {
  it("shows recovered children normally and reports failures", () => {
    const onError = vi.fn();
    const { rerender } = render(
      <AppErrorBoundary onError={onError}><Broken fail={false} /></AppErrorBoundary>,
    );
    expect(screen.getByText("Panel recovered")).toBeInTheDocument();
    rerender(<AppErrorBoundary onError={onError}><Broken fail /></AppErrorBoundary>);
    expect(screen.getByRole("alert")).toHaveTextContent("panel failed");
    expect(onError).toHaveBeenCalledOnce();
  });

  it("renders an explicit fallback", () => {
    render(<AppErrorBoundary fallback={<p>Custom recovery</p>}><Broken fail /></AppErrorBoundary>);
    expect(screen.getByText("Custom recovery")).toBeInTheDocument();
  });

  it("keeps named section recovery, retry, and inventory navigation", () => {
    let fail = true;
    function Conditional() { return <Broken fail={fail} />; }
    render(<SectionErrorBoundary name="Docs"><Conditional /></SectionErrorBoundary>);
    expect(screen.getByRole("alert")).toHaveTextContent("Something went wrong in Docs");
    expect(screen.getByRole("button", { name: "Go to Inventory" })).toBeInTheDocument();
    fail = false;
    fireEvent.click(screen.getByRole("button", { name: "Try Again" }));
    expect(screen.getByText("Panel recovered")).toBeInTheDocument();
  });
});
