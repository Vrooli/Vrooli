import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { API_BASE } from "../../api/client";
import { useTranslation } from "../../i18n";
import { useLatest } from "../useLatest";
import type { FixturePaint } from "./fixtureBench";
import type { FixtureChecks } from "./fixtureChecks";
import type { HarnessEnvironment } from "./previewEnvironment";
import { FixtureFrameState } from "./FixtureFrameState";
import { useFixtureHarnessBridge } from "./useFixtureHarnessBridge";
import { HARNESS_SANDBOX, parseHarnessMessage, type HarnessTheme } from "./harnessProtocol";

export type FixtureStatus = "loading" | "ready" | "error" | "applied";

/** A specimen that has not answered in this long is a failure, not a spinner. */
export const FIXTURE_TIMEOUT_MS = 8_000;

interface FixtureFrameProps {
  assetId: string;
  storyId: string;
  version: string;
  override?: Record<string, unknown> | null;
  reloadKey?: number;
  /** The last successfully saved source path and digest, used as a cache-buster. */
  sourceRevision?: string;
  height?: number;
  /** Explicit harness viewport. Omit to fill the host element. */
  frameWidth?: number;
  frameHeight?: number;
  /** Mount real viewport-positioned specimens with the host device inset. */
  deviceBottomInset?: number;
  /** Page tokens applied through the harness theme bridge, so the specimen
   * inherits the page's surface, ink and accents instead of a white box. */
  theme?: HarnessTheme;
  /** Optional consumer-owned token cascade, loaded by the RCL preview server. */
  consumer?: string;
  /**
   * Axes the harness reads from its URL when it loads. A change stages a fresh
   * frame, which measures itself on load, so fit verdicts follow the setting.
   */
  environment?: HarnessEnvironment;
  onStatus?: (status: FixtureStatus, message?: string) => void;
  /** Reported once the harness has painted, in viewport coordinates. */
  onMeasure?: (paint: FixturePaint) => void;
  /**
   * The harness's own fit verdicts for this fixture (`rcl-fixture-checks/v2`).
   * `null` means the harness answered with something unreadable: unmeasured.
   */
  onChecks?: (checks: FixtureChecks | null) => void;
  /** Offered next to a failure message so the failure has a next action. */
  onRetry?: () => void;
  /** The host owns loading/error chrome, for example the specimen bench. */
  hideState?: boolean;
  title: string;
}

/**
 * The real component harness in an iframe. The workbench never re-implements a
 * specimen: it mounts the same execution target the catalog captures, then
 * uses the documented override protocol to apply prop edits.
 *
 * A changed version, retry key or saved-source revision is staged in a hidden
 * candidate frame. The last ready frame stays visible until the candidate has
 * passed its readiness and override handshake, so a failed reload cannot blank
 * a specimen that was already on screen.
 */
