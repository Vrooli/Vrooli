import type { Transport } from "@connectrpc/connect";
import { type ReactNode, useMemo } from "react";
import { useHere } from "../lib/router";
import { createApi } from "../api/library";
import { ApiContext } from "../api/context";

/** Binds every call below to the computer in the address. */
export function ApiProvider({ transport, children }: { transport: Transport; children: ReactNode }) {
  const { target } = useHere();
  const api = useMemo(() => createApi(transport, target), [transport, target]);
  return <ApiContext.Provider value={api}>{children}</ApiContext.Provider>;
}
