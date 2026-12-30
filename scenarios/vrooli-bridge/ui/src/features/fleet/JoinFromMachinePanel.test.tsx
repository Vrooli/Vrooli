import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { renderWithProviders } from "../../test-utils";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import en from "../../i18n/locales/en.json";

const profiles = [
  { name: "minimal", description: "Low-resource node posture" },
  { name: "production", description: "Managed production host" },
  { name: "development", description: "Full local development host" },
];

const { firewallMutate, firewallReset, firewallState, readiness, joinCommandsQuery } = vi.hoisted(() => {
  type FirewallMutationState = {
    data: unknown;
    error: unknown;
    isPending: boolean;
    variables: unknown;
  };
  type ReadinessFixture = Record<string, unknown>;
  const mutationState: FirewallMutationState = {
    data: undefined,
    error: undefined,
    isPending: false,
    variables: undefined,
  };
  const readinessState: { current: ReadinessFixture } = {
    current: { endpoint: "http://swarminator:18767", profiles: [] },
  };
  return {
    firewallMutate: vi.fn(),
    firewallReset: vi.fn(),
    firewallState: { current: mutationState },
    readiness: readinessState,
    joinCommandsQuery: vi.fn(),
  };
});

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
  useBridgeJoinCommandsQuery: (input: { endpoint?: string; name?: string; profile?: string; installBase?: string }) => {
    joinCommandsQuery(input);
    return renderedCommands(input);
  },
  useBridgeFirewallActionMutation: () => ({
    mutate: firewallMutate,
    reset: firewallReset,
    isPending: firewallState.current.isPending,
    data: firewallState.current.data,
    variables: firewallState.current.variables,
    error: firewallState.current.error,
  }),
}));

import { JoinFromMachinePanel } from "./JoinFromMachinePanel";

const s = selectors.fleet.join;

async function openCommandDisclosure(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole("button", { name: strings.fleet.join.commandHeading }));
}

