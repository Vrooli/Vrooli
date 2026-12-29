import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useLocation, useMatch, useNavigate } from "react-router-dom";
import { DeviceControlApiError } from "../api/client";
import { checkStudioAccess, getSurface, listSurfaces, surfaceKey, surfacesKey } from "../api/surfaces";

// Share the entry request with the destination. Opening a private deep link
// fetches only its own surface. The local example never probes for access.
export function useWorkspace() {
  const location = useLocation();
  const navigate = useNavigate();
  const { pathname } = location;
  const inventory = /^\/(?:(?:devices|live)\/?)?$/i.test(pathname);
  const id = useMatch("/devices/:deviceId")?.params.deviceId;
  const example = !!useMatch("/example");
  const [checking, setChecking] = useState(false);
  const entry = useQuery({
    queryKey: id ? surfaceKey(id) : inventory ? surfacesKey : ["operator-access"],
    queryFn: async ({ signal }) => {
      if (id) return getSurface(id, signal);
      if (inventory) return listSurfaces(signal);
      // Saved work needs the current operator scope but no device metadata.
      return checkStudioAccess(signal);
    },
    enabled: !example,
    select: () => true,
    staleTime: 3000,
    gcTime: 0,
    retry: false,
    refetchOnWindowFocus: (query) => !query.state.error,
  });
  const denied =
    entry.error instanceof DeviceControlApiError &&
    (entry.error.code === "owner_required" || entry.error.status === 401 || entry.error.status === 403);
  const state = typeof location.state === "object" && location.state !== null
    ? (location.state as Record<string, unknown>)
    : undefined;
  const selectedComputer = typeof state?.computerSelection === "string" ? state.computerSelection : undefined;
  useEffect(() => {
    if (!denied || !selectedComputer) return;
    const params = new URLSearchParams(location.search);
    if (params.get("computer") !== selectedComputer) return;
    params.delete("computer");
    const rest = { ...state };
    delete rest.computerSelection;
    const search = params.toString();
    navigate(
      { pathname: location.pathname, search: search ? `?${search}` : "", hash: location.hash },
      { replace: true, state: Object.keys(rest).length ? rest : null },
    );
  }, [denied, selectedComputer, location.pathname, location.search, location.hash, state, navigate]);
  // A route that shares this query will retry a failed request on mount.
  // Keep the initial failure here until the operator asks to reconnect.
  const failed = !example && !checking && !denied && !entry.data && entry.isError;
  return {
    example,
    failure: failed
      ? entry.error instanceof DeviceControlApiError && entry.error.status < 500
        ? entry.error
        : new DeviceControlApiError("unavailable", "Workspace unavailable", 503)
      : null,
    visitor: !example && (denied || checking),
    pending: !example && !checking && entry.isPending,
    checking,
    attempted: entry.errorUpdateCount > 1,
    retry: () => {
      setChecking(denied);
      void entry.refetch().finally(() => setChecking(false));
    },
  };
}