export function FixtureFrame({
  assetId,
  storyId,
  version,
  override,
  reloadKey = 0,
  sourceRevision = "",
  height = 150,
  frameWidth,
  frameHeight,
  deviceBottomInset,
  theme,
  consumer,
  environment,
  onStatus,
  onMeasure,
  onChecks,
  onRetry,
  hideState = false,
  title,
}: FixtureFrameProps) {
  const { t } = useTranslation();
  const activeFrameRef = useRef<HTMLIFrameElement | null>(null);
  const candidateFrameRef = useRef<HTMLIFrameElement | null>(null);
  const onStatusRef = useLatest(onStatus);
  const onMeasureRef = useLatest(onMeasure);
  const onChecksRef = useLatest(onChecks);
  const statusRef = useRef<FixtureStatus>("loading");
  const mounted = useRef(true);
  const readyTimer = useRef<number | undefined>(undefined);
  const [activeUrl, setActiveUrl] = useState("");
  const [probe, setProbe] = useState<"checking" | "ok" | "missing">("checking");
  const [failedUrl, setFailedUrl] = useState<string | null>(null);
  const [status, setStatus] = useState<FixtureStatus>("loading");
  const [message, setMessage] = useState("");
  const [harnessStory, setHarnessStory] = useState("");
  const [harnessVersion, setHarnessVersion] = useState("");
  const activeUrlRef = useLatest(activeUrl);
  const overrideRef = useLatest(override);

  const environmentRef = useLatest(environment);
  const url = useMemo(() => {
    const next = new URL(
      `${API_BASE.replace(/\/$/, "")}/preview/${encodeURIComponent(assetId)}/harness.html`,
    );
    next.searchParams.set("v", `${version}:${storyId}:${reloadKey}:${sourceRevision}`);
    next.searchParams.set("story", storyId);
    next.searchParams.set("version", version);
    next.searchParams.set("kit", consumer ? "none" : "vrooli-default");
    if (consumer) {
      next.searchParams.set("consumer", consumer);
      if (theme) next.searchParams.set("theme", theme.resolved);
    }
    if (deviceBottomInset !== undefined) {
      next.searchParams.set("deviceDock", "bottom");
      next.searchParams.set("safeBottom", String(deviceBottomInset));
    }
    // Read at the moment a frame is created, not tracked: a change to the
    // environment is posted to the live frame instead of reloading it.
    const initial = environmentRef.current;
    if (initial) {
      // Always explicit: the harness would otherwise guess direction from the
      // browser locale, and "LTR" has to mean LTR.
      next.searchParams.set("dir", initial.direction);
      if (initial.reduceMotion) next.searchParams.set("motion", "reduce");
      if (initial.textScale !== 1) next.searchParams.set("textScale", String(initial.textScale));
    }
    return next.toString();
  }, [assetId, consumer, deviceBottomInset, environmentRef, reloadKey, sourceRevision, storyId, theme?.resolved, version]);
  const urlRef = useLatest(url);

  const transition = useCallback(
    (next: FixtureStatus, detail?: string) => {
      if (!mounted.current) return;
      statusRef.current = next;
      setStatus(next);
      setMessage(detail ?? "");
      onStatusRef.current?.(next, detail);
    },
    [onStatusRef],
  );

  const failCandidate = useCallback(
    (failedURL: string, detail: string) => {
      setProbe("missing");
      setFailedUrl(failedURL);
      transition("error", detail);
    },
    [transition],
  );

  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
      window.clearTimeout(readyTimer.current);
      readyTimer.current = undefined;
    };
  }, []);

  // Probe the next harness before mounting it. Existing ready content remains
  // mounted while the candidate is checked and loaded.
  useEffect(() => {
    const controller = new AbortController();
    let cancelled = false;
    setProbe("checking");
    setFailedUrl(null);
    transition("loading");
    const timer = window.setTimeout(() => controller.abort(), FIXTURE_TIMEOUT_MS);

    fetch(url, { credentials: "same-origin", cache: "force-cache", signal: controller.signal })
      .then((response) => {
        if (cancelled) return;
        window.clearTimeout(timer);
        if (!response.ok) {
          const detail = t("workbench.component.fixtureHttp", {
            defaultValue: "The preview harness returned HTTP {{status}}.",
            status: response.status,
          });
          failCandidate(url, detail);
          return;
        }
        setProbe("ok");
      })
      .catch((error: unknown) => {
        if (cancelled) return;
        window.clearTimeout(timer);
        failCandidate(
          url,
          controller.signal.aborted
            ? t("workbench.component.fixtureTimeout", {
                defaultValue: "The preview harness did not answer within {{seconds}} seconds.",
                seconds: FIXTURE_TIMEOUT_MS / 1000,
              })
            : t("workbench.component.fixtureUnreachable", {
                defaultValue: "The preview harness could not be reached: {{message}}",
                message: error instanceof Error ? error.message : String(error),
              }),
        );
      });

    return () => {
      cancelled = true;
      window.clearTimeout(timer);
      controller.abort();
    };
  }, [failCandidate, t, transition, url]);

  useEffect(() => {
    const onMessage = (event: MessageEvent) => {
      const isCandidate = event.source === candidateFrameRef.current?.contentWindow;
      const isCurrentActive =
        event.source === activeFrameRef.current?.contentWindow &&
        activeUrlRef.current === urlRef.current;
      if (!isCandidate && !isCurrentActive) return;
      const message = parseHarnessMessage(event.data, assetId);
      if (!message) return;
      switch (message.kind) {
        case "measure":
          if (message.paint) onMeasureRef.current?.(message.paint);
          onChecksRef.current?.(message.checks);
          break;
        case "ready":
          setHarnessStory(message.story);
          setHarnessVersion(message.version);
          transition("ready");
          if (!overrideRef.current) setActiveUrl(urlRef.current);
          break;
        case "applied":
          transition("applied");
          setActiveUrl(urlRef.current);
          break;
        case "failed":
          failCandidate(
            urlRef.current,
            message.message ||
              t("workbench.component.fixtureError", {
                defaultValue: "The specimen did not render.",
              }),
          );
          break;
      }
    };
    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  }, [
    activeUrlRef,
    assetId,
    failCandidate,
    onChecksRef,
    onMeasureRef,
    overrideRef,
    t,
    transition,
    urlRef,
  ]);

  // A harness that loads but never announces itself is also a failure. Timeout
  // the candidate only; the previously committed frame remains visible.
  useEffect(() => {
    if (probe !== "ok" || status !== "loading") return;
    readyTimer.current = window.setTimeout(() => {
      readyTimer.current = undefined;
      if (statusRef.current !== "loading") return;
      failCandidate(
        urlRef.current,
        t("workbench.component.fixtureTimeout", {
          defaultValue: "The preview harness did not answer within {{seconds}} seconds.",
          seconds: FIXTURE_TIMEOUT_MS / 1000,
        }),
      );
    }, FIXTURE_TIMEOUT_MS);
    return () => {
      window.clearTimeout(readyTimer.current);
      readyTimer.current = undefined;
    };
  }, [failCandidate, probe, status, t, transition, urlRef]);

  const { applyTheme } = useFixtureHarnessBridge({
    assetId,
    storyId,
    version,
    status,
    harnessStory,
    harnessVersion,
    theme,
    environment,
    override,
    activeFrame: activeFrameRef,
    candidateFrame: candidateFrameRef,
  });

  // `error` and `load` do not delegate on iframe elements; native listeners
  // are required. Candidate failures are discarded without replacing the
  // active frame, while active-frame failures remain visible for recovery.
  useEffect(() => {
    const frames = [activeFrameRef.current, candidateFrameRef.current].filter(
      (frame, index, all): frame is HTMLIFrameElement =>
        Boolean(frame) && all.indexOf(frame) === index,
    );
    const onLoad = (event: Event) => applyTheme(event.currentTarget as HTMLIFrameElement);
    const onError = (event: Event) => {
      const frame = event.currentTarget as HTMLIFrameElement;
      const detail = t("workbench.component.fixtureIframeError", {
        defaultValue: "The preview harness could not be mounted.",
      });
      if (frame === candidateFrameRef.current && urlRef.current !== activeUrlRef.current) {
        failCandidate(urlRef.current, detail);
      } else {
        transition("error", detail);
      }
    };
    frames.forEach((frame) => {
      frame.addEventListener("load", onLoad);
      frame.addEventListener("error", onError);
    });
    return () => {
      frames.forEach((frame) => {
        frame.removeEventListener("load", onLoad);
        frame.removeEventListener("error", onError);
      });
    };
  }, [activeUrl, activeUrlRef, applyTheme, failCandidate, probe, t, transition, url, urlRef]);

  const activeExists = Boolean(activeUrl);
  const resolvedFrameWidth = frameWidth ?? "100%";
  const resolvedFrameHeight = frameHeight ?? height;
  const frameURLs = activeExists
    ? [activeUrl, ...(probe === "ok" && failedUrl !== url && url !== activeUrl ? [url] : [])]
    : probe === "ok" && failedUrl !== url
      ? [url]
      : [];
  return (
    <span
      className={`wb-fixture-frame${activeExists ? " is-active" : ""}`}
      style={{
        width: typeof resolvedFrameWidth === "number" ? `${resolvedFrameWidth}px` : resolvedFrameWidth,
        height: typeof resolvedFrameHeight === "number" ? `${resolvedFrameHeight}px` : resolvedFrameHeight,
      }}
      data-fixture-frame=""
      data-fixture-status={status}
    >
      {hideState ? null : (
        <FixtureFrameState
          status={status}
          message={message}
          covering={activeExists}
          onRetry={onRetry}
        />
      )}
      {frameURLs.map((frameURL) => {
        const isActive = frameURL === activeUrl;
        const isCandidate = frameURL === url;
        return (
          <iframe
            key={frameURL}
            ref={(frame) => {
              if (frameURL === activeUrl) activeFrameRef.current = frame;
              if (isCandidate) candidateFrameRef.current = frame;
            }}
            title={title}
            src={frameURL}
            className={`wb-fixture-frame-iframe${isActive ? " is-active" : ""}`}
            data-testid={isCandidate ? "fixture-iframe" : "fixture-active-iframe"}
            style={{
              width: typeof resolvedFrameWidth === "number" ? `${resolvedFrameWidth}px` : resolvedFrameWidth,
              height: typeof resolvedFrameHeight === "number" ? `${resolvedFrameHeight}px` : resolvedFrameHeight,
            }}
            sandbox={HARNESS_SANDBOX}
          />
        );
      })}
    </span>
  );
}
