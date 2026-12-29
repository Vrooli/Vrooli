import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { request } from "../../features/models/client";
export interface Preferences {
  revision: number;
  situation: string;
  voice: string;
  trainingTarget: "local" | "ask";
  trainingReview: "manual" | "after-build";
}
const initial: Preferences = {
  revision: 0,
  situation: "",
  voice: "",
  trainingTarget: "local",
  trainingReview: "manual",
};
const queryKey = ["studio", "defaults"];
const path = "/api/v1/settings/defaults";
export function useStudioSettings() {
  const client = useQueryClient();
  const query = useQuery({
    queryKey,
    queryFn: () => request<Preferences>(path),
    retry: false,
  });
  const save = useMutation({
    mutationFn: (prefs: Preferences) =>
      request<Preferences>(path, {
        method: "PUT",
        body: JSON.stringify(prefs),
      }),
    onSuccess: (data) => client.setQueryData(queryKey, data),
  });
  return { settings: query.data ?? initial, query, save };
}
type Integration = {
  url: string;
  online: boolean;
  status: string;
  version: string;
};
export function useIntegration(id: string) {
  return useQuery({
    queryKey: ["integration", id],
    queryFn: () =>
      request<Integration>(
        "/api/v1/settings/integration?id=" + encodeURIComponent(id),
      ),
    staleTime: 15000,
    retry: false,
  });
}
