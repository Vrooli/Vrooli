import { useSyncExternalStore } from "react";

// No network interface is needed to reach a local API. Both the desktop's
// private scheme and a browser proxy serve Connect on the page's origin.
// A retained read must never unlock the shopping outbox.
const listeners = new Set<() => void>();
let availableWhileOffline = false;

function observe(reached: boolean) {
  if (reached === availableWhileOffline) return;
  availableWhileOffline = reached;
  listeners.forEach((notify) => notify());
}

export const fetchLive: typeof fetch = async (input, init) => {
  if (typeof window === "undefined") return fetch(input, init);
  const url = new URL(input instanceof Request ? input.url : input, window.location.href);
  // URL.origin may be opaque for a registered desktop protocol.
  if (url.protocol !== window.location.protocol || url.host !== window.location.host) return fetch(input, init);
  try {
    const response = await fetch(input, init);
    if (response.ok && response.headers.get("Content-Type")?.includes("application/json")) observe(!navigator.onLine);
    if (response.status === 401 || response.status === 403) observe(false);
    return response;
  } catch (error) {
    if (!init?.signal?.aborted && !(input instanceof Request && input.signal.aborted)) observe(false);
    throw error;
  }
};

function subscribe(notify: () => void) {
  const networkChanged = () => {
    availableWhileOffline = false;
    notify();
  };
  listeners.add(notify);
  window.addEventListener("online", networkChanged);
  window.addEventListener("offline", networkChanged);
  return () => {
    listeners.delete(notify);
    window.removeEventListener("online", networkChanged);
    window.removeEventListener("offline", networkChanged);
  };
}

export const isOnline = () => navigator.onLine || availableWhileOffline;

export function useOnline() {
  return useSyncExternalStore(subscribe, isOnline, () => true);
}
