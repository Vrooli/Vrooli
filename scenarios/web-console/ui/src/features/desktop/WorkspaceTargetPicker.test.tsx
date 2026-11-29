import { createRef, type ComponentProps } from "react";
import { fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { renderWithProviders as render } from "../../test-utils";
import { WorkspaceTargetPicker } from "./WorkspaceTargetPicker";

function pickerProps(): ComponentProps<typeof WorkspaceTargetPicker> {
  return {
    open: true,
    returnFocusRef: createRef<HTMLElement>(),
    targets: [
      { id: "default", name: "Studio browser", kind: "browser", availability: "ready", driver: "human" },
      { id: "virtual", name: "Pixel 9", kind: "emulator", availability: "ready", driver: "agent",
        attached_conversations: [{ id: "first", label: "First conversation" }, { id: "second", label: "Second conversation" }] },
      { id: "handset", name: "Desk phone", kind: "device", availability: "offline", driver: "idle" },
    ],
    selected: { id: "default", kind: "browser" },
    busy: false,
    onClose: vi.fn(),
    onSelect: vi.fn(),
    onNewBrowser: vi.fn(),
    onBrowseEmulators: vi.fn(),
    onBrowsePhysical: vi.fn(),
  };
}

describe("WorkspaceTargetPicker", () => {
  it("presents the selected target, device kind and confirmed owner status in each full-row button", () => {
    const props = pickerProps();
    render(<WorkspaceTargetPicker {...props} />);

    const dialog = screen.getByRole("dialog", { name: "Switch target" });
    const list = within(dialog).getByRole("list", { name: "Targets" });
    expect(within(list).getByRole("button", { name: "Studio browser", description: "Browser In use" })).toHaveAttribute("aria-current", "true");
    expect(within(list).getByRole("button", { name: "Pixel 9", description: "Emulator Agent driving Shared with First conversation, Second conversation" })).not.toHaveAttribute("aria-current");
    fireEvent.click(within(list).getByRole("button", { name: "Desk phone", description: "Physical device Offline" }));
    expect(props.onSelect).toHaveBeenCalledWith(props.targets[2]);
  });

  it("keeps the Add or connect options and their descriptions reachable from the footer", () => {
    const props = pickerProps();
    render(<WorkspaceTargetPicker {...props} selected={undefined} />);
    fireEvent.click(screen.getByRole("button", { name: "Add or connect" }));

    const dialog = screen.getByRole("dialog", { name: "Add or connect" });
    const options = within(dialog).getByRole("list", { name: "Add a target" });
    const phone = within(options).getByRole("button", { name: "Connect a device", description: "Find or reconnect a physical Android device." });
    fireEvent.click(phone);
    expect(props.onBrowsePhysical).toHaveBeenCalledOnce();
    fireEvent.click(within(dialog).getByRole("button", { name: "Back to targets" }));
    expect(screen.getByRole("dialog", { name: "Browser & devices" })).toBeVisible();
  });
});
