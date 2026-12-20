import { act, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { Toast } from "@vrooli/react-component-library/Toast/1";
import { ToastManagerProvider, useToastActions } from "@vrooli/react-component-library/ToastManager/1";
import { renderWithProviders } from "../../test-utils";

function Pusher({ onReady }: { onReady: (push: ReturnType<typeof useToastActions>["push"]) => void }) {
  const { push } = useToastActions();
  onReady(push);
  return null;
}

function Notifications({ onReady }: { onReady: (push: ReturnType<typeof useToastActions>["push"]) => void }) {
  return <ToastManagerProvider><Pusher onReady={onReady} /><Toast /></ToastManagerProvider>;
}

describe("shared notification surface", () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it("auto-dismisses transient notifications", async () => {
    let push!: ReturnType<typeof useToastActions>["push"];
    renderWithProviders(<Notifications onReady={(action) => { push = action; }} />);
    act(() => { push({ tone: "info", title: "title-x", durationMs: 1200 }); });
    expect(screen.getByTestId("feedback.toast.viewport")).toHaveTextContent("title-x");
    act(() => { vi.advanceTimersByTime(1200); });
    await waitFor(() => expect(screen.getByTestId("feedback.toast.viewport")).not.toHaveTextContent("title-x"));
  });

  it("dismisses notifications on user action", async () => {
    vi.useRealTimers();
    let push!: ReturnType<typeof useToastActions>["push"];
    renderWithProviders(<Notifications onReady={(action) => { push = action; }} />);
    act(() => { push({ tone: "error", title: "bad-x", durationMs: 0 }); });
    act(() => { screen.getByRole("button", { name: "Dismiss notification" }).click(); });
    await waitFor(() => expect(screen.getByTestId("feedback.toast.viewport")).not.toHaveTextContent("bad-x"));
  });
});
