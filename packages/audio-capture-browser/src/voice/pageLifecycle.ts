import { installMicLifecycleCleanup, type LifecycleReleaseScope } from "./micOwnership";
import { decideMicLifecycle, isStandaloneDisplayMode, type MicLifecycleEvent } from "./micLifecyclePolicy";

export interface VoicePageLifecycleOptions {
  onVisibilityChange: (hidden: boolean) => void;
  cancelPendingStarts: (event: Exclude<MicLifecycleEvent, "visible">) => void;
  isActiveRecording: () => boolean;
  stopActiveRecording: () => void;
  suspendAudio: () => void;
}

interface SameDocumentNavigateEvent extends Event {
  readonly navigationType: string;
  readonly canIntercept: boolean;
  readonly destination: { readonly sameDocument: boolean; readonly url: string };
  intercept(options: { precommitHandler: () => Promise<void> }): void;
}

/** Keep a browser Back/Forward traversal pending until its current capture commits. */
export function installVoiceHistoryDeparture(save: () => Promise<boolean> | undefined): () => void {
  // The Navigation API predates precommit support. Intercept only with the
  // controller present so an older browser cannot silently ignore the wait.
  const { navigation, NavigationPrecommitController } = window as Window & {
    navigation?: EventTarget;
    NavigationPrecommitController?: unknown;
  };
  if (!navigation || typeof NavigationPrecommitController !== "function") return () => {};
  const beforeTraversal = (event: Event) => {
    const traversal = event as SameDocumentNavigateEvent;
    if (traversal.navigationType !== "traverse" || !traversal.destination.sameDocument ||
        !traversal.canIntercept || !traversal.cancelable || traversal.defaultPrevented ||
        new URL(traversal.destination.url).pathname === window.location.pathname) return;
    const saved = save();
    if (!saved) return;
    traversal.intercept({
      precommitHandler: async () => {
        if (!await saved) throw new DOMException("The recording could not be saved", "AbortError");
      },
    });
  };
  navigation.addEventListener("navigate", beforeTraversal);
  return () => navigation.removeEventListener("navigate", beforeTraversal);
}

/** Install the voice hook's page visibility handler and the shared mic backstop. */
export function installVoicePageLifecycle(options: VoicePageLifecycleOptions): () => void {
  const resolveScope = (event: "hidden" | "pagehide" | "freeze"): LifecycleReleaseScope =>
    decideMicLifecycle({ event, standalonePwa: isStandaloneDisplayMode() }).release === "all"
      ? "all"
      : "non-active";
  const uninstallBackstop = installMicLifecycleCleanup(resolveScope);

  const onBackground = (event: Exclude<MicLifecycleEvent, "visible">) => {
    options.onVisibilityChange(true);
    options.cancelPendingStarts(event);
    if (decideMicLifecycle({ event, standalonePwa: isStandaloneDisplayMode() }).stopActiveRecording &&
        options.isActiveRecording()) options.stopActiveRecording();
    options.suspendAudio();
  };
  const onResume = () => options.onVisibilityChange(document.visibilityState === "hidden");
  const onVisibility = () => {
    if (document.visibilityState === "hidden") onBackground("hidden");
    else onResume();
  };
  const onPageHide = () => onBackground("pagehide");
  const onFreeze = () => onBackground("freeze");

  document.addEventListener("visibilitychange", onVisibility);
  window.addEventListener("pagehide", onPageHide);
  window.addEventListener("pageshow", onResume);
  document.addEventListener("freeze", onFreeze);
  document.addEventListener("resume", onResume);
  onResume();

  return () => {
    document.removeEventListener("visibilitychange", onVisibility);
    window.removeEventListener("pagehide", onPageHide);
    window.removeEventListener("pageshow", onResume);
    document.removeEventListener("freeze", onFreeze);
    document.removeEventListener("resume", onResume);
    uninstallBackstop();
  };
}
