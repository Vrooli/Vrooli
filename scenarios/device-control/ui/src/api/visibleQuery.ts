import { useEffect, useRef, useSyncExternalStore } from "react";
import { useQueryClient, type QueryKey } from "@tanstack/react-query";

const subscribers = new Set<() => void>();
let installed = false;

function visible() {
  return typeof document === "undefined" || !document.hidden;
}

function notify() {
  subscribers.forEach((subscriber) => subscriber());
}

function subscribe(subscriber: () => void) {
  if (!installed && typeof document !== "undefined") {
    installed = true;
    document.addEventListener("visibilitychange", notify);
  }
  subscribers.add(subscriber);
  return () => {
    subscribers.delete(subscriber);
    if (!subscribers.size && installed && typeof document !== "undefined") {
      installed = false;
      document.removeEventListener("visibilitychange", notify);
    }
  };
}

export function useDocumentVisible() {
  return useSyncExternalStore(subscribe, visible, () => true);
}

// One active observer polls while its tab is visible. Returning to the tab
// refreshes the shared query immediately instead of waiting for the next tick.
// Queries disable focus refetch so this is the only resume request per query.
export function useVisibleQuery(queryKey: QueryKey) {
  const query = useQueryClient();
  const onScreen = useDocumentVisible();
  const wasOnScreen = useRef(onScreen);
  useEffect(() => {
    if (onScreen && !wasOnScreen.current) {
      void query.invalidateQueries({ queryKey, refetchType: "active" });
    }
    wasOnScreen.current = onScreen;
  }, [onScreen, query, queryKey]);
  return onScreen;
}
