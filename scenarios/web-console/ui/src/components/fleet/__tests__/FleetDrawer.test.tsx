import { renderWithProviders as render } from "../../../test-utils";
import { fireEvent, screen, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { setLocale } from "../../../i18n";
import type { JoinRequest, Machine } from "../../../api/machines";
import type { SessionInfo } from "../../../api/sessions";
import { useSessionActivityStore } from "../../../stores/useSessionActivityStore";
import { useWorkspaceStore } from "../../../stores/useWorkspaceStore";

const fleetMock = vi.hoisted(() => ({
  data: { machines: [] as Machine[], joinRequests: [] as JoinRequest[], presets: [], controlPlane: { reachable: false, endpoint: "", consoleUrl: "" } },
  isLoading: false,
  isFetching: false,
  refetch: vi.fn(),
}));

vi.mock("../../../hooks/useFleet", () => ({
  useFleet: () => fleetMock,
  useFleetMutations: () => ({ issueCode: { mutate: vi.fn(), isPending: false }, decide: { mutate: vi.fn(), isPending: false }, setGrant: { mutate: vi.fn(), isPending: false } }),
}));
vi.mock("../../../hooks/useDevices", () => ({
  useDevices: () => ({ data: [], isLoading: false }),
  useDeviceMutations: () => ({ disconnect: { mutate: vi.fn() }, giveControl: { mutate: vi.fn() }, rename: { mutate: vi.fn() } }),
}));
vi.mock("../../../features/desktop/DesktopMachineTab", () => ({
  DesktopMachineTab: ({ nodeId }: { nodeId?: string }) => <div data-testid="desktop-owner" data-node={nodeId} />,
}));
vi.mock("../../../api/machines", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../../../api/machines")>()),
  getConfiguration: vi.fn().mockResolvedValue({ targetId: "", questions: [], readiness: null, detail: null }),
}));

import FleetDrawer from "../FleetDrawer";

