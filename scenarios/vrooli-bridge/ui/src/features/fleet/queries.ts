import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { nodesClient, type Node } from "../../api/nodes";
import { machinesClient, type GetMachineResponse, type Machine, type MachineTrust } from "../../api/machines";
import { queueClient, type NodeQueue } from "../../api/queue";
import { pairingClient, type IssuePairingCodeResponse, type PairingRequest, type PermissionPreset } from "../../api/pairing";
import {
  onboardClient,
  OnboardingState,
  type GetOnboardingResponse,
  type ListOnboardingsResponse,
  type StartOnboardingInput,
} from "../../api/onboard";
import { fetchBridgeJoinCommands, fetchBridgeReadiness, performBridgeFirewallAction, type BridgeFirewallAction, type BridgeFirewallCandidateOrigin, type BridgeJoinCommandsRequest } from "../../api/readiness";
import { cleanupClient } from "../../api/cleanup";

export const BRIDGE_READINESS_QUERY_KEY = ["fleet", "bridge-readiness"] as const;

export function useBridgeReadinessQuery(options?: {
  enabled?: boolean;
  refetchInterval?: number | false;
  refetchOnMount?: boolean | "always";
}) {
  return useQuery({
    queryKey: BRIDGE_READINESS_QUERY_KEY,
    queryFn: fetchBridgeReadiness,
    staleTime: 15_000,
    enabled: options?.enabled ?? true,
    ...(options?.refetchInterval !== undefined ? { refetchInterval: options.refetchInterval } : {}),
    ...(options?.refetchOnMount !== undefined ? { refetchOnMount: options.refetchOnMount } : {}),
  });
}

export const BRIDGE_JOIN_COMMANDS_QUERY_KEY = (input: BridgeJoinCommandsRequest) =>
  [
    "fleet",
    "bridge-join-commands",
    (input.endpoint ?? "").trim(),
    (input.name ?? "").trim(),
    (input.profile ?? "").trim(),
    (input.installBase ?? "").trim(),
  ] as const;

/**
 * Canonical copyable join command rendered by the control plane from the
 * shared setup-profile and shell-escaping contract. Disabled until the panel
 * has a control-plane endpoint to target.
 */
export function useBridgeJoinCommandsQuery(input: BridgeJoinCommandsRequest) {
  const endpoint = (input.endpoint ?? "").trim();
  const name = (input.name ?? "").trim();
  const profile = (input.profile ?? "").trim();
  const installBase = (input.installBase ?? "").trim();
  return useQuery({
    queryKey: BRIDGE_JOIN_COMMANDS_QUERY_KEY({ endpoint, name, profile, installBase }),
    queryFn: () => fetchBridgeJoinCommands({ endpoint, name, profile, installBase }),
    enabled: endpoint.length > 0,
    staleTime: 0,
    retry: false,
  });
}

export function useBridgeFirewallActionMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ action, candidateIP, confirm, candidateOrigin }: { action: BridgeFirewallAction; candidateIP: string; confirm?: boolean; candidateOrigin?: BridgeFirewallCandidateOrigin }) =>
      candidateOrigin
        ? performBridgeFirewallAction(action, candidateIP, confirm, candidateOrigin)
        : performBridgeFirewallAction(action, candidateIP, confirm),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: BRIDGE_READINESS_QUERY_KEY }),
  });
}

/** Canonical react-query key for the owner's fleet node list. */
export const NODES_QUERY_KEY = ["fleet", "nodes"] as const;
export const MACHINES_QUERY_KEY = ["fleet", "machines"] as const;
export const MACHINE_DETAIL_QUERY_KEY = (id: string) => ["fleet", "machine", id] as const;
export const MACHINE_TRUST_QUERY_KEY = (id: string) => ["fleet", "machine", id, "trust"] as const;
export const CLEANUP_QUERY_KEY = (id: string) => ["fleet", "cleanup", id] as const;

export function useCleanupQuery(id: string | null) {
  return useQuery({
    queryKey: CLEANUP_QUERY_KEY(id ?? ""),
    enabled: id !== null,
    queryFn: () => cleanupClient.getCleanup({ id: id ?? "" }),
    refetchInterval: (query) => {
      const status = query.state.data?.operation?.status;
      return status === undefined || status >= 6 || status === 8 || status === 9 ? false : 2_000;
    },
  });
}

