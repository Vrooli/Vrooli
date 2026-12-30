import { useSyncExternalStore } from "react";

// No network interface is needed to reach a local API. Both the desktop's
// private scheme and a browser proxy serve Connect on the page's origin.
// A retained read must never unlock the shopping outbox.
const listeners = new Set<() => void>();
let availableWhileOffline = false;
let connectionEpoch = 0;

function observe(reached: boolean, epoch: number) {
  // A response that started before a network transition cannot describe the
  // connection after that transition.
  if (epoch !== connectionEpoch) return;
  if (reached === availableWhileOffline) return;
  availableWhileOffline = reached;
  listeners.forEach((notify) => notify());
}

export const fetchLive: typeof fetch = async (input, init) => {
  if (typeof window === "undefined") return fetch(input, init);
  const url = new URL(input instanceof Request ? input.url : input, window.location.href);
  // URL.origin may be opaque for a registered desktop protocol.
  if (url.protocol !== window.location.protocol || url.host !== window.location.host) return fetch(input, init);
  const epoch = connectionEpoch;
  const startedWhileOffline = !navigator.onLine;
  try {
    const response = await fetch(input, init);
    const aborted = init?.signal?.aborted || (input instanceof Request && input.signal.aborted);
    if (!aborted) {
      if (response.ok && response.headers.get("Content-Type")?.includes("application/json")) {
        if (navigator.onLine) observe(false, epoch);
        // Only a contact initiated while the browser reports no Internet can
        // prove a local desktop API is still reachable.
        else if (startedWhileOffline) observe(true, epoch);
      }
      if (response.status === 401 || response.status === 403) observe(false, epoch);
    }
    return response;
  } catch (error) {
    const aborted = init?.signal?.aborted || (input instanceof Request && input.signal.aborted);
    if (!aborted) observe(false, epoch);
    throw error;
  }
};

function networkChanged() {
  connectionEpoch += 1;
  availableWhileOffline = false;
  listeners.forEach((notify) => notify());
}

if (typeof window !== "undefined") {
  window.addEventListener("online", networkChanged);
  window.addEventListener("offline", networkChanged);
}

function subscribe(notify: () => void) {
  listeners.add(notify);
  return () => { listeners.delete(notify); };
}

export const isOnline = () => navigator.onLine || availableWhileOffline;

export function useOnline() {
  return useSyncExternalStore(subscribe, isOnline, () => true);
}