beforeEach(() => {
  readiness.current = { endpoint: "http://swarminator:18767", profiles };
  firewallState.current = { data: undefined, error: undefined, isPending: false, variables: undefined };
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe("JoinFromMachinePanel", () => {
  it("puts Cepheus steps immediately before connection review with the setup command closed", () => {
    renderWithProviders(<JoinFromMachinePanel />);

    const heading = screen.getByText(strings.fleet.join.cepheusHeading);
    const section = heading.closest("section");
    expect(section).not.toBeNull();
    expect(section).toHaveTextContent(strings.fleet.join.cepheusStepController);
    expect(section).toHaveTextContent(strings.fleet.join.cepheusStepJoiner);
    expect(section).toHaveTextContent(strings.fleet.join.cepheusStepApprove);
    expect(section).toHaveTextContent(strings.fleet.join.cepheusRequirements);
    expect(section).not.toHaveTextContent(/curl|PowerShell|irm /i);

    const review = screen.getByTestId(s.review);
    expect((section as HTMLElement).nextElementSibling).toBe(review);
    const disclosure = screen.getByRole("button", { name: strings.fleet.join.commandHeading });
    expect(review.compareDocumentPosition(disclosure) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(disclosure).toHaveAttribute("aria-expanded", "false");

    expect(joinCommandsQuery).not.toHaveBeenCalled();
    expect(screen.queryByTestId(s.command)).not.toBeInTheDocument();
    expect(screen.queryByTestId(s.copy)).not.toBeInTheDocument();
    expect(screen.queryByTestId(s.endpointRequired)).not.toBeInTheDocument();
    expect(screen.queryByTestId(s.controlPlaneUrl)).not.toBeInTheDocument();
    expect(screen.queryByTestId(s.nodeName)).not.toBeInTheDocument();
    expect(screen.queryByTestId(s.profile)).not.toBeInTheDocument();
    expect(screen.queryByTestId(s.os)).not.toBeInTheDocument();

    const copy = [
      en.fleet.join.cepheusStepController,
      en.fleet.join.cepheusStepJoiner,
      en.fleet.join.cepheusStepApprove,
      en.fleet.join.cepheusRequirements,
    ].join(" ");
    for (const phrase of [
      "Add a computer",
      "Review setup",
      "Copy invitation details",
      "Join another computer",
      "Review invitation",
      "Ask to join",
      "all three words match",
      "device inventory only",
      "signed release",
      "Paste only invitation details",
    ]) {
      expect(copy).toContain(phrase);
    }
  });

  it("opens the command only through keyboard disclosure and reopens it after closing", async () => {
    const user = userEvent.setup();
    renderWithProviders(<JoinFromMachinePanel />);

    expect(joinCommandsQuery).not.toHaveBeenCalled();
    const disclosure = screen.getByRole("button", { name: strings.fleet.join.commandHeading });
    disclosure.focus();
    expect(disclosure).toHaveFocus();

    await user.keyboard("{Enter}");
    expect(disclosure).toHaveAttribute("aria-expanded", "true");
    expect(joinCommandsQuery).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId(s.command)).toHaveTextContent("install/bridge-node.sh");
    expect(screen.getByTestId(s.copy)).toBeEnabled();

    await user.keyboard(" ");
    expect(disclosure).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByTestId(s.command)).not.toBeInTheDocument();
    expect(screen.queryByTestId(s.copy)).not.toBeInTheDocument();

    await user.keyboard("{Enter}");
    expect(disclosure).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByTestId(s.command)).toBeInTheDocument();
  });

  it("renders one copyable Linux command with the readiness endpoint and optional node name", async () => {
    const user = userEvent.setup();
    renderWithProviders(<JoinFromMachinePanel />);
    await openCommandDisclosure(user);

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
    await openCommandDisclosure(user);
    await waitFor(() => expect(screen.getByTestId(s.controlPlaneUrl)).toHaveValue("http://swarminator:18767"));
    await user.selectOptions(screen.getByTestId(selectors.fleet.join.profile), "development");
    expect(screen.getByTestId(s.command).textContent).toContain("--profile 'development'");
    await user.selectOptions(screen.getByTestId(s.os), "windows");
    expect(screen.getByTestId(s.command).textContent).toContain("-Profile 'development'");
  });

  it("switches to the native Windows PowerShell command", async () => {
    const user = userEvent.setup();
    renderWithProviders(<JoinFromMachinePanel />);
    await openCommandDisclosure(user);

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
      firewall: { available: true, inspectable: true, active: true, rule_found: false, privileged: true, broker_available: true, broker_status: "verified", candidate_ip: "192.168.1.50" },
    };
    const user = userEvent.setup();
    renderWithProviders(<JoinFromMachinePanel />);

    await waitFor(() => expect(screen.getByTestId(selectors.fleet.firewall.ipInput)).toHaveValue("192.168.1.50"));
    await user.click(screen.getByText(strings.fleet.bridgeReadinessPreview));
    expect(firewallMutate).toHaveBeenCalledWith({ action: "preview", candidateIP: "192.168.1.50", confirm: false, candidateOrigin: "machine" });
  });

  it("uses the readiness install base so fork commands stay exact", async () => {
    readiness.current = {
      endpoint: "http://swarminator:18767",
      profiles,
      install_base_url: "https://raw.githubusercontent.com/Fork/Vrooli/main/install",
    };
    const user = userEvent.setup();
    renderWithProviders(<JoinFromMachinePanel />);
    await openCommandDisclosure(user);
    await waitFor(() => expect(screen.getByTestId(s.controlPlaneUrl)).toHaveValue("http://swarminator:18767"));
    const unixCommand = screen.getByTestId(s.command).textContent ?? "";
    expect(unixCommand).toContain("https://raw.githubusercontent.com/Fork/Vrooli/main/install/bridge-node.sh");
    expect(unixCommand).toContain("VROOLI_INSTALL_SCRIPT_URL='https://raw.githubusercontent.com/Fork/Vrooli/main/install/install.sh'");
    await user.selectOptions(screen.getByTestId(s.os), "windows");
    const windowsCommand = screen.getByTestId(s.command).textContent ?? "";
    expect(windowsCommand).toContain("https://raw.githubusercontent.com/Fork/Vrooli/main/install/bridge-node.ps1");
    expect(windowsCommand).toContain("$env:VROOLI_INSTALL_SCRIPT_URL = 'https://raw.githubusercontent.com/Fork/Vrooli/main/install/install.ps1'");
  });

  it("does not offer a placeholder command before a control-plane URL is known", async () => {
    const user = userEvent.setup();
    readiness.current = {};
    renderWithProviders(<JoinFromMachinePanel />);
    await openCommandDisclosure(user);
    expect(await screen.findByTestId(s.endpointRequired)).toBeInTheDocument();
    expect(screen.queryByTestId(s.command)).not.toBeInTheDocument();
    expect(screen.getByTestId(s.copy)).toBeDisabled();
  });

  it("keeps the first connection quiet and opens recovery without mutating", async () => {
    readiness.current = {
      endpoint: "http://swarminator:18767",
      profiles,
      reachability_mode: "lan",
      firewall: { available: false, inspectable: false, active: false, rule_found: false, privileged: false, broker_available: true },
    };
    const user = userEvent.setup();
    renderWithProviders(<JoinFromMachinePanel />);

    expect(screen.getByTestId(s.reviewTitle)).toHaveTextContent(strings.fleet.join.firstConnectionTitle);
    expect(screen.queryByTestId(selectors.fleet.firewall.ipInput)).not.toBeInTheDocument();
    expect(firewallMutate).not.toHaveBeenCalled();

    await user.click(screen.getByTestId(s.connectionHelpToggle));
    expect(screen.getByTestId(selectors.fleet.firewall.ipInput)).toHaveValue("");
    expect(screen.getByText(strings.fleet.firewall.enterIP)).toBeInTheDocument();
    expect(firewallMutate).not.toHaveBeenCalled();
  });

  it("auto-fills a pending join address and revokes only after owner confirmation", async () => {
    readiness.current = {
      endpoint: "http://swarminator:18767",
      profiles,
      reachability_mode: "lan",
      pending_join: { host: "win-laptop", endpoint: "http://192.168.1.177:18767", source_ip: "192.168.1.177", mode: "lan", state: "pending" },
      firewall: { available: true, inspectable: true, active: true, rule_found: true, privileged: true, broker_available: true, broker_status: "verified", candidate_ip: "192.168.1.177" },
    };
    const user = userEvent.setup();
    renderWithProviders(<JoinFromMachinePanel />);

    await waitFor(() => expect(screen.getByTestId(selectors.fleet.firewall.ipInput)).toHaveValue("192.168.1.177"));
    expect(screen.getByTestId(s.reviewTitle)).toHaveTextContent(strings.fleet.join.pendingJoinTitle);
    expect(screen.getByTestId(selectors.fleet.firewall.observed)).toHaveTextContent(strings.fleet.bridgeReadinessObservedAllowed);
    expect(screen.queryByText(strings.fleet.bridgeReadinessAllow)).not.toBeInTheDocument();
    expect(firewallMutate).not.toHaveBeenCalled();

    await user.click(screen.getByText(strings.fleet.bridgeReadinessRevoke));
    expect(firewallMutate).not.toHaveBeenCalled();
    expect(screen.getByText(strings.fleet.bridgeReadinessRevokeTitle)).toBeInTheDocument();
    expect(screen.getByText(strings.fleet.bridgeReadinessRevokeConfirm)).toBeInTheDocument();
    await user.click(await screen.findByTestId("overlays.alert-dialog.confirm"));
    await waitFor(() => expect(firewallMutate).toHaveBeenCalledWith({ action: "revoke", candidateIP: "192.168.1.177", confirm: true, candidateOrigin: "machine" }));
  });

  it("requires explicit confirmation to allow access and separates admission from pairing", async () => {
    readiness.current = {
      endpoint: "http://swarminator:18767",
      profiles,
      reachability_mode: "lan",
      pending_join: { host: "win-laptop", endpoint: "http://192.168.1.177:18767", source_ip: "192.168.1.177", mode: "lan", state: "pending" },
      firewall: { available: true, inspectable: true, active: true, rule_found: false, privileged: true, broker_available: true, broker_status: "verified", candidate_ip: "192.168.1.177" },
    };
    const user = userEvent.setup();
    renderWithProviders(<JoinFromMachinePanel />);

    await waitFor(() => expect(screen.getByTestId(selectors.fleet.firewall.ipInput)).toHaveValue("192.168.1.177"));
    expect(screen.getByTestId(selectors.fleet.firewall.observed)).toHaveTextContent(strings.fleet.bridgeReadinessObservedBlocked);
    await user.click(screen.getByText(strings.fleet.bridgeReadinessAllow));
    expect(firewallMutate).not.toHaveBeenCalled();
    expect(screen.getByText(strings.fleet.bridgeReadinessAllowTitle)).toBeInTheDocument();
    expect(screen.getByText(strings.fleet.bridgeReadinessAllowConfirm)).toBeInTheDocument();
    expect(screen.getByText(strings.fleet.join.pendingJoinBody)).toBeInTheDocument();
    await user.click(await screen.findByTestId("overlays.alert-dialog.confirm"));
    await waitFor(() => expect(firewallMutate).toHaveBeenCalledWith({ action: "allow", candidateIP: "192.168.1.177", confirm: true, candidateOrigin: "machine" }));
  });

  it("reviews a blocked LAN candidate without assuming a timeout proves the firewall", async () => {
    readiness.current = {
      endpoint: "http://swarminator:18767",
      profiles,
      reachability_mode: "lan",
      status: "candidate_blocked",
      last_candidate: { host: "laptop", endpoint: "http://192.168.1.50:18767", source_ip: "192.168.1.50", mode: "lan", state: "failed", category: "control_plane_unreachable" },
      firewall: { available: true, inspectable: true, active: true, rule_found: false, privileged: true, broker_available: true, broker_status: "verified", candidate_ip: "192.168.1.50" },
    };
    renderWithProviders(<JoinFromMachinePanel />);

    await waitFor(() => expect(screen.getByTestId(selectors.fleet.firewall.ipInput)).toHaveValue("192.168.1.50"));
    expect(screen.getByTestId(s.reviewTitle)).toHaveTextContent(strings.fleet.join.blockedTitle);
    expect(screen.getByText(strings.fleet.join.blockedBody)).toBeInTheDocument();
    expect(screen.getByText(strings.fleet.join.retryJoinNote)).toBeInTheDocument();
    expect(screen.getByTestId(selectors.fleet.firewall.observed)).toHaveTextContent(strings.fleet.bridgeReadinessObservedBlocked);
    expect(firewallMutate).not.toHaveBeenCalled();
  });

  it("drops stale candidate evidence when readiness changes", async () => {
    const firewall = { available: true, inspectable: true, active: true, rule_found: false, privileged: true, broker_available: true, broker_status: "verified", candidate_ip: "192.168.1.50" };
    readiness.current = {
      endpoint: "http://swarminator:18767",
      profiles,
      reachability_mode: "lan",
      pending_join: { host: "win-laptop", endpoint: "http://192.168.1.50:18767", source_ip: "192.168.1.50", mode: "lan", state: "pending" },
      firewall,
    };
    const rendered = renderWithProviders(<JoinFromMachinePanel />);
    await waitFor(() => expect(screen.getByTestId(selectors.fleet.firewall.ipInput)).toHaveValue("192.168.1.50"));

    readiness.current = {
      endpoint: "http://swarminator:18767",
      profiles,
      reachability_mode: "lan",
      pending_join: { host: "win-laptop", endpoint: "http://192.168.1.51:18767", source_ip: "192.168.1.51", mode: "lan", state: "pending" },
      firewall,
    };
    rendered.rerender(<JoinFromMachinePanel />);
    await waitFor(() => expect(screen.getByTestId(selectors.fleet.firewall.ipInput)).toHaveValue("192.168.1.51"));
    expect(firewallReset).toHaveBeenCalled();

    readiness.current = { endpoint: "http://swarminator:18767", profiles, reachability_mode: "lan", firewall };
    rendered.rerender(<JoinFromMachinePanel />);
    await waitFor(() => expect(screen.getByTestId(s.reviewTitle)).toHaveTextContent(strings.fleet.join.firstConnectionTitle));
    expect(screen.queryByTestId(selectors.fleet.firewall.ipInput)).not.toBeInTheDocument();
    expect(screen.queryByTestId(selectors.fleet.firewall.actions)).not.toBeInTheDocument();
  });

  it("does not suggest a local firewall rule for a tunnel connection", async () => {
    readiness.current = {
      endpoint: "https://bridge.example.test",
      profiles,
      reachability_mode: "tunnel",
      pending_join: { host: "win-laptop", endpoint: "https://bridge.example.test", source_ip: "192.168.1.177", mode: "tunnel", state: "pending" },
      firewall: { available: true, inspectable: true, active: true, rule_found: false, privileged: true, broker_available: true, broker_status: "verified" },
    };
    renderWithProviders(<JoinFromMachinePanel />);

    expect(await screen.findByText(strings.fleet.join.tunnelPathNote)).toBeInTheDocument();
    expect(screen.queryByTestId(selectors.fleet.firewall.ipInput)).not.toBeInTheDocument();
    expect(screen.queryByTestId(selectors.fleet.firewall.actions)).not.toBeInTheDocument();
    expect(firewallMutate).not.toHaveBeenCalled();
  });

  it("explains an inactive or unavailable firewall without offering a mutation", async () => {
    readiness.current = {
      endpoint: "http://swarminator:18767",
      profiles,
      reachability_mode: "lan",
      pending_join: { host: "win-laptop", endpoint: "http://192.168.1.177:18767", source_ip: "192.168.1.177", mode: "lan", state: "pending" },
      firewall: { available: true, inspectable: true, active: false, rule_found: false, privileged: true, broker_available: true, broker_status: "verified", candidate_ip: "192.168.1.177" },
    };
    const rendered = renderWithProviders(<JoinFromMachinePanel />);
    expect(await screen.findByText(strings.fleet.bridgeReadinessInactive)).toBeInTheDocument();
    expect(screen.queryByTestId(selectors.fleet.firewall.actions)).not.toBeInTheDocument();
    expect(screen.queryByTestId(selectors.fleet.firewall.ipInput)).not.toBeInTheDocument();

    readiness.current = {
      endpoint: "http://swarminator:18767",
      profiles,
      reachability_mode: "lan",
      pending_join: { host: "win-laptop", endpoint: "http://192.168.1.177:18767", source_ip: "192.168.1.177", mode: "lan", state: "pending" },
      firewall: { available: false, inspectable: true, active: false, rule_found: false, privileged: true, broker_available: true, broker_status: "unavailable", candidate_ip: "192.168.1.177" },
    };
    rendered.rerender(<JoinFromMachinePanel />);
    expect(await screen.findByText(strings.fleet.bridgeReadinessNoFirewall)).toBeInTheDocument();
    expect(screen.queryByTestId(selectors.fleet.firewall.actions)).not.toBeInTheDocument();
    expect(firewallMutate).not.toHaveBeenCalled();
  });
  it("keeps a typed address separate from another address's observed rule and checks the exact address", async () => {
    readiness.current = {
      endpoint: "http://swarminator:18767",
      profiles,
      reachability_mode: "lan",
      pending_join: { host: "win-laptop", endpoint: "http://192.168.1.50:18767", source_ip: "192.168.1.50", mode: "lan", state: "pending" },
      firewall: { available: true, inspectable: true, active: true, rule_found: true, privileged: true, broker_available: true, broker_status: "verified", candidate_ip: "192.168.1.50" },
    };
    const user = userEvent.setup();
    renderWithProviders(<JoinFromMachinePanel />);

    await waitFor(() => expect(screen.getByTestId(selectors.fleet.firewall.ipInput)).toHaveValue("192.168.1.50"));
    expect(screen.getByTestId(selectors.fleet.firewall.observed)).toHaveTextContent(strings.fleet.bridgeReadinessObservedAllowed);

    const input = screen.getByTestId(selectors.fleet.firewall.ipInput);
    await user.clear(input);
    await user.type(input, "192.168.1.77");

    expect(input).toHaveValue("192.168.1.77");
    expect(screen.getByTestId(selectors.fleet.firewall.observed)).toHaveTextContent(strings.fleet.bridgeReadinessNotChecked);
    expect(screen.queryByText(strings.fleet.bridgeReadinessAllow)).not.toBeInTheDocument();
    expect(screen.queryByText(strings.fleet.bridgeReadinessRevoke)).not.toBeInTheDocument();
    expect(screen.queryByText(strings.fleet.bridgeReadinessPreview)).not.toBeInTheDocument();
    expect(firewallMutate).not.toHaveBeenCalled();

    await user.click(screen.getByText(strings.fleet.bridgeReadinessVerify));
    expect(firewallMutate).toHaveBeenCalledWith({ action: "verify", candidateIP: "192.168.1.77", confirm: false, candidateOrigin: "machine" });
  });

  it("does not attribute a mixed historic rule or an old mutation result to the pending join candidate", async () => {
    readiness.current = {
      endpoint: "http://swarminator:18767",
      profiles,
      reachability_mode: "lan",
      pending_join: { host: "win-laptop", endpoint: "http://192.168.1.51:18767", source_ip: "192.168.1.51", mode: "lan", state: "pending" },
      firewall: { available: true, inspectable: true, active: true, rule_found: true, privileged: true, broker_available: true, broker_status: "verified", candidate_ip: "192.168.1.50" },
    };
    firewallState.current = {
      data: { status: "changed", changed: true, evidence: { available: true, active: true, rule_found: true, managed: true } },
      variables: { action: "allow", candidateIP: "192.168.1.50", confirm: true, candidateOrigin: "machine" },
      isPending: false,
      error: undefined,
    };
    const user = userEvent.setup();
    renderWithProviders(<JoinFromMachinePanel />);

    await waitFor(() => expect(screen.getByTestId(selectors.fleet.firewall.ipInput)).toHaveValue("192.168.1.51"));
    expect(screen.getByTestId(selectors.fleet.firewall.observed)).toHaveTextContent(strings.fleet.bridgeReadinessNotChecked);
    expect(screen.queryByText(strings.fleet.bridgeReadinessAllow)).not.toBeInTheDocument();
    expect(screen.queryByText(strings.fleet.bridgeReadinessRevoke)).not.toBeInTheDocument();
    expect(screen.queryByText(strings.fleet.bridgeReadinessPreview)).not.toBeInTheDocument();
    expect(firewallMutate).not.toHaveBeenCalled();

    await user.click(screen.getByText(strings.fleet.bridgeReadinessVerify));
    expect(firewallMutate).toHaveBeenCalledWith({ action: "verify", candidateIP: "192.168.1.51", confirm: false, candidateOrigin: "machine" });
  });

  it("treats missing or unscoped evidence as unchecked and offers only Check first", async () => {
    readiness.current = {
      endpoint: "http://swarminator:18767",
      profiles,
      reachability_mode: "lan",
      pending_join: { host: "win-laptop", endpoint: "http://192.168.1.52:18767", source_ip: "192.168.1.52", mode: "lan", state: "pending" },
      firewall: { available: true, inspectable: true, active: true, rule_found: true, privileged: true, broker_available: true, broker_status: "verified" },
    };
    firewallState.current = {
      data: { status: "changed", changed: true, evidence: { available: true, active: true, rule_found: true, managed: true } },
      variables: { action: "verify", candidateIP: "192.168.1.52", confirm: false, candidateOrigin: "machine" },
      isPending: false,
      error: undefined,
    };
    renderWithProviders(<JoinFromMachinePanel />);

    await waitFor(() => expect(screen.getByTestId(selectors.fleet.firewall.ipInput)).toHaveValue("192.168.1.52"));
    expect(screen.getByTestId(selectors.fleet.firewall.observed)).toHaveTextContent(strings.fleet.bridgeReadinessNotChecked);
    expect(screen.queryByText(strings.fleet.bridgeReadinessAllow)).not.toBeInTheDocument();
    expect(screen.queryByText(strings.fleet.bridgeReadinessRevoke)).not.toBeInTheDocument();
    expect(screen.getByText(strings.fleet.bridgeReadinessVerify)).toBeInTheDocument();
  });

  it("verifies on Check, then requires owner confirmation for that exact address without auto-allowing", async () => {
    readiness.current = {
      endpoint: "http://swarminator:18767",
      profiles,
      reachability_mode: "lan",
      pending_join: { host: "win-laptop", endpoint: "http://192.168.1.53:18767", source_ip: "192.168.1.53", mode: "lan", state: "pending" },
      firewall: { available: true, inspectable: true, active: true, rule_found: false, privileged: true, broker_available: true, broker_status: "verified", candidate_ip: "192.168.1.50" },
    };
    const user = userEvent.setup();
    const rendered = renderWithProviders(<JoinFromMachinePanel />);

    await waitFor(() => expect(screen.getByTestId(selectors.fleet.firewall.ipInput)).toHaveValue("192.168.1.53"));
    await user.click(screen.getByText(strings.fleet.bridgeReadinessVerify));
    expect(firewallMutate).toHaveBeenCalledTimes(1);
    expect(firewallMutate).toHaveBeenCalledWith({ action: "verify", candidateIP: "192.168.1.53", confirm: false, candidateOrigin: "machine" });

    firewallState.current = {
      data: {
        status: "verified",
        action: "bridge.ufw.verify",
        subject: { candidate_ip: "192.168.1.53" },
        evidence: { available: true, active: true, rule_found: false, managed: true },
      },
      variables: { action: "verify", candidateIP: "192.168.1.53", confirm: false, candidateOrigin: "machine" },
      isPending: false,
      error: undefined,
    };
    rendered.rerender(<JoinFromMachinePanel />);
    await waitFor(() => expect(screen.getByTestId(selectors.fleet.firewall.observed)).toHaveTextContent(strings.fleet.bridgeReadinessObservedBlocked));
    expect(firewallMutate).toHaveBeenCalledTimes(1);

    await user.click(screen.getByText(strings.fleet.bridgeReadinessAllow));
    expect(firewallMutate).toHaveBeenCalledTimes(1);
    expect(screen.getByText(strings.fleet.bridgeReadinessAllowTitle)).toBeInTheDocument();
    expect(screen.getByText(strings.fleet.bridgeReadinessAllowConfirm)).toBeInTheDocument();
    await user.click(await screen.findByTestId("overlays.alert-dialog.confirm"));
    await waitFor(() => expect(firewallMutate).toHaveBeenLastCalledWith({ action: "allow", candidateIP: "192.168.1.53", confirm: true, candidateOrigin: "machine" }));
  });

  it.each(["verify", "allow", "revoke"])("requires a fresh check after losing a %s response even with a cached observation", async (action) => {
    const candidateIP = "192.168.1.54";
    readiness.current = {
      endpoint: "http://studio:18767", profiles, reachability_mode: "lan",
      pending_join: { host: "laptop", endpoint: candidateIP, source_ip: candidateIP, mode: "lan", state: "pending" },
      firewall: {
        available: true, inspectable: true, active: true, rule_found: action === "revoke",
        managed: true, privileged: true, broker_available: true, broker_status: "verified", candidate_ip: candidateIP,
      },
    };
    firewallState.current = {
      data: undefined, variables: { action, candidateIP, confirm: action !== "verify", candidateOrigin: "machine" },
      isPending: false, error: new TypeError("Failed to fetch private diagnostic"),
    };
    renderWithProviders(<JoinFromMachinePanel />);
    const message = action === "verify" ? strings.fleet.bridgeReadinessCheckFailed : strings.fleet.bridgeReadinessActionFailed;
    expect(await screen.findByRole("alert")).toHaveTextContent(message);
    expect(screen.queryByText(/private diagnostic/)).not.toBeInTheDocument();
    expect(screen.queryByText(strings.fleet.bridgeReadinessAllow)).not.toBeInTheDocument();
    expect(screen.queryByText(strings.fleet.bridgeReadinessRevoke)).not.toBeInTheDocument();
    expect(firewallMutate).not.toHaveBeenCalled();
    await userEvent.click(screen.getByText(strings.fleet.bridgeReadinessVerify));
    expect(firewallMutate).toHaveBeenCalledWith({ action: "verify", candidateIP, confirm: false, candidateOrigin: "machine" });
  });

  it("does not offer a revoke action for a verified rule known to be unmanaged", async () => {
    readiness.current = {
      endpoint: "http://swarminator:18767",
      profiles,
      reachability_mode: "lan",
      pending_join: { host: "win-laptop", endpoint: "http://192.168.1.54:18767", source_ip: "192.168.1.54", mode: "lan", state: "pending" },
      firewall: { available: true, inspectable: true, active: true, rule_found: false, privileged: true, broker_available: true, broker_status: "verified", candidate_ip: "192.168.1.50" },
    };
    firewallState.current = {
      data: {
        status: "verified",
        action: "bridge.ufw.verify",
        subject: { candidate_ip: "192.168.1.54" },
        evidence: { available: true, active: true, rule_found: true, managed: false },
      },
      variables: { action: "verify", candidateIP: "192.168.1.54", confirm: false, candidateOrigin: "machine" },
      isPending: false,
      error: undefined,
    };
    renderWithProviders(<JoinFromMachinePanel />);

    await waitFor(() => expect(screen.getByTestId(selectors.fleet.firewall.ipInput)).toHaveValue("192.168.1.54"));
    expect(screen.getByTestId(selectors.fleet.firewall.observed)).toHaveTextContent(strings.fleet.bridgeReadinessObservedAllowed);
    expect(screen.getByText(strings.fleet.bridgeReadinessRevokeUnmanaged)).toBeInTheDocument();
    expect(screen.queryByText(strings.fleet.bridgeReadinessRevoke)).not.toBeInTheDocument();
    expect(screen.queryByText(strings.fleet.bridgeReadinessAllow)).not.toBeInTheDocument();
    expect(firewallMutate).not.toHaveBeenCalled();
  });

  it.each(["8.8.8.8", "169.254.0.8", "::ffff:192.168.1.20", "192.168.001.50", "172.32.1.1", "10.0.0.300", "local.test"])("refuses unsupported machine address %s", async (address) => {
    readiness.current = {
      endpoint: "http://swarminator:18767",
      profiles,
      reachability_mode: "lan",
      pending_join: { host: "win-laptop", endpoint: "http://192.168.1.50:18767", source_ip: "192.168.1.50", mode: "lan", state: "pending" },
      firewall: { available: true, inspectable: true, active: true, rule_found: false, privileged: true, broker_available: true, broker_status: "verified", candidate_ip: "192.168.1.50" },
    };
    const user = userEvent.setup();
    renderWithProviders(<JoinFromMachinePanel />);

    const input = await screen.findByTestId(selectors.fleet.firewall.ipInput);
    await waitFor(() => expect(input).toHaveValue("192.168.1.50"));
    await user.clear(input);
    await user.type(input, address);

    expect(input).toHaveValue(address);
    expect(screen.getByText(strings.fleet.join.machinePublicAddressUnsupported)).toBeInTheDocument();
    expect(screen.queryByText(strings.fleet.bridgeReadinessVerify)).not.toBeInTheDocument();
    expect(screen.queryByText(strings.fleet.bridgeReadinessAllow)).not.toBeInTheDocument();
    expect(screen.queryByText(strings.fleet.bridgeReadinessRevoke)).not.toBeInTheDocument();
    expect(firewallMutate).not.toHaveBeenCalled();
  });

  it("does not report copied when clipboard access is rejected", async () => {
    const user = userEvent.setup();
    const writeText = vi.fn().mockRejectedValue(new Error("clipboard denied"));
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText } });
    renderWithProviders(<JoinFromMachinePanel />);
    await openCommandDisclosure(user);
    await waitFor(() => expect(screen.getByTestId(s.controlPlaneUrl)).toHaveValue("http://swarminator:18767"));

    await user.click(screen.getByTestId(s.copy));
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(screen.getByTestId(s.command).textContent));
    expect(screen.getByTestId(s.copy)).toHaveTextContent(strings.fleet.join.copy);
    expect(screen.getByTestId(s.copy)).not.toHaveTextContent(strings.fleet.join.copied);
  });

  it("resets copied state when the rendered command changes", async () => {
    const user = userEvent.setup();
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText } });
    renderWithProviders(<JoinFromMachinePanel />);
    await openCommandDisclosure(user);
    await waitFor(() => expect(screen.getByTestId(s.controlPlaneUrl)).toHaveValue("http://swarminator:18767"));

    await user.click(screen.getByTestId(s.copy));
    await waitFor(() => expect(screen.getByTestId(s.copy)).toHaveTextContent(strings.fleet.join.copied));

    await user.type(screen.getByTestId(s.nodeName), "renamed");
    await waitFor(() => expect(screen.getByTestId(s.command)).toHaveTextContent("--node-name 'renamed'"));
    expect(screen.getByTestId(s.copy)).toHaveTextContent(strings.fleet.join.copy);
    expect(screen.getByTestId(s.copy)).not.toHaveTextContent(strings.fleet.join.copied);
  });

});