export function useStartCleanupMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: { machineId: string; nodeId: string; target: string; scope: string }) => cleanupClient.startCleanup(input),
    onSuccess: (response) => {
      if (response.operation) void queryClient.invalidateQueries({ queryKey: CLEANUP_QUERY_KEY(response.operation.id) });
    },
  });
}

export function useConfirmCleanupMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: Parameters<typeof cleanupClient.confirmCleanup>[0]) => cleanupClient.confirmCleanup(input),
    onSuccess: (response) => {
      if (response.operation) void queryClient.invalidateQueries({ queryKey: CLEANUP_QUERY_KEY(response.operation.id) });
    },
  });
}

/** Durable Machine intent records, separate from their current paired Node. */
export function useMachinesQuery() {
  return useQuery({
    queryKey: MACHINES_QUERY_KEY,
    queryFn: async (): Promise<Machine[]> => (await machinesClient.listMachines({})).machines,
  });
}

export function useMachineDetailQuery(id: string | null) {
  return useQuery({
    queryKey: MACHINE_DETAIL_QUERY_KEY(id ?? ""),
    enabled: id !== null,
    queryFn: (): Promise<GetMachineResponse> => machinesClient.getMachine({ id: id ?? "" }),
  });
}

export function useMachineTrustQuery(id: string | null) {
  return useQuery({
    queryKey: MACHINE_TRUST_QUERY_KEY(id ?? ""),
    enabled: id !== null,
    queryFn: async (): Promise<MachineTrust | undefined> => (await machinesClient.getMachineTrust({ machineId: id ?? "" })).trust,
  });
}

function invalidateMachines(queryClient: ReturnType<typeof useQueryClient>) {
  return void queryClient.invalidateQueries({ queryKey: MACHINES_QUERY_KEY });
}

function invalidateMachineDetail(queryClient: ReturnType<typeof useQueryClient>, machineID: string) {
  void queryClient.invalidateQueries({ queryKey: MACHINE_DETAIL_QUERY_KEY(machineID) });
  void queryClient.invalidateQueries({ queryKey: MACHINE_TRUST_QUERY_KEY(machineID) });
}

export function useApplyMachinePolicyMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ machine, profileID, reason, confirmRemoval }: { machine: Machine; profileID: string; reason: string; confirmRemoval: boolean }) => machinesClient.applyMachinePolicy({ machineId: machine.id, version: machine.version, profileId: profileID, profileVersion: "", overrides: {}, reason, confirmRemoval }),
    onSuccess: (_response, { machine }) => { invalidateMachines(queryClient); invalidateMachineDetail(queryClient, machine.id); },
  });
}

export function useReviewMachineHostKeyMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ machineID, fingerprint }: { machineID: string; fingerprint: string }) => machinesClient.reviewMachineHostKey({ machineId: machineID, replacementHostKeyFingerprint: fingerprint }),
    onSuccess: (_response, { machineID }) => invalidateMachineDetail(queryClient, machineID),
  });
}

export function useArchiveMachineMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (machine: Machine) => machinesClient.archiveMachine({ id: machine.id, version: machine.version }),
    onSuccess: () => invalidateMachines(queryClient),
  });
}

export function useRemoveMachineMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (machine: Machine) => machinesClient.removeMachine({ id: machine.id, version: machine.version }),
    onSuccess: () => invalidateMachines(queryClient),
  });
}

export function useRevokeMachineNodeMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (expectedEnrollment: { machineId: string; nodeId: string; enrollmentGeneration: bigint }) =>
      machinesClient.revokeMachineNode({ expectedEnrollment }),
    onSuccess: () => {
      invalidateMachines(queryClient);
      return void queryClient.invalidateQueries({ queryKey: NODES_QUERY_KEY });
    },
  });
}

export function useRequestMachineCleanupMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (machineId: string) => machinesClient.requestMachineSSHCleanup({ machineId }),
    onSuccess: () => invalidateMachines(queryClient),
  });
}

/** Canonical react-query key for the fleet-wide live queue overlay. */
export const QUEUE_QUERY_KEY = ["fleet", "queue"] as const;

