import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../test-utils";
import { Devices, EmergencyControls, FirstUse, PairDevice } from "./Devices";

const api = vi.hoisted(() => ({
  deviceState: vi.fn(),
  deviceAction: vi.fn(),
  emergencyKey: vi.fn(),
  saveEmergencyKey: vi.fn(),
  getAccessSummary: vi.fn(),
  exitEveryoneOut: vi.fn(),
  listAgents: vi.fn(),
  stopAgent: vi.fn(),
  previewVaultImport: vi.fn(),
  commitVaultImport: vi.fn(),
}));
vi.mock("../../lib/passwordManagerApi", () => api);
const click = (text: string) =>
  fireEvent.click(screen.getByRole("button", { name: text }));
const type = (label: string, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
beforeEach(() => {
  api.deviceState.mockResolvedValue({
    devices: [],
    completed: false,
    tested: false,
  });
  api.deviceAction.mockResolvedValue({});
  api.listAgents.mockResolvedValue({ agents: [] });
});
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
  vi.restoreAllMocks();
});

describe("Linked devices", () => {
  it("joins a browser after the other screen approves the number", async () => {
    api.deviceAction
      .mockResolvedValueOnce({
        id: "join",
        code: "000321",
        claim_token: "sample",
      })
      .mockResolvedValueOnce({ status: "pending" })
      .mockResolvedValueOnce({ device_token: "restricted" });
    renderWithProviders(<PairDevice />);
    click("Join this browser");
    await screen.findByText("000321");
    click("Check now");
    await screen.findByText(/Still waiting/);
    expect(api.saveEmergencyKey).not.toHaveBeenCalled();
    click("Check now");
    await screen.findByText(/Joined\./);
    expect(api.saveEmergencyKey).toHaveBeenCalledWith("restricted");
    expect(api.deviceAction).toHaveBeenLastCalledWith("pair/join/claim", {
      claim_token: "sample",
    });
  });
  it("can cancel, retry an expired number and recover with the printed code", async () => {
    api.deviceAction.mockResolvedValue({
      id: "join",
      code: "082345",
      claim_token: "sample",
    });
    renderWithProviders(<PairDevice />);
    click("Join this browser");
    await screen.findByText("082345");
    click("Cancel");
    click("Join this browser");
    await screen.findByText("082345");
    api.deviceAction.mockRejectedValueOnce(new Error("expired"));
    click("Check now");
    await screen.findByText(/has expired/);
    click("Use my printed code");
    type("Printed code", "sample");
    type("New passphrase", "new test phrase");
    type("Repeat passphrase", "another phrase");
    click("Change passphrase");
    await screen.findByText(/don’t match/);
    type("Repeat passphrase", "new test phrase");
    api.deviceAction.mockRejectedValueOnce(new Error("bad code"));
    click("Change passphrase");
    await screen.findByText(/Couldn’t reset/);
    click("Change passphrase");
    await screen.findByText(/Your passphrase changed/);
    expect(api.saveEmergencyKey).toHaveBeenCalledWith("");
  });
  it("approves an extension and shuts out a lost device only after confirmation", async () => {
    api.deviceState.mockResolvedValue({
      devices: [
        { id: "a", label: "My screen", kind: "browser", current: true },
        { id: "b", label: "Phone", kind: "browser" },
      ],
      tested: true,
    });
    renderWithProviders(<Devices />);
    await screen.findByText("This one");
    click("Lost it");
    click("Cancel");
    expect(api.deviceAction).not.toHaveBeenCalled();
    click("Lost it");
    click("Shut it out");
    await screen.findByText("Device shut out.");
    expect(api.deviceAction).toHaveBeenCalledWith("b/revoke", {
      passphrase: "",
    });
    click("Refresh devices");
    click("Agent");
    expect(screen.getByText(/It starts with nothing/)).toBeTruthy();
    click("Extension");
    type("Number on the other screen", "654321");
    type("Call it", "Finch");
    api.deviceAction.mockRejectedValueOnce(new Error("Wrong number."));
    click("Let it join");
    await screen.findByText("Wrong number.");
    type("Number on the other screen", "000293");
    click("Let it join");
    await screen.findByText(/Approved\./);
    expect(api.deviceAction).toHaveBeenLastCalledWith("approve", {
      kind: "extension",
      label: "Finch",
      code: "000293",
      passphrase: "",
    });
    click("Test an existing code");
    click("Cancel");
  });
  it("keeps emergency controls names-free and confirms an exit", async () => {
    api.emergencyKey.mockReturnValue("restricted");
    api.getAccessSummary.mockResolvedValue({
      pending_asks: 4,
      inside_agents: 2,
      open_sessions: 5,
    });
    api.exitEveryoneOut
      .mockRejectedValueOnce(new Error("offline"))
      .mockResolvedValueOnce({});
    renderWithProviders(<EmergencyControls />);
    await screen.findByText("4 waiting · 2 inside");
    click("Send everyone out");
    click("Cancel");
    expect(api.exitEveryoneOut).not.toHaveBeenCalled();
    click("Send everyone out");
    click("Everyone out");
    await screen.findByText(/Couldn’t send everyone out/);
    click("Everyone out");
    await screen.findByText("Everyone is out.");
  });
  it("offers a safe route for an unlinked browser", async () => {
    renderWithProviders(<EmergencyControls />);
    await screen.findByText(/Unlock once/);
    expect(api.getAccessSummary).not.toHaveBeenCalled();
  });
  it("previews an import, reviews workers and tests the printed copy", async () => {
    const open = vi.fn();
    const print = vi.spyOn(window, "print").mockImplementation(() => {});
    api.previewVaultImport.mockResolvedValue({
      item_count: 3,
      duplicate_candidates: ["a"],
    });
    api.commitVaultImport.mockResolvedValue({ created: 2, skipped: 1 });
    api.listAgents.mockResolvedValue({
      agents: [{ id: "worker", name: "Finch" }],
    });
    api.stopAgent.mockResolvedValue({
      id: "worker",
      name: "Finch",
      status: "stopped",
    });
    renderWithProviders(<FirstUse open={open} />);
    await screen.findByText("This is your front door.");
    click("Continue");
    click("Back");
    click("Continue");
    click("More ways to import");
    expect(open).toHaveBeenCalledWith("recovery");
    fireEvent.change(screen.getByLabelText("Choose a backup from this app"), {
      target: { files: [{ text: async () => "invented" }] },
    });
    await screen.findByText(/Nothing added yet/);
    expect(api.commitVaultImport).not.toHaveBeenCalled();
    click("Bring them in · skip doubles");
    await screen.findByText(/2 added/);
    click("Continue");
    await screen.findByText("Finch");
    click("Stop");
    await screen.findByText("Stopped");
    click("Add a device");
    expect(open).toHaveBeenCalledWith("settings");
    click("Continue");
    api.deviceAction.mockResolvedValueOnce({ code: "invented-print-code" });
    click("Make a printed code");
    await screen.findAllByText("invented-print-code");
    click("Print and test it");
    expect(print).toHaveBeenCalledOnce();
    expect(screen.queryByText("invented-print-code")).toBeNull();
    type("Type the code from the paper", "wrong");
    api.deviceAction.mockRejectedValueOnce(new Error("Mismatch"));
    click("Test the code");
    await screen.findByText("Mismatch");
    type("Type the code from the paper", "invented-print-code");
    api.deviceState.mockResolvedValue({ completed: true });
    click("Test the code");
    await waitFor(() =>
      expect(screen.queryByText("Could you get back in?")).toBeNull(),
    );
  });
  it("can defer setup without a printed code", async () => {
    renderWithProviders(<FirstUse open={() => {}} />);
    await screen.findByText("This is your front door.");
    api.deviceState.mockResolvedValue({ completed: true });
    click("Finish later in Settings");
    await waitFor(() =>
      expect(screen.queryByText("This is your front door.")).toBeNull(),
    );
    expect(api.deviceAction).toHaveBeenCalledWith("finish");
  });
});
