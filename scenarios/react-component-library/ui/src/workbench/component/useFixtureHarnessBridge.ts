import { useCallback, useEffect, type RefObject } from "react";

import { useLatest } from "../useLatest";
import type { FixtureStatus } from "./FixtureFrame";
import {
  requestMeasure,
  sendEnvironment,
  sendOverride,
  sendTheme,
  type HarnessTheme,
} from "./harnessProtocol";
import type { HarnessEnvironment } from "./previewEnvironment";

interface BridgeInput {
  assetId: string;
  storyId: string;
  version: string;
  status: FixtureStatus;
  /** The story and version the harness announced, once it has. */
  harnessStory: string;
  harnessVersion: string;
  theme?: HarnessTheme;
  environment?: HarnessEnvironment;
  override?: Record<string, unknown> | null;
  activeFrame: RefObject<HTMLIFrameElement | null>;
  candidateFrame: RefObject<HTMLIFrameElement | null>;
}

/**
 * What the host tells a live harness frame after it is ready: page tokens,
 * environment axes and prop overrides. Each is posted in place; none reloads
 * the frame. Theme and environment changes are followed by a fresh
 * measurement (the environment's comes from the harness itself), so the fit
 * rows describe the surface and conditions the specimen is actually under.
 *
 * Returns `applyTheme`, which the frame also calls whenever an iframe loads.
 */
export function useFixtureHarnessBridge({
  assetId,
  storyId,
  version,
  status,
  harnessStory,
  harnessVersion,
  theme,
  environment,
  override,
  activeFrame,
  candidateFrame,
}: BridgeInput) {
  const themeRef = useLatest(theme);
  const environmentRef = useLatest(environment);
  const applyTheme = useCallback(
    (target: HTMLIFrameElement | null) => sendTheme(target, themeRef.current),
    [themeRef],
  );
  const live = status === "ready" || status === "applied";
  const tokenSignature = theme ? JSON.stringify(theme.tokens) : "";
  const direction = environment?.direction;
  const reduceMotion = environment?.reduceMotion;
  const textScale = environment?.textScale;

  useEffect(() => {
    if (!live) return;
    const frame = candidateFrame.current ?? activeFrame.current;
    applyTheme(frame);
    // The harness measures the specimen after it paints, but the page theme is
    // applied after that first paint. Ask for one fresh measurement so
    // contrast and type describe the surface the specimen is actually on.
    requestMeasure(frame, {
      componentId: assetId,
      story: harnessStory || storyId,
      version: harnessVersion || version,
    });
  }, [
    activeFrame,
    applyTheme,
    assetId,
    candidateFrame,
    harnessStory,
    harnessVersion,
    live,
    storyId,
    theme?.id,
    theme?.resolved,
    tokenSignature,
    version,
  ]);

  // Both frames: while a candidate is staged the visible one is still the
  // active frame. A frame already under the setting is skipped by the sender.
  useEffect(() => {
    if (!live) return;
    const current = environmentRef.current;
    if (!current) return;
    sendEnvironment(activeFrame.current, current);
    sendEnvironment(candidateFrame.current, current);
  }, [activeFrame, candidateFrame, direction, environmentRef, live, reduceMotion, textScale]);

  useEffect(() => {
    const frame = candidateFrame.current;
    if (!frame || status === "loading" || status === "error") return;
    sendOverride(
      frame,
      { componentId: assetId, story: harnessStory || storyId, version: harnessVersion || version },
      override,
    );
  }, [assetId, candidateFrame, harnessStory, harnessVersion, override, status, storyId, version]);

  return { applyTheme };
}
