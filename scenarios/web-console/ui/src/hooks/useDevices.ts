import { useQueryClient } from "@tanstack/react-query";
import { useActionQuery, useActionMutation } from "../lib/actionQueries";
import { disconnectDevice, giveControl, listDevices, renameOwnDevice } from "../api/devices";

export const DEVICES_QUERY_KEY = ["devices", "roster"] as const;

export function useDevices(enabled: boolean) {
  return useActionQuery({
    queryKey: DEVICES_QUERY_KEY,
    queryFn: listDevices,
    enabled,
    meta: { operation: "devices.roster.list" },
  });
}

export function useDeviceMutations() {
  const queryClient = useQueryClient();
  const invalidate = () => queryClient.invalidateQueries({ queryKey: DEVICES_QUERY_KEY });
  return {
    disconnect: useActionMutation({ mutationFn: ({ deviceId, connectionId }: { deviceId: string; connectionId?: string }) => disconnectDevice(deviceId, connectionId), onSuccess: invalidate, meta: { operation: "devices.disconnect" } }),
    giveControl: useActionMutation({ mutationFn: ({ deviceId, sessionId }: { deviceId: string; sessionId?: string }) => giveControl(deviceId, sessionId), onSuccess: invalidate, meta: { operation: "devices.give_control" } }),
    rename: useActionMutation({ mutationFn: (label: string) => { renameOwnDevice(label); return Promise.resolve(); }, onSuccess: invalidate, meta: { operation: "devices.rename" } }),
  };
}
