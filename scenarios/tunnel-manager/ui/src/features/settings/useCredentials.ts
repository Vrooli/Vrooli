import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { configClient } from "../../api/config";

export function useCredentials(refreshConfig: () => Promise<void>) {
  const [accountId, setAccountId] = useState("");
  const [tunnelId, setTunnelId] = useState("");
  const [apiToken, setApiToken] = useState("");

  const verifyCredentialsMutation = useMutation({
    mutationFn: () => configClient.verifyCredentials({}),
  });
  // One mutation owns the latest write result, so a clear supersedes a
  // previous save. The token is never passed as a mutation variable.
  const writeCredentials = useMutation({
    mutationFn: async (action: "save" | "clear") => {
      if (action === "save") {
        await configClient.setCloudflareCredentials({ accountId, tunnelId, apiToken });
      } else {
        await configClient.clearCloudflareCredentials({ fields: ["all"] });
      }
      return action;
    },
    onSuccess: (action) => {
      if (action === "clear") {
        setAccountId("");
        setTunnelId("");
      }
      verifyCredentialsMutation.reset();
      setApiToken("");
      void refreshConfig();
    },
  });

  return {
    accountId,
    setAccountId,
    tunnelId,
    setTunnelId,
    apiToken,
    setApiToken,
    writeCredentials,
    verifyCredentialsMutation,
  };
}