describe("FleetDrawer", () => {
  beforeEach(async () => {
    await setLocale("en");
    fleetMock.data = { machines: [], joinRequests: [], presets: [], controlPlane: { reachable: false, endpoint: "", consoleUrl: "" } };
    useSessionActivityStore.setState({ activities: {} });
    useWorkspaceStore.setState({ panes: [] });
  });

  it("rolls live attention up under the matching machine in Fleet", () => {
    const machine: Machine = {
      target: { id: "bridge-node:studio", node_id: "studio", kind: "bridge-node", label: "Studio PC", available: true },
      grant: { summary: "Read terminal", effects: ["read"], appCount: 1, coversAllApps: false, scopes: [], preset: "read" },
      heartbeatAgeSeconds: 2, manageable: true, drift: [],
    };
    fleetMock.data = { ...fleetMock.data, machines: [machine] };
    useSessionActivityStore.setState({ activities: {
      waiting: { state: "waiting", source: "hook", confidence: 0.9, since: "2026-12-08T12:00:00Z", harness: "test" },
      other: { state: "working", source: "hook", confidence: 0.9, since: "2026-12-08T12:00:00Z", harness: "test" },
    } });
    useWorkspaceStore.setState({ panes: [{
      sessionId: "waiting", name: "Waiting", headerColor: "", themeId: "", fontSize: 14,
      groupId: null, supportsMessagesView: true, manuallyUnread: true,
    }] });
    const session = (id: string, targetId: string): SessionInfo => ({
      id, shell: "bash", created_at: "", cols: 80, rows: 24, backend: "standard",
      survives_restart: false, policy: { mode: "never" }, origin: "ui", owner: "",
      display_label: "", target: { id: targetId, kind: "bridge-node", label: targetId, available: true },
    });
    const sessions = [session("waiting", "bridge-node:studio"), session("other", "bridge-node:elsewhere")];

    render(<FleetDrawer open onClose={vi.fn()} initialDesktopMachineId="bridge-node:studio" sessions={sessions} />);
    fireEvent.click(screen.getByRole("tab", { name: "Activity" }));

    expect(screen.getByTestId("machine-session-attention")).toHaveTextContent("Agent sessions on this machine");
    expect(screen.getByTestId("session-attention-rollup")).toHaveTextContent("!1");
    expect(screen.getByTestId("session-attention-rollup")).not.toHaveTextContent("↻1");
  });

  it("renders machine and screen populations on separate labelled rails", () => {
    render(<FleetDrawer open onClose={vi.fn()} />);
    expect(screen.getByTestId("fleet-rail-machines")).toBeInTheDocument();
    expect(screen.getByTestId("fleet-rail-screens")).toBeInTheDocument();
    expect(screen.getByText("Machines")).toBeInTheDocument();
    // "Screens", not "Devices": this shelf lists browsers attached to this
    // console, and the device-control scenario has a different claim on the
    // word for the physical things it drives.
    expect(screen.getByText("Screens")).toBeInTheDocument();
  });

  it("leads with the machines shelf, because starting a session is the errand", () => {
    render(<FleetDrawer open onClose={vi.fn()} />);
    const machines = screen.getByTestId("fleet-rail-machines");
    const screens = screen.getByTestId("fleet-rail-screens");
    // Ordering shelves by errand frequency is what puts a primary action on
    // the shelf the drawer opens on.
    expect(machines.compareDocumentPosition(screens) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it("places pending join requests before linked machines in the machines rail", () => {
    fleetMock.data = {
      ...fleetMock.data,
      joinRequests: [{ id: "request-1", name: "Remote", os: "linux", arch: "x64", endpoint: "", confirmationWords: ["river", "cedar"], keyFingerprint: "fp", requestedAgeSeconds: 20 }],
    };
    render(<FleetDrawer open onClose={vi.fn()} />);
    const rail = screen.getByTestId("fleet-rail-machines");
    expect(rail.querySelector("[data-testid='machines-join-request-request-1']")).toBeInTheDocument();
    fleetMock.data.joinRequests = [];
  });

  it("forwards a machine card's start-session action", () => {
    const machine: Machine = {
      target: { id: "machine-2", kind: "bridge-node", label: "Build host", available: true },
      grant: { summary: "Read terminal", effects: ["read"], appCount: 1, coversAllApps: false, scopes: [], preset: "read" },
      heartbeatAgeSeconds: 2,
      manageable: true,
      drift: [],
    };
    fleetMock.data = { ...fleetMock.data, machines: [machine] };
    const onStartSession = vi.fn();

    render(<FleetDrawer open onClose={vi.fn()} onStartSession={onStartSession} />);
    fireEvent.click(screen.getByTestId("machines-start-session-machine-2"));

    expect(onStartSession).toHaveBeenCalledWith(machine);
    fleetMock.data = { ...fleetMock.data, machines: [] };
  });

  it("lands on Desktop for the requested machine and uses the usual Devices back action", () => {
    const existing = fleetMock.data;
    fleetMock.data = { ...existing, machines: [{
      target: { id: "bridge-node:studio", node_id: "studio", kind: "bridge-node", label: "Studio PC", available: true },
      grant: { summary: "Read terminal", effects: ["read"], appCount: 1, coversAllApps: false, scopes: [], preset: "read" },
      heartbeatAgeSeconds: 2,
      manageable: true,
    }] };
    try {
      render(<FleetDrawer open onClose={vi.fn()} initialDesktopMachineId="bridge-node:studio" />);
      const detail = screen.getByRole("region", { name: "Studio PC" });
      expect(within(detail).getByRole("tab", { name: "Desktop" })).toHaveAttribute("aria-selected", "true");
      expect(within(detail).getByTestId("desktop-owner")).toHaveAttribute("data-node", "studio");
      fireEvent.click(within(detail).getByTestId("machine-detail-back"));
      expect(screen.getByTestId("fleet-rail-machines")).toBeInTheDocument();
      expect(detail).not.toBeInTheDocument();
    } finally {
      fleetMock.data = existing;
    }
  });
});
