import { useMutation, useQueryClient } from "@tanstack/react-query";
import { openPreset, type DeploymentProfile } from "../api/profiles";
import type { Preset } from "./destinations";

// Retrying an interrupted setup reopens the saved profile by its stable ID.
export function usePreset(scenario: string, name: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (preset: Preset) => openPreset(scenario, name, preset),
    onSuccess: (profile) => {
      client.setQueryData<DeploymentProfile[]>(["profiles"], (old = []) => [
        profile,
        ...old.filter((p) => p.id !== profile.id),
      ]);
      void client.invalidateQueries({ queryKey: ["profiles"] });
    },
  });
}
