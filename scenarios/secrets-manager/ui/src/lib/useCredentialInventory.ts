import { useCallback, useEffect, useState } from "react";
import { getSharedCredentialInventory, type ProjectCredential } from "./passwordManagerApi";

// One source for the host credential inventory. The orrery star, Home, the
// Passwords list and the project-key panel all show the full credential set, so
// they read it through this hook rather than each fetching it themselves. The
// fetch keeps the browser's own credentials, so the same list loads on the
// direct origin and behind the tunnel's Cloudflare Access.
export function useCredentialInventory(revision = 0, enabled = true) {
  const [rows, setRows] = useState<ProjectCredential[]>();
  const [loading, setLoading] = useState(false);
  const [failed, setFailed] = useState(false);
  const load = useCallback(async () => {
    setLoading(true);
    setFailed(false);
    try {
      const { credentials } = await getSharedCredentialInventory();
      setRows(credentials);
    } catch {
      setFailed(true);
    } finally {
      setLoading(false);
    }
  }, []);
  useEffect(() => {
    if (!enabled) return;
    void load();
  }, [load, revision, enabled]);
  return { rows, loading, failed, reload: load };
}
