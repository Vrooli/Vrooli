import { act, fireEvent, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../../test-utils";
import { Toast } from "@vrooli/react-component-library/Toast/1";
import { ToastManagerProvider, useToastActions } from "@vrooli/react-component-library/ToastManager/1";

function Harness() {
  const { push } = useToastActions();
  return <>
    <button onClick={() => push({ title: "Info message", tone: "info", durationMs: 0 })}>Info</button>
    <button onClick={() => push({ title: "Success message", tone: "success", durationMs: 0 })}>Success</button>
    <button onClick={() => push({ title: "Error message", tone: "error", durationMs: 0 })}>Error</button>
    <button onClick={() => push({ title: "Warning message", tone: "warning", durationMs: 0 })}>Warning</button>
    <button onClick={() => push({ title: "Transient message", tone: "info" })}>Transient</button>
    <button onClick={() => push({ title: "Persistent message", tone: "info", durationMs: 0 })}>Persistent</button>
  </>;
}

function renderNotifications() {
  return renderWithProviders(<ToastManagerProvider><Harness /><Toast /></ToastManagerProvider>);
}

describe("shared notification surface", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it("renders tones through the shared notification region", () => {
    renderNotifications();
    fireEvent.click(screen.getByRole("button", { name: "Info" }));
    fireEvent.click(screen.getByRole("button", { name: "Success" }));
    fireEvent.click(screen.getByRole("button", { name: "Error" }));
    fireEvent.click(screen.getByRole("button", { name: "Warning" }));
    expect(screen.getByRole("region", { name: "Notifications" })).toBeInTheDocument();
    expect(document.querySelector('[data-rcl-toast][data-tone="info"]')).toHaveTextContent("Info message");
    expect(document.querySelector('[data-rcl-toast][data-tone="success"]')).toHaveTextContent("Success message");
    expect(document.querySelector('[data-rcl-toast][data-tone="error"]')).toHaveTextContent("Error message");
    expect(document.querySelector('[data-rcl-toast][data-tone="warning"]')).toHaveTextContent("Warning message");
  });

  it("expires transient notices and keeps duration-zero notices until dismissed", async () => {
    renderNotifications();
    fireEvent.click(screen.getByRole("button", { name: "Transient" }));
    fireEvent.click(screen.getByRole("button", { name: "Persistent" }));
    await act(async () => { await vi.advanceTimersByTimeAsync(5300); });
    await act(async () => { await vi.advanceTimersByTimeAsync(300); });
    expect(document.querySelector('[data-rcl-toast-title="true"]')?.textContent).toBe("Persistent message");
    fireEvent.click(screen.getAllByRole("button", { name: "Dismiss notification" })[0]!);
    await act(async () => { await vi.advanceTimersByTimeAsync(250); });
    expect(document.querySelector('[data-rcl-toast-title="true"]')).toBeNull();
  });
});
