import { useCallback, useEffect, useRef, useState } from "react";
import { Code, ConnectError } from "@connectrpc/connect";

import { runQuery, type QueryResponse, type SearchInput } from "../../api/search";
import { strings } from "../../consts/strings";

function failureKey(error: unknown) {
  if (error instanceof ConnectError) {
    if (error.code === Code.PermissionDenied) return strings.errors.permission_denied;
    if (error.code === Code.Unauthenticated) return strings.errors.unauthenticated;
    if (error.code === Code.DeadlineExceeded) return strings.errors.deadline_exceeded;
  }
  return navigator.onLine ? strings.search.error : strings.search.offline;
}

export type Submission =
  | { phase: "idle" }
  | { phase: "loading" }
  | { phase: "failed"; message: ReturnType<typeof failureKey> }
  | { phase: "ready"; data: QueryResponse };

const idle: Submission = { phase: "idle" };

// Query text and authorized hits belong to this form alone. Never replay them
// from a shared cache, on reconnect, or when a page returns from history.
export function useSubmittedSearch() {
  const [state, setState] = useState<Submission>(idle);
  const active = useRef<AbortController | null>(null);
  const clear = useCallback(() => {
    active.current?.abort();
    active.current = null;
    setState(idle);
  }, []);

  useEffect(() => {
    window.addEventListener("pagehide", clear);
    return () => {
      window.removeEventListener("pagehide", clear);
      active.current?.abort();
    };
  }, [clear]);

  async function submit(input: SearchInput) {
    // Edits clear the active request. A second submit with no edits joins it.
    if (active.current) return;
    const controller = new AbortController();
    active.current = controller;
    setState({ phase: "loading" });
    try {
      const data = await runQuery(input, controller.signal);
      if (!controller.signal.aborted) setState({ phase: "ready", data });
    } catch (error) {
      if (!controller.signal.aborted) setState({ phase: "failed", message: failureKey(error) });
    } finally {
      if (active.current === controller) active.current = null;
    }
  }

  return { state, clear, submit };
}
