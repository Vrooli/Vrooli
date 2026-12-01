import { afterEach, describe, expect, it, vi } from "vitest";
import { _resetMicOwnershipForTesting } from "./micOwnership";
import { installVoiceHistoryDeparture, installVoicePageLifecycle } from "./pageLifecycle";

function setVisibility(state: DocumentVisibilityState): void {
  Object.defineProperty(document, "visibilityState", { configurable: true, value: state });
  document.dispatchEvent(new Event("visibilitychange"));
}

describe("installVoicePageLifecycle", () => {
  afterEach(() => {
    _resetMicOwnershipForTesting();
    vi.restoreAllMocks();
    Object.defineProperty(document, "visibilityState", { configurable: true, value: "visible" });
  });

  it("cancels starts, stops an active turn, and suspends audio when hidden", () => {
    const onVisibilityChange = vi.fn();
    const cancelPendingStarts = vi.fn();
    const stopActiveRecording = vi.fn();
    const suspendAudio = vi.fn();
    const uninstall = installVoicePageLifecycle({
      onVisibilityChange,
      cancelPendingStarts,
      isActiveRecording: () => true,
      stopActiveRecording,
      suspendAudio,
    });

    expect(onVisibilityChange).toHaveBeenCalledWith(false);
    setVisibility("hidden");

    expect(onVisibilityChange).toHaveBeenLastCalledWith(true);
    expect(cancelPendingStarts).toHaveBeenCalledOnce();
    expect(stopActiveRecording).toHaveBeenCalledOnce();
    expect(suspendAudio).toHaveBeenCalledOnce();
    uninstall();
  });

  it("does not stop or reacquire anything when becoming visible, and removes its listener", () => {
    const onVisibilityChange = vi.fn();
    const cancelPendingStarts = vi.fn();
    const stopActiveRecording = vi.fn();
    const suspendAudio = vi.fn();
    const uninstall = installVoicePageLifecycle({
      onVisibilityChange,
      cancelPendingStarts,
      isActiveRecording: () => false,
      stopActiveRecording,
      suspendAudio,
    });

    setVisibility("visible");
    expect(onVisibilityChange).toHaveBeenLastCalledWith(false);
    expect(cancelPendingStarts).not.toHaveBeenCalled();
    expect(stopActiveRecording).not.toHaveBeenCalled();
    expect(suspendAudio).not.toHaveBeenCalled();

    uninstall();
    setVisibility("hidden");
    expect(onVisibilityChange).toHaveBeenCalledTimes(2);
  });
});

describe("installVoiceHistoryDeparture", () => {
  const traverse = (navigation: EventTarget, options?: {
    kind?: string; sameDocument?: boolean; canIntercept?: boolean; cancelable?: boolean; path?: string;
  }) => {
    const intercept = vi.fn<(handlers: { precommitHandler: () => Promise<void> }) => void>();
    navigation.dispatchEvent(Object.assign(new Event("navigate", { cancelable: options?.cancelable ?? true }), {
      navigationType: options?.kind ?? "traverse",
      destination: {
        sameDocument: options?.sameDocument ?? true,
        url: new URL(options?.path ?? "/another-route", location.href).href,
      },
      canIntercept: options?.canIntercept ?? true,
      intercept,
    }));
    return intercept;
  };

  function installNavigationAPI() {
    const navigation = new EventTarget();
    vi.stubGlobal("navigation", navigation);
    vi.stubGlobal("NavigationPrecommitController", class {});
    return navigation;
  }

  afterEach(() => vi.unstubAllGlobals());

  it("holds the original traversal until the recording commits", async () => {
    const navigation = installNavigationAPI();
    let commit!: (saved: boolean) => void;
    const saved = new Promise<boolean>((resolve) => { commit = resolve; });
    const save = vi.fn(() => saved);
    const remove = installVoiceHistoryDeparture(save);
    const intercept = traverse(navigation);
    expect(save).toHaveBeenCalledOnce();
    const ready = vi.fn();
    const waiting = intercept.mock.calls[0]?.[0].precommitHandler().then(ready);
    expect(waiting).toBeDefined();
    await Promise.resolve();
    expect(ready).not.toHaveBeenCalled();
    commit(true);
    await waiting;
    expect(ready).toHaveBeenCalledOnce();
    remove();
    expect(traverse(navigation)).not.toHaveBeenCalled();
  });

  it("cancels the traversal when local persistence fails", async () => {
    const navigation = installNavigationAPI();
    const remove = installVoiceHistoryDeparture(async () => false);
    const intercept = traverse(navigation);
    await expect(intercept.mock.calls[0]?.[0].precommitHandler()).rejects.toMatchObject({ name: "AbortError" });
    remove();
  });

  it("keeps idle, same-route and unsupported navigation on the original path", () => {
    const navigation = installNavigationAPI();
    const save = vi.fn(() => undefined);
    const remove = installVoiceHistoryDeparture(save);
    expect(traverse(navigation, { kind: "push" })).not.toHaveBeenCalled();
    expect(traverse(navigation, { sameDocument: false })).not.toHaveBeenCalled();
    expect(traverse(navigation, { canIntercept: false })).not.toHaveBeenCalled();
    expect(traverse(navigation, { cancelable: false })).not.toHaveBeenCalled();
    expect(traverse(navigation, { path: location.pathname + "#section" })).not.toHaveBeenCalled();
    expect(save).not.toHaveBeenCalled();
    expect(traverse(navigation)).not.toHaveBeenCalled();
    expect(save).toHaveBeenCalledOnce();
    remove();

    vi.stubGlobal("NavigationPrecommitController", undefined);
    const removeWithoutPrecommit = installVoiceHistoryDeparture(save);
    expect(traverse(navigation)).not.toHaveBeenCalled();
    expect(save).toHaveBeenCalledOnce();
    removeWithoutPrecommit();
  });
});
