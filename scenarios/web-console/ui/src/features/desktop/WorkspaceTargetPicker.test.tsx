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

    const dialog = screen.getByRole("region", { name: strings.workspaceTargetPicker.title.switch });
    expect(within(dialog).getByText(strings.workspaceTargetPicker.targetGuide)).toBeVisible();
    const list = within(dialog).getByRole("list", { name: strings.workspaceTargetPicker.action.targetsLabel });
    const headings = within(list).getAllByRole("heading");
    expect(headings).toHaveLength(3);
    expect(headings[0]).toHaveTextContent(strings.workspaceTargetPicker.inUseHere);
    expect(headings[1]).toHaveTextContent(strings.workspaceTargetPicker.availableGroup);
    expect(headings[2]).toHaveTextContent(strings.workspaceTargetPicker.offlineGroup);
    expect(within(list).getByRole("button", { name: "Studio browser", description: `${strings.workspaceTargetPicker.kind.browser} ${strings.workspaceTargetPicker.status.inUse}` })).toHaveAttribute("aria-current", "true");
    expect(within(list).getByRole("button", { name: "Pixel 9", description: `${strings.workspaceTargetPicker.kind.emulator} ${strings.workspaceTargetPicker.status.agentDriving} ${strings.workspaceTargetPicker.attachment.shared} First conversation, Second conversation` })).not.toHaveAttribute("aria-current");
    fireEvent.click(within(list).getByRole("button", { name: "Desk phone", description: `${strings.workspaceTargetPicker.kind.physicalDevice} ${strings.workspaceTargetPicker.status.offline}` }));
    expect(props.onSelect).toHaveBeenCalledWith(props.targets[2]);
  });

  it("does not connect automatically when opening the picker", () => {
    const props = pickerProps();
    render(<WorkspaceTargetPicker {...props} selected={undefined} />);
    expect(screen.getByRole("heading", { level: 1 })).toHaveFocus();
    expect(props.onSelect).not.toHaveBeenCalled();
    expect(props.onNewBrowser).not.toHaveBeenCalled();
  });

  it("shows a dependency recovery notice with a heal action and its async state", () => {
    const props = pickerProps();
    const onRun = vi.fn();
    const { rerender } = render(<WorkspaceTargetPicker {...props} recovery={{
      message: "Device Control is down", actionLabel: "Restart", pendingLabel: "Restarting…", pending: false, onRun,
    }} />);
    expect(screen.getByText("Device Control is down")).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "Restart" }));
    expect(onRun).toHaveBeenCalledOnce();

    rerender(<WorkspaceTargetPicker {...props} recovery={{
      message: "Device Control is down", actionLabel: "Restart", pendingLabel: "Restarting…", pending: true,
      outcome: { success: false, text: "Restart failed" }, onRun,
    }} />);
    expect(screen.getByRole("button", { name: "Restarting…" })).toBeDisabled();
    expect(screen.getByText("Restart failed")).toBeVisible();
  });

  it("opens a fresh browser directly without selecting a saved profile or an existing tab", () => {
    const props = pickerProps();
    const onFresh = vi.fn();
    render(<WorkspaceTargetPicker {...props} selected={undefined} onFresh={onFresh} />);
    const fresh = screen.getByRole("button", { name: strings.workspaceTargetPicker.freshBrowser });
    expect(fresh).toHaveAccessibleDescription(strings.workspaceTargetPicker.add.newBrowserDescription);
    expect(onFresh).not.toHaveBeenCalled();
    fireEvent.click(fresh);
    expect(onFresh).toHaveBeenCalledOnce();
    expect(onFresh).toHaveBeenCalledWith("once");
    expect(props.onNewBrowser).not.toHaveBeenCalled();
    expect(props.onSelect).not.toHaveBeenCalled();
  });

  it("keeps the Add or connect options and their descriptions reachable from the footer", () => {
    const props = pickerProps();
    render(<WorkspaceTargetPicker {...props} selected={undefined} />);
    fireEvent.click(screen.getByRole("button", { name: strings.workspaceTargetPicker.title.add }));

    const dialog = screen.getByRole("region", { name: strings.workspaceTargetPicker.title.add });
    const options = within(dialog).getByRole("list", { name: strings.workspaceTargetPicker.add.listLabel });
    const phone = within(options).getByRole("button", { name: strings.workspaceTargetPicker.title.physical, description: strings.workspaceTargetPicker.add.physicalDescription });
    fireEvent.click(phone);
    expect(props.onBrowsePhysical).toHaveBeenCalledOnce();
    fireEvent.click(within(dialog).getByRole("button", { name: strings.workspaceTargetPicker.action.backToTargets }));
    expect(screen.getByRole("region", { name: strings.workspaceTargetPicker.title.targets })).toBeVisible();
  });
});

