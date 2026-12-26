import { useSyncExternalStore } from "react";

const serverMatches = () => false;

function breakpoint(query: string) {
  function subscribe(listener: () => void) {
    if (typeof window.matchMedia !== "function") return () => undefined;
    const media = window.matchMedia(query);
    media.addEventListener("change", listener);
    return () => media.removeEventListener("change", listener);
  }

  const matches = () => typeof window.matchMedia === "function" && window.matchMedia(query).matches;
  return function useBreakpoint() {
    return useSyncExternalStore(subscribe, matches, serverMatches);
  };
}

export const useIsPhone = breakpoint("(max-width: 767px)");
export const useCompactRail = breakpoint("(max-width: 1099px)");
