import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import AppErrorBoundary, { SectionErrorFallback } from "./AppErrorBoundary";

function Broken({ fail }: { fail: boolean }) {
  if (fail) throw new Error("preview failed");
  return <p>Preview recovered</p>;
}

beforeEach(() => vi.spyOn(console, "error").mockImplementation(() => undefined));
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe("App Monitor recovery boundary", () => {
  it("shows the full recovery details and returns to children after reset", () => {
    let fail = true;
    function Conditional() { return <Broken fail={fail} />; }
    render(<AppErrorBoundary><Conditional /></AppErrorBoundary>);
    expect(screen.getByRole("alert")).toHaveTextContent("preview failed");
    expect(screen.getByText("Show stack trace")).toBeInTheDocument();
    fail = false;
    fireEvent.click(screen.getByRole("button", { name: "Return to App" }));
    expect(screen.getByText("Preview recovered")).toBeInTheDocument();
  });

  it("keeps section fallback copy and retry behavior", () => {
    let fail = true;
    function Conditional() { return <Broken fail={fail} />; }
    render(<AppErrorBoundary fallback={SectionErrorFallback}><Conditional /></AppErrorBoundary>);
    expect(screen.getByText("This section failed to load.")).toBeInTheDocument();
    expect(screen.getByText("preview failed")).toBeInTheDocument();
    fail = false;
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(screen.getByText("Preview recovered")).toBeInTheDocument();
  });
});
