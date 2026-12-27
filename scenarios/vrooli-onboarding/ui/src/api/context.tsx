import type { Transport } from "@connectrpc/connect";
import { createContext, type ReactNode, useContext, useMemo } from "react";
import { useHere } from "../lib/router";
import { type Api, createApi } from "./library";

const ApiContext = createContext<Api | undefined>(undefined);

/** Binds every call below to the computer in the address. */
export function ApiProvider({ transport, children }: { transport: Transport; children: ReactNode }) {
  const { target } = useHere();
  const api = useMemo(() => createApi(transport, target), [transport, target]);
  return <ApiContext.Provider value={api}>{children}</ApiContext.Provider>;
}

export function useApi(): Api {
  const api = useContext(ApiContext);
  if (!api) throw new Error("useApi needs an ApiProvider above it");
  return api;
}