it("lists Google Chrome as an available target and opens its connection view", () => {
  const props = pickerProps();
  const onBrowseChrome = vi.fn();
  const { rerender } = render(<WorkspaceTargetPicker {...props} onBrowseChrome={onBrowseChrome} />);
  const list = screen.getByRole("list", { name: strings.workspaceTargetPicker.action.targetsLabel });
  const available = within(list).getByRole("heading", { name: new RegExp(strings.workspaceTargetPicker.availableGroup) });
  expect(available).toBeVisible();
  const chrome = within(list).getByRole("button", {
    name: strings.workspaceTargetPicker.chrome,
    description: strings.workspaceTargetPicker.chromeDescription,
  });
  expect(within(list).getByRole("heading", { name: new RegExp(strings.workspaceTargetPicker.availableGroup) }))
    .toHaveTextContent("2");
  fireEvent.click(chrome);
  expect(onBrowseChrome).toHaveBeenCalledOnce();
  rerender(<WorkspaceTargetPicker {...props} onBrowseChrome={onBrowseChrome} focusChrome
    chromeConnection={<p>Chrome connection options</p>} />);
  expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent(strings.workspaceTargetPicker.chrome);
  expect(screen.getByText("Chrome connection options")).toBeVisible();
});

it("keeps Google Chrome available when every discovered target is offline", () => {
  const props = { ...pickerProps(), targets: [
    { id: "handset", name: "Desk phone", kind: "device" as const, availability: "offline" as const, driver: "idle" as const },
  ], onBrowseChrome: vi.fn() };
  render(<WorkspaceTargetPicker {...props} />);
  expect(screen.getByRole("heading", { name: new RegExp(strings.workspaceTargetPicker.availableGroup) })).toBeVisible();
  expect(screen.getByRole("button", { name: strings.workspaceTargetPicker.chrome })).toBeVisible();
});

it("groups emulator sessions by platform and opens the chosen session from settings", () => {
  const props = pickerProps();
  const sessions = ["one", "two", "three", "four"].map(id => ({
    ...props.targets[1]!, id, name: "Android emulator", availability: id === "two" ? "ready" as const : "offline" as const,
  }));
  props.targets = [...sessions, { ...sessions[0]!, platform: "ios", name: "iPhone", id: "ios" }];
  const { rerender } = render(<WorkspaceTargetPicker {...props} />);
  expect(screen.getByRole("button", { name: "iPhone" })).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "Android emulator" }));
  expect(props.onSelect).toHaveBeenCalledWith(sessions[1]);
  fireEvent.click(screen.getByRole("button", { name: strings.workspaceTargetPicker.emulator.listLabel + " · Android emulator" }));
  expect(props.onBrowseEmulators).toHaveBeenCalledWith("android");
  const setup = { profiles: [{ id: "tablet", name: "Tablet" }], loading: false, start: vi.fn(), back: vi.fn(), reload: vi.fn() };
  rerender(<WorkspaceTargetPicker {...props} emulatorSetup={setup} />);
  expect(screen.queryByText("iPhone")).toBeNull();
  expect(screen.getByText("Tablet")).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "Android emulator · four" }));
  expect(props.onSelect).toHaveBeenLastCalledWith(sessions[3]);
});

it("identifies the Chrome machine to choose without automatically connecting", () => {
  const connect = vi.fn();
  const setup = { back: vi.fn(), connect, chromeMachine: "Office Chrome" };
  const { rerender } = render(<WorkspaceTargetPicker {...pickerProps()} machineSetup={setup} />);
  expect(screen.getByText(strings.workspaceTargetPicker.machines.chromeGuide)).toBeVisible();
  expect(screen.getByText("Office Chrome")).toBeVisible();
  expect(connect).not.toHaveBeenCalled();
  rerender(<WorkspaceTargetPicker {...pickerProps()} machineSetup={{back: setup.back, connect}} />);
  expect(screen.queryByText(strings.workspaceTargetPicker.machines.chromeGuide)).not.toBeInTheDocument();
});
