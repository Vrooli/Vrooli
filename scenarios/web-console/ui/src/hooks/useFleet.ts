import { useQueryClient } from "@tanstack/react-query";
import { useActionQuery, useActionMutation } from "../lib/actionQueries";
import {
  decideJoinRequest,
  forgetMachine,
  issueJoinCode,
  listFleet,
  setMachineGrant,
  type DecideInput,
  type Fleet,
} from "../api/machines";

/** One query key so every mutation refreshes the same fleet snapshot. */
export const FLEET_QUERY_KEY = ["machines", "fleet"] as const;

/**
 * The fleet is a snapshot. Live connection changes invalidate it through the
 * process-wide event stream; the surface never opens a second stream or polls.
 */
export function useFleet(enabled: boolean) {
  return useActionQuery<Fleet>({
    queryKey: FLEET_QUERY_KEY,
    queryFn: listFleet,
    enabled,
    meta: { operation: "machines.fleet.list" },
  });
}

export function useFleetMutations() {
  const queryClient = useQueryClient();
  const invalidate = () => queryClient.invalidateQueries({ queryKey: FLEET_QUERY_KEY });

  return {
    issueCode: useActionMutation({ mutationFn: (label: string) => issueJoinCode(label), meta: { operation: "machines.join_code.issue" } }),
    decide: useActionMutation({ mutationFn: (input: DecideInput) => decideJoinRequest(input), onSuccess: invalidate, meta: { operation: "machines.join_request.decide" } }),
    setGrant: useActionMutation({
      mutationFn: ({ machineId, preset }: { machineId: string; preset: string }) => setMachineGrant(machineId, preset),
      onSuccess: invalidate,
      meta: { operation: "machines.grant.set" },
    }),
    forget: useActionMutation({ mutationFn: (machineId: string) => forgetMachine(machineId), onSuccess: invalidate, meta: { operation: "machines.forget" } }),
  };
}
