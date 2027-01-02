import { create } from "@bufbuild/protobuf";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  ConnectDecision,
  OnboardingState,
  PreflightOnboardingResponseSchema,
  StartOnboardingResponseSchema,
  WaitOnboardingResponseSchema,
} from "@vrooli/proto-types/vrooli-bridge/v1/onboard/onboard_pb";
import { renderWithProviders } from "../../test-utils";
import { machineClient } from "../../api/machines";
import { MachineSetup } from "./MachineSetup";

const address = { host: "studio.local", port: 22, user: "owner" };
const reviewed = { ...address, machineId: "verified-machine", decision: ConnectDecision.RECONNECT };
function fill() {
  fireEvent.click(screen.getByRole("button", { name: "macOS" }));
  fireEvent.change(screen.getByTestId("machines-onboard-host"), { target: { value: address.host } });
  fireEvent.change(screen.getByTestId("machines-onboard-user"), { target: { value: address.user } });
  fireEvent.click(screen.getByTestId("machines-onboard-start"));
}
function install() {
  fireEvent.click(screen.getByTestId("machines-onboard-start"));
}
describe("setting up a linked desktop", () => {
  afterEach(() => vi.restoreAllMocks());
  it("waits for confirmation, then resumes the same operation after a dropped response", async () => {
    const done = vi.fn();
    const preflight = vi
      .spyOn(machineClient, "preflightOnboarding")
      .mockResolvedValue(create(PreflightOnboardingResponseSchema, reviewed));
    const start = vi
      .spyOn(machineClient, "startOnboarding")
      .mockResolvedValue(create(StartOnboardingResponseSchema, { opId: "op1" }));
    const watch = vi
      .spyOn(machineClient, "waitOnboarding")
      .mockRejectedValueOnce(new Error("offline"))
      .mockResolvedValueOnce(
        create(WaitOnboardingResponseSchema, {
          op: { id: "op1", state: OnboardingState.PAIRED, nodeId: "node1" },
        }),
      );
    renderWithProviders(<MachineSetup onDone={done} consoleUrl="" />);
    fill();
    await screen.findByText("owner@studio.local:22");
    expect(preflight).toHaveBeenCalledWith(address, expect.any(Object));
    expect(start).not.toHaveBeenCalled();
    expect(screen.queryByTestId("machines-onboard-password")).toBeNull();
    install();
    await screen.findByRole("alert");
    expect(start).toHaveBeenCalledWith({
      ...address,
      machineId: "verified-machine",
      desktopCompanion: true,
      desktopLink: true,
      setupPreset: "minimal",
      sshPassword: "",
    });
    expect(done).not.toHaveBeenCalled();
    install();
    await waitFor(() => expect(done).toHaveBeenCalledWith("node1", true));
    expect(start).toHaveBeenCalledOnce();
    expect(watch).toHaveBeenCalledTimes(2);
    for (const [request] of watch.mock.calls) expect(request).toEqual({ id: "op1", timeoutSeconds: 6n });
  });
  it("does not offer a password or an install for a host whose identity changed", async () => {
    vi.spyOn(machineClient, "preflightOnboarding").mockResolvedValue(
      create(PreflightOnboardingResponseSchema, {
        ...reviewed,
        decision: ConnectDecision.HOST_KEY_REVIEW,
      }),
    );
    const start = vi.spyOn(machineClient, "startOnboarding");
    renderWithProviders(<MachineSetup consoleUrl="" />);
    fill();
    await screen.findByRole("alert");
    expect(screen.queryByTestId("machines-onboard-password")).toBeNull();
    expect(start).not.toHaveBeenCalled();
  });
});