/**
 * List the owner's fleet nodes, with the live presence overlay the server
 * stamps at read time. Owner-gated; the management surface renders an error
 * (handled by the panel) when the owner token is absent.
 */
export function useNodesQuery() {
  return useQuery({
    queryKey: NODES_QUERY_KEY,
    queryFn: async (): Promise<Node[]> => {
      const resp = await nodesClient.listNodes({});
      return resp.nodes;
    },
  });
}

/**
 * The live per-node scheduler overlay (running/queued counts + entries). Polled
 * on a short interval so the dashboard reflects dispatch without a manual
 * refresh. Returns a `nodeId -> NodeQueue` map for O(1) lookup from each row.
 * A queue error must NOT blank the fleet (presence is the primary signal), so
 * the panel treats this as best-effort: it reads `data` and ignores `error`.
 */
export function useFleetQueueQuery() {
  return useQuery({
    queryKey: QUEUE_QUERY_KEY,
    queryFn: async (): Promise<Map<string, NodeQueue>> => {
      const resp = await queueClient.listQueue({});
      return new Map(resp.nodes.map((n) => [n.nodeId, n]));
    },
    refetchInterval: 5_000,
  });
}

/**
 * Revoke a node — severs it atomically server-side (registry RevokeNode;
 * Phase 2 also destroys credentials + kills its channel). Refreshes the list
 * on success so the row flips to REVOKED immediately.
 */
export function useRevokeNodeMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => nodesClient.revokeNode({ id }),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: NODES_QUERY_KEY }),
  });
}

/** Permanently remove a revoked registry node from the fleet list. */
export function useRemoveNodeMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => nodesClient.removeNode({ id }),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: NODES_QUERY_KEY }),
  });
}

/** Update the owner-editable node metadata without changing its trust state. */
export function useUpdateNodeMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (node: Node) => nodesClient.updateNode({
      id: node.id,
      name: node.name,
      endpoint: node.endpoint,
      capabilities: node.capabilities,
      scopes: node.scopes,
      revision: node.revision,
    }),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: NODES_QUERY_KEY }),
  });
}

/**
 * Mint a single-use pairing code (owner-gated PairingService.IssuePairingCode).
 * The plaintext code + control-plane public key are returned ONCE; the caller
 * surfaces them for out-of-band delivery to the node's bootstrap installer.
 * Refreshes the node list on success so the freshly paired node appears once
 * it dials in.
 */
export function useIssuePairingCodeMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (name: string): Promise<IssuePairingCodeResponse> =>
      pairingClient.issuePairingCode({ name }),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: NODES_QUERY_KEY }),
  });
}

export const PAIRING_REQUESTS_QUERY_KEY = ["fleet", "pairing-requests"] as const;

export function usePairingRequestsQuery() {
  return useQuery({
    queryKey: PAIRING_REQUESTS_QUERY_KEY,
    queryFn: async (): Promise<{ requests: PairingRequest[]; presets: PermissionPreset[] }> => {
      const response = await pairingClient.listPairingRequests({ includeDecided: false });
      const requests = response.requests.map((request) => ({
        id: request.id,
        name: request.name,
        os: request.os,
        arch: request.arch,
        endpoint: request.endpoint,
        looksLikeNodeId: request.looksLikeNodeId || "",
        looksLikeNodeName: request.looksLikeNodeName || "",
        confirmationWords: "confirmationWords" in request && Array.isArray(request.confirmationWords)
          ? request.confirmationWords.filter((word): word is string => typeof word === "string")
          : [],
      }));
      const presets = "presets" in response && Array.isArray(response.presets)
        ? response.presets.map((preset) => ({
            name: typeof preset.name === "string" ? preset.name : "",
            description: typeof preset.description === "string" ? preset.description : "",
            scopes: Array.isArray(preset.scopes) ? preset.scopes.filter((scope: unknown): scope is string => typeof scope === "string") : [],
            withholds: Array.isArray(preset.withholds) ? preset.withholds.filter((scope: unknown): scope is string => typeof scope === "string") : [],
          }))
        : [];
      return { requests, presets };
    },
    refetchInterval: 5_000,
  });
}

