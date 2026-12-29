import { useQuery } from "@tanstack/react-query";
import { useApi } from "../api/context";
import { useKey } from "./useLibrary";

/** The optional tools, resources and safeguards this computer knows about. */
export function useHostCatalog() {
  const api = useApi();
  return useQuery({
    queryKey: useKey("host catalog"),
    queryFn: ({ signal }) => api.hostCatalog.list("", { signal }),
  });
}
