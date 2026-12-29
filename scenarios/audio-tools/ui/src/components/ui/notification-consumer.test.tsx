import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, screen, within } from "@testing-library/react";
import { renderWithProviders as render } from "../../test-utils";

import { Toast } from "@vrooli/react-component-library/Toast/1";
import { ToastManagerProvider, useToastActions, useToastManager, type ToastActions, type ToastInput } from "@vrooli/react-component-library/ToastManager/1";

let actions: ToastActions;

function CaptureActions() {
  actions = useToastActions();
  return null;
}

function ManagedTitles() {
  const { toasts } = useToastManager();
  return <output data-testid="managed-toasts">{toasts.map(({ title }) => title).join("|")}</output>;
}

function renderToaster(...notices: ToastInput[]) {
  render(
    <ToastManagerProvider defaultDurationMs={8000}>
      <CaptureActions />
      <ManagedTitles />
      <Toast />
    </ToastManagerProvider>,
  );
  const ids: string[] = [];
  act(() => {
    for (const notice of notices) ids.push(actions.push(notice));
  });
  return ids;
}

const TITLE = "Hello toast";
const MESSAGE = "Body text here";
const titleSelector = { selector: "[data-rcl-toast-title]" };

beforeEach(() => {
  vi.useFakeTimers();
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

describe("audio-tools notifications on the shared Toast manager", () => {
  it("renders a title and message pushed through the manager", () => {
    renderToaster({ title: TITLE, message: MESSAGE });
    expect(screen.getByText(TITLE, titleSelector)).toBeInTheDocument();
    expect(screen.getByText(MESSAGE, { selector: "[data-rcl-toast-message]" })).toBeInTheDocument();
  });

  it("renders and invokes a domain action", () => {
    const onSelect = vi.fn();
    const action = { label: "View status", onSelect };
    renderToaster({ title: TITLE, action });
    fireEvent.click(screen.getByRole("button", { name: action.label }));
    expect(onSelect).toHaveBeenCalledOnce();
  });

  it("omits message content when no message is provided", () => {
    renderToaster({ title: TITLE });
    expect(screen.getByText(TITLE, titleSelector)).toBeInTheDocument();
    expect(screen.queryByText(MESSAGE, { selector: "[data-rcl-toast-message]" })).not.toBeInTheDocument();
  });

  it("dismisses a toast with its labelled control", () => {
    renderToaster({ id: "dismiss-test", title: TITLE });
    const toast = screen.getByText(TITLE, titleSelector).closest("[data-rcl-toast]");
    if (!(toast instanceof HTMLElement)) throw new Error("Missing toast container");
    fireEvent.click(within(toast).getByRole("button", { name: "Dismiss notification" }));
    act(() => { vi.advanceTimersByTime(250); });
    expect(screen.queryByText(TITLE, titleSelector)).not.toBeInTheDocument();
  });

  it("auto-dismisses after the configured duration", () => {
    renderToaster({ id: "auto-dismiss-test", title: TITLE });
    expect(screen.getByText(TITLE, titleSelector)).toBeInTheDocument();
    act(() => { vi.advanceTimersByTime(8250); });
    expect(screen.getByTestId("managed-toasts")).toBeEmptyDOMElement();
  });

  it("dismisses only the requested toast id", () => {
    const target = { id: "targeted-id", title: "Targeted" };
    const other = { id: "other-id", title: "Other" };
    renderToaster(target, other);
    act(() => actions.dismiss(target.id));
    expect(screen.getByTestId("managed-toasts")).not.toHaveTextContent(target.title);
    expect(screen.getByText(other.title, titleSelector)).toBeInTheDocument();
  });

  it("retains provided toast ids and renders simultaneous notices", () => {
    const first = { id: "multi-1", title: "First" };
    const second = { id: "multi-2", title: "Second" };
    expect(renderToaster(first, second)).toEqual([first.id, second.id]);
    expect(screen.getByText(first.title, titleSelector)).toBeInTheDocument();
    expect(screen.getByText(second.title, titleSelector)).toBeInTheDocument();
  });

  it("exposes each notice as an accessible polite status", () => {
    renderToaster({ title: TITLE, message: MESSAGE });
    const notice = document.querySelector("[data-vrooli-live-announcer]");
    expect(notice).toHaveAttribute("aria-live", "polite");
    expect(notice).toHaveTextContent(TITLE);
    expect(notice).toHaveTextContent(MESSAGE);
    expect(screen.getByTestId("feedback.toast")).not.toHaveAttribute("aria-live");
    expect(screen.getByRole("region", { name: "Notifications" })).toBeInTheDocument();
  });
});
