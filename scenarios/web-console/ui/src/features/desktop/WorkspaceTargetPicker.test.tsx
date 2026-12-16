import { createRef, type ComponentProps } from "react";
import { fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { renderWithProviders as render } from "../../test-utils";
import { strings } from "../../consts/strings";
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

    const dialog = screen.getByRole("dialog", { name: strings.workspaceTargetPicker.title.switch });
    expect(within(dialog).getByText(strings.workspaceTargetPicker.targetGuide)).toBeVisible();
    const list = within(dialog).getByRole("list", { name: strings.workspaceTargetPicker.action.targetsLabel });
    expect(within(list).getByRole("button", { name: "Studio browser", description: `${strings.workspaceTargetPicker.kind.browser} ${strings.workspaceTargetPicker.status.inUse}` })).toHaveAttribute("aria-current", "true");
    expect(within(list).getByRole("button", { name: "Pixel 9", description: `${strings.workspaceTargetPicker.kind.emulator} ${strings.workspaceTargetPicker.status.agentDriving} ${strings.workspaceTargetPicker.attachment.shared} First conversation, Second conversation` })).not.toHaveAttribute("aria-current");
    fireEvent.click(within(list).getByRole("button", { name: "Desk phone", description: `${strings.workspaceTargetPicker.kind.physicalDevice} ${strings.workspaceTargetPicker.status.offline}` }));
    expect(props.onSelect).toHaveBeenCalledWith(props.targets[2]);
  });

  it("explains sharing without granting access when a conversation opens the picker", () => {
    const props = pickerProps();
    render(<WorkspaceTargetPicker {...props} selected={undefined} shareLabel="Share with Research" />);
    expect(screen.getByText(strings.workspaceTargetPicker.browserShareGuide)).toBeVisible();
    expect(props.onSelect).not.toHaveBeenCalled();
    expect(props.onNewBrowser).not.toHaveBeenCalled();
  });

  it("keeps the Add or connect options and their descriptions reachable from the footer", () => {
    const props = pickerProps();
    render(<WorkspaceTargetPicker {...props} selected={undefined} />);
    fireEvent.click(screen.getByRole("button", { name: strings.workspaceTargetPicker.title.add }));

    const dialog = screen.getByRole("dialog", { name: strings.workspaceTargetPicker.title.add });
    const options = within(dialog).getByRole("list", { name: strings.workspaceTargetPicker.add.listLabel });
    const phone = within(options).getByRole("button", { name: strings.workspaceTargetPicker.title.physical, description: strings.workspaceTargetPicker.add.physicalDescription });
    fireEvent.click(phone);
    expect(props.onBrowsePhysical).toHaveBeenCalledOnce();
    fireEvent.click(within(dialog).getByRole("button", { name: strings.workspaceTargetPicker.action.backToTargets }));
    expect(screen.getByRole("dialog", { name: strings.workspaceTargetPicker.title.targets })).toBeVisible();
  });
});
