import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { renderWithProviders } from "../../test-utils";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";

const profiles = [
  { name: "minimal", description: "Low-resource node posture" },
  { name: "production", description: "Managed production host" },
  { name: "development", description: "Full local development host" },
];

const { firewallMutate, readiness } = vi.hoisted(() => ({
  firewallMutate: vi.fn(),
  readiness: { current: { endpoint: "http://swarminator:18767", profiles: [] } as Record<string, unknown> },
}));

function renderedCommands(input: { endpoint?: string; name?: string; profile?: string; installBase?: string }) {
  const base = (input.installBase ?? "https://raw.githubusercontent.com/Vrooli/Vrooli/main/install").replace(/\/$/, "");
  const profile = input.profile || "production";
  const name = (input.name ?? "").trim();
  return {
    data: {
      commands: {
        unix: `curl -fsSL ${base}/bridge-node.sh | VROOLI_INSTALL_SCRIPT_URL='${base}/install.sh' sh -s -- --control-plane-url '${input.endpoint}' --profile '${profile}'${name ? ` --node-name '${name}'` : ""}`,
        windows: `$env:VROOLI_INSTALL_SCRIPT_URL = '${base}/install.ps1'; irm ${base}/bridge-node.ps1 -OutFile "$env:TEMP\\vrooli-bridge-node.ps1"; & "$env:TEMP\\vrooli-bridge-node.ps1" -ControlPlaneUrl '${input.endpoint}' -Profile '${profile}'${name ? ` -NodeName '${name}'` : ""}`,
      },
    },
  };
}

vi.mock("./queries", () => ({
  useBridgeReadinessQuery: () => ({ data: readiness.current }),
  useBridgeJoinCommandsQuery: (input: { endpoint?: string; name?: string; profile?: string; installBase?: string }) => renderedCommands(input),
  useBridgeFirewallActionMutation: () => ({ mutate: firewallMutate, isPending: false }),
}));

import { JoinFromMachinePanel } from "./JoinFromMachinePanel";

const s = selectors.fleet.join;

beforeEach(() => {
  readiness.current = { endpoint: "http://swarminator:18767", profiles };
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe("JoinFromMachinePanel", () => {
  it("renders one copyable Linux command with the readiness endpoint and optional node name", async () => {
    const user = userEvent.setup();
    renderWithProviders(<JoinFromMachinePanel />);

    await waitFor(() => expect(screen.getByTestId(s.controlPlaneUrl)).toHaveValue("http://swarminator:18767"));
    await user.type(screen.getByTestId(s.nodeName), "my laptop");

    const command = screen.getByTestId(s.command).textContent ?? "";
    expect(command).toContain("install/bridge-node.sh");
    expect(command).toContain("--control-plane-url 'http://swarminator:18767'");
    expect(command).toContain("--profile 'production'");
    expect(command).toContain("--node-name 'my laptop'");
    expect(screen.getByTestId(s.copy)).toBeInTheDocument();
  });

  it("forwards the selected setup profile in the copyable command", async () => {
    const user = userEvent.setup();
    renderWithProviders(<JoinFromMachinePanel />);
    await waitFor(() => expect(screen.getByTestId(s.controlPlaneUrl)).toHaveValue("http://swarminator:18767"));
    await user.selectOptions(screen.getByTestId(selectors.fleet.join.profile), "development");
    expect(screen.getByTestId(s.command).textContent).toContain("--profile 'development'");
    await user.selectOptions(screen.getByTestId(s.os), "windows");
    expect(screen.getByTestId(s.command).textContent).toContain("-Profile 'development'");
  });

  it("switches to the native Windows PowerShell command", async () => {
    const user = userEvent.setup();
    renderWithProviders(<JoinFromMachinePanel />);

    await waitFor(() => expect(screen.getByTestId(s.controlPlaneUrl)).toHaveValue("http://swarminator:18767"));
    await user.type(screen.getByTestId(s.nodeName), "win box");
    await user.selectOptions(screen.getByTestId(s.os), "windows");

    const command = screen.getByTestId(s.command).textContent ?? "";
    expect(command).toContain("install/bridge-node.ps1");
    expect(command).toContain("-ControlPlaneUrl 'http://swarminator:18767'");
    expect(command).toContain("-Profile 'production'");
    expect(command).toContain("-NodeName 'win box'");
  });

  it("prefills the joining machine firewall candidate and previews the scoped rule", async () => {
    readiness.current = {
      endpoint: "http://swarminator:18767",
      profiles,
      pending_join: { host: "win-box", endpoint: "192.168.1.50", source_ip: "192.168.1.50", mode: "lan", state: "pending" },
      firewall: { available: true, inspectable: true, active: true, rule_found: false, privileged: true, broker_available: true, broker_status: "verified" },
    };
    const user = userEvent.setup();
    renderWithProviders(<JoinFromMachinePanel />);

    await waitFor(() => expect(screen.getByTestId(selectors.fleet.firewall.ipInput)).toHaveValue("192.168.1.50"));
    await user.click(screen.getByText(strings.fleet.bridgeReadinessPreview));
    expect(firewallMutate).toHaveBeenCalledWith({ action: "preview", candidateIP: "192.168.1.50", confirm: false });
  });

  it("uses the readiness install base so fork commands stay exact", async () => {
    readiness.current = {
      endpoint: "http://swarminator:18767",
      profiles,
      install_base_url: "https://raw.githubusercontent.com/Fork/Vrooli/main/install",
    };
    renderWithProviders(<JoinFromMachinePanel />);
    await waitFor(() => expect(screen.getByTestId(s.controlPlaneUrl)).toHaveValue("http://swarminator:18767"));
    const unixCommand = screen.getByTestId(s.command).textContent ?? "";
    expect(unixCommand).toContain("https://raw.githubusercontent.com/Fork/Vrooli/main/install/bridge-node.sh");
    expect(unixCommand).toContain("VROOLI_INSTALL_SCRIPT_URL='https://raw.githubusercontent.com/Fork/Vrooli/main/install/install.sh'");
    await userEvent.setup().selectOptions(screen.getByTestId(s.os), "windows");
    const windowsCommand = screen.getByTestId(s.command).textContent ?? "";
    expect(windowsCommand).toContain("https://raw.githubusercontent.com/Fork/Vrooli/main/install/bridge-node.ps1");
    expect(windowsCommand).toContain("$env:VROOLI_INSTALL_SCRIPT_URL = 'https://raw.githubusercontent.com/Fork/Vrooli/main/install/install.ps1'");
  });

  it("does not offer a placeholder command before a control-plane URL is known", async () => {
    readiness.current = {};
    renderWithProviders(<JoinFromMachinePanel />);
    expect(await screen.findByTestId(s.endpointRequired)).toBeInTheDocument();
    expect(screen.queryByTestId(s.command)).not.toBeInTheDocument();
    expect(screen.getByTestId(s.copy)).toBeDisabled();
  });
});
