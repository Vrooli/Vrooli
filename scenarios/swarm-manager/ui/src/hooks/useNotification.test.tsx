import { fireEvent, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { Toast } from "@vrooli/react-component-library/Toast/1";
import { ToastManagerProvider } from "@vrooli/react-component-library/ToastManager/1";
import { renderWithProviders } from "../test-utils/renderWithProviders";
import { useNotification } from "./useNotification";

function Harness({ onAction }: { onAction: () => void }) {
  const { notify } = useNotification();
  return <>
    <button onClick={() => notify({ kind: "error", message: "Retry failed", key: "retry", action: { label: "Retry", onClick: onAction } })}>error</button>
    <button onClick={() => notify({ kind: "success", message: "Saved", key: "save" })}>success</button>
  </>;
}

function renderNotifications(onAction = vi.fn()) {
  renderWithProviders(<ToastManagerProvider><Harness onAction={onAction} /><Toast /></ToastManagerProvider>);
  return onAction;
}

describe("swarm notifications", () => {
  it("keeps actionable errors visible until the operator handles them", async () => {
    const onAction = renderNotifications();
    fireEvent.click(screen.getByRole("button", { name: "error" }));
    const error = screen.getByRole("alert", { name: /Retry failed/ });
    expect(error).toHaveAttribute("data-tone", "error");
    fireEvent.click(screen.getByRole("button", { name: "Retry" }));
    expect(onAction).toHaveBeenCalledOnce();
    await waitFor(() => expect(screen.queryByRole("alert", { name: /Retry failed/ })).not.toBeInTheDocument());
  });

  it("replaces a repeated operation notice in place", () => {
    renderNotifications();
    fireEvent.click(screen.getByRole("button", { name: "success" }));
    const notice = screen.getByRole("status", { name: /Saved/ });
    fireEvent.click(screen.getByRole("button", { name: "success" }));
    expect(screen.getAllByRole("status", { name: /Saved/ })).toHaveLength(1);
    expect(screen.getByRole("status", { name: /Saved/ })).toBe(notice);
  });
});
