import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";

import { Toast } from "@vrooli/react-component-library/Toast/1";
import { ToastManagerProvider, useToastActions, useToastManager, type ToastActions } from "@vrooli/react-component-library/ToastManager/1";

let actions: ToastActions;

function CaptureActions() {
  actions = useToastActions();
  return null;
}

function ManagedTitles() {
  const { toasts } = useToastManager();
  return <output data-testid="managed-toasts">{toasts.map(({ title }) => title).join("|")}</output>;
}

function renderToaster() {
  return render(
    <ToastManagerProvider defaultDurationMs={8000}>
      <CaptureActions />
      <ManagedTitles />
      <Toast />
    </ToastManagerProvider>,
  );
}

const TITLE = "Hello toast";
const MESSAGE = "Body text here";

beforeEach(() => {
  vi.useFakeTimers();
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

describe("audio-tools notifications on the shared Toast manager", () => {
  it("renders a title and message pushed through the manager", () => {
    renderToaster();
    act(() => actions.push({ title: TITLE, message: MESSAGE }));
    expect(screen.getByText(TITLE, { selector: "[data-rcl-toast-title]" })).toBeInTheDocument();
    expect(screen.getByText(MESSAGE, { selector: "[data-rcl-toast-message]" })).toBeInTheDocument();
  });

  it("renders and invokes a domain action", () => {
    const onSelect = vi.fn();
    renderToaster();
    act(() => actions.push({ title: TITLE, action: { label: "View status", onSelect } }));
    fireEvent.click(screen.getByRole("button", { name: "View status" }));
    expect(onSelect).toHaveBeenCalledOnce();
  });

  it("omits message content when no message is provided", () => {
    renderToaster();
    act(() => actions.push({ title: TITLE }));
    expect(screen.getByText(TITLE, { selector: "[data-rcl-toast-title]" })).toBeInTheDocument();
    expect(screen.queryByText(MESSAGE, { selector: "[data-rcl-toast-message]" })).not.toBeInTheDocument();
  });

  it("dismisses a toast with its labelled control", () => {
    renderToaster();
    act(() => actions.push({ id: "dismiss-test", title: "Dismissible" }));
    const toast = screen.getByText("Dismissible", { selector: "[data-rcl-toast-title]" }).closest("[data-rcl-toast]") as HTMLElement;
    fireEvent.click(within(toast).getByRole("button", { name: "Dismiss notification" }));
    act(() => vi.advanceTimersByTime(250));
    expect(screen.queryByText("Dismissible", { selector: "[data-rcl-toast-title]" })).not.toBeInTheDocument();
  });

  it("auto-dismisses after the configured duration", () => {
    renderToaster();
    act(() => actions.push({ id: "auto-dismiss-test", title: "Auto-dismiss" }));
    expect(screen.getByText("Auto-dismiss", { selector: "[data-rcl-toast-title]" })).toBeInTheDocument();
    act(() => vi.advanceTimersByTime(8250));
    expect(screen.getByTestId("managed-toasts")).toBeEmptyDOMElement();
  });

  it("dismisses only the requested toast id", () => {
    renderToaster();
    act(() => {
      actions.push({ id: "targeted-id", title: "Targeted" });
      actions.push({ id: "other-id", title: "Other" });
    });
    act(() => actions.dismiss("targeted-id"));
    expect(screen.getByTestId("managed-toasts")).not.toHaveTextContent("Targeted");
    expect(screen.getByText("Other", { selector: "[data-rcl-toast-title]" })).toBeInTheDocument();
  });

  it("retains provided toast ids and renders simultaneous notices", () => {
    renderToaster();
    act(() => {
      expect(actions.push({ id: "multi-1", title: "First" })).toBe("multi-1");
      expect(actions.push({ id: "multi-2", title: "Second" })).toBe("multi-2");
    });
    expect(screen.getByText("First", { selector: "[data-rcl-toast-title]" })).toBeInTheDocument();
    expect(screen.getByText("Second", { selector: "[data-rcl-toast-title]" })).toBeInTheDocument();
  });

  it("exposes each notice as an accessible polite status", () => {
    renderToaster();
    act(() => actions.push({ title: TITLE, message: MESSAGE }));
    const notice = document.querySelector("[data-vrooli-live-announcer]");
    expect(notice).toHaveAttribute("aria-live", "polite");
    expect(notice).toHaveTextContent(TITLE);
    expect(notice).toHaveTextContent(MESSAGE);
    expect(screen.getByTestId("feedback.toast")).not.toHaveAttribute("aria-live");
    expect(screen.getByRole("region", { name: "Notifications" })).toBeInTheDocument();
  });
});