export function useApprovePairingMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: { requestId: string; approve: boolean; scopes?: string[]; confirmationWords?: string[]; sameComputerAsNodeId?: string }) => {
      const request = {
        requestId: input.requestId,
        approve: input.approve,
        scopes: input.scopes ?? [],
        confirmationWords: input.confirmationWords ?? [],
        sameComputerAsNodeId: input.sameComputerAsNodeId ?? "",
      };
      return pairingClient.approvePairing(request);
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: PAIRING_REQUESTS_QUERY_KEY });
      void queryClient.invalidateQueries({ queryKey: NODES_QUERY_KEY });
      void queryClient.invalidateQueries({ queryKey: BRIDGE_READINESS_QUERY_KEY });
    },
  });
}

/**
 * Start a one-shot onboarding op (owner-gated OnboardService.StartOnboarding).
 * The SSH password rides along in the request `input` and is never persisted by
 * this hook — the caller holds it in component state only for the duration of
 * the submit and clears it after. Returns the durable op id the form then polls
 * via `useOnboardingQuery` for live step states. Refreshes the node list on
 * success so the freshly onboarded node appears once it dials in.
 */
export function useStartOnboardingMutation() {
	const queryClient = useQueryClient();
	return useMutation({
		mutationFn: async (input: StartOnboardingInput) => {
			// Retry reuses its durable Machine. First enrollment creates intent
			// before the SSH password leaves the browser.
			if (input.machineId) return onboardClient.startOnboarding(input);
			const created = await machinesClient.createMachine({ locators: [{ kind: "hostname", value: input.host, ordinal: 0 }] });
			if (!created.machine) throw new Error("Machine creation returned no Machine identity");
			return onboardClient.startOnboarding({ ...input, machineId: created.machine.id });
		},
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: NODES_QUERY_KEY }),
  });
}

/** react-query key for a single onboarding op's live progress. */
export const ONBOARDING_QUERY_KEY = (opId: string) => ["fleet", "onboarding", opId] as const;
export const FAILED_ONBOARDINGS_QUERY_KEY = ["fleet", "onboardings", "failed"] as const;

/**
 * Failed onboarding attempts are durable operational targets, not fleet nodes:
 * the agent has not paired yet, but the host identity and diagnostics remain
 * available after a reload so an operator can correct the host and retry.
 */
export function useFailedOnboardingsQuery() {
  return useQuery({
    queryKey: FAILED_ONBOARDINGS_QUERY_KEY,
    queryFn: async (): Promise<ListOnboardingsResponse> => onboardClient.listOnboardings({ limit: 50 }),
    select: (response) => response.ops.filter((op) => op.state === OnboardingState.FAILED),
  });
}

/** Permanently remove a failed attempt's local operation history. */
export function useRemoveFailedOnboardingMutation() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => onboardClient.removeFailedOnboarding({ id }),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: FAILED_ONBOARDINGS_QUERY_KEY }),
  });
}

const TERMINAL_ONBOARDING_STATES: ReadonlySet<OnboardingState> = new Set([
  OnboardingState.SUCCEEDED,
  OnboardingState.FAILED,
  OnboardingState.CANCELLED,
]);

/** True once an op has reached a terminal state (no more progress will arrive). */
export function isTerminalOnboarding(state: OnboardingState): boolean {
  return TERMINAL_ONBOARDING_STATES.has(state);
}

/**
 * Follow one onboarding op's live step states by re-reading GetOnboarding (op +
 * full persisted event history). Enabled only while an op id is present; polls
 * on a short interval until the op is terminal, then stops (refetchInterval
 * returns false). This is the fleet feature's live-update idiom — the durable
 * server record is the source of truth, so a page reload simply re-attaches.
 */
export function useOnboardingQuery(opId: string | null) {
  return useQuery({
    queryKey: ONBOARDING_QUERY_KEY(opId ?? ""),
    enabled: opId !== null,
    queryFn: async (): Promise<GetOnboardingResponse> => onboardClient.getOnboarding({ id: opId ?? "" }),
    refetchInterval: (query) => {
      const op = query.state.data?.op;
      if (op && isTerminalOnboarding(op.state)) return false;
      return 2_000;
    },
  });
}

export type { Node, NodeQueue };
