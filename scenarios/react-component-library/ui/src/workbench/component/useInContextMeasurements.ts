import { useCallback, useEffect, useLayoutEffect, useState, type RefObject } from "react";

import type { FixtureStatus } from "./FixtureFrame";
import { contentInsets } from "./contentInsets";
import type { Template } from "../templates/spec";
import type { ViewportPreset } from "./viewports";

/** Two readings agree: both absent, or both within half a pixel. */
function near(left: number | null, right: number | null): boolean {
  return left === right || (left !== null && right !== null && Math.abs(left - right) < 0.5);
}

interface Mark {
  x: number;
  y: number;
  w: number;
  h: number;
}

interface TypographyReading {
  fontFamily: string;
  fontSize: string;
  color: string;
}

interface InContextMeasurementsOptions {
  pageRef: RefObject<HTMLDivElement | null>;
  slotWrapRef: RefObject<HTMLDivElement | null>;
  probeRef: RefObject<HTMLDivElement | null>;
  scale: number;
  viewport: ViewportPreset;
  safeTop: number;
  safeBottom: number;
  overflowEnabled: boolean;
  renderSpec: Template["spec"];
  templateId: string;
  themeSignature: string;
  status: FixtureStatus;
  storyId: string | null;
}

/** Owns DOM measurement and the page-level overlay state for the context stage. */
export function useInContextMeasurements({
  pageRef,
  slotWrapRef,
  probeRef,
  scale,
  viewport,
  safeTop,
  safeBottom,
  overflowEnabled,
  renderSpec,
  templateId,
  themeSignature,
  status,
  storyId,
}: InContextMeasurementsOptions) {
  const [overflow, setOverflow] = useState<Array<{ width: number; scrollWidth: number }>>([]);
  const [marks, setMarks] = useState<Mark[]>([]);
  const [pageType, setPageType] = useState<TypographyReading | null>(null);
  const [safeArea, setSafeArea] = useState<{
    /** Space between the frame top and the highest painted content; null when nothing painted. */
    top: number | null;
    /** Space between the lowest painted content and the bottom edge; null when nothing painted. */
    gap: number | null;
    height: number;
    safeTop: number;
    safeBottom: number;
  } | null>(null);

  /* ── page-only overflow at the three reference widths ──────────────────── */
  useLayoutEffect(() => {
    const root = probeRef.current;
    if (!root) return;
    const read = () => {
      const rows = Array.from(root.querySelectorAll<HTMLElement>("[data-ic-probe]")).map(
        (frame) => {
          const width = Number(frame.dataset.icProbe);
          // Overflow is scrollWidth against the logical page width. The probe is
          // never scaled, and a screen rect would describe the probe, not the page.
          const scrollWidth = frame.scrollWidth;
          return { width, scrollWidth };
        },
      );
      setOverflow((current) => {
        const same =
          current.length === rows.length &&
          current.every((row) => {
            const next = rows.find((entry) => entry.width === row.width);
            return next?.scrollWidth === row.scrollWidth;
          });
        return same ? current : rows;
      });
    };
    read();
    const timer = window.setTimeout(read, 120);
    return () => window.clearTimeout(timer);
  }, [probeRef, renderSpec, templateId]);

  /* ── live measurements inside the frame ───────────────────────────────── */
  const measure = useCallback(() => {
    const host = pageRef.current;
    const root = host?.querySelector<HTMLElement>(".tpl");
    if (!host || !root) return;
    const rootRect = root.getBoundingClientRect();
    const factor = scale || 1;
    const toLocal = (value: number) => value / factor;

    const nextMarks: Mark[] = [];

    if (overflowEnabled) {
      const pageWidth = viewport.width;
      for (const element of Array.from(root.querySelectorAll<HTMLElement>("*"))) {
        const rect = element.getBoundingClientRect();
        if (rect.width === 0 || rect.height === 0) continue;
        const left = toLocal(rect.left - rootRect.left);
        const right = left + toLocal(rect.width);
        if (right > pageWidth + 1 || left < -1) {
          nextMarks.push({
            x: left,
            y: toLocal(rect.top - rootRect.top),
            w: toLocal(rect.width),
            h: toLocal(rect.height),
          });
        }
        if (nextMarks.length > 80) break;
      }
    }

    setMarks((current) => {
      if (current.length !== nextMarks.length) return nextMarks;
      const same = current.every((mark, index) => {
        const next = nextMarks[index];
        return (
          next &&
          Math.round(mark.x) === Math.round(next.x) &&
          Math.round(mark.y) === Math.round(next.y) &&
          Math.round(mark.w) === Math.round(next.w) &&
          Math.round(mark.h) === Math.round(next.h)
        );
      });
      return same ? current : nextMarks;
    });

    // Type inheritance: the slot placeholder carries mono placeholder styles,
    // so the slot body is reset to the page's computed type before we compare.
    const rootStyle = getComputedStyle(root);
    setPageType((current) =>
      current &&
      current.fontFamily === rootStyle.fontFamily &&
      current.fontSize === rootStyle.fontSize &&
      current.color === rootStyle.color
        ? current
        : {
            fontFamily: rootStyle.fontFamily,
            fontSize: rootStyle.fontSize,
            color: rootStyle.color,
          },
    );

    const typeElement = slotWrapRef.current ?? host.querySelector<HTMLElement>(".tpl-slot");
    if (typeElement) {
      // Safe area: the frame insets the page; the painted content must clear both edges.
      const insets = contentInsets(host, root, toLocal, viewport.height);
      const top = insets?.top ?? null;
      const gap = insets?.bottom ?? null;
      const nextSafe = { top, gap, height: viewport.height, safeTop, safeBottom };
      setSafeArea((current) =>
        current &&
        near(current.top, nextSafe.top) &&
        near(current.gap, nextSafe.gap) &&
        current.height === nextSafe.height &&
        current.safeTop === nextSafe.safeTop
          ? current
          : nextSafe,
      );
    }
  }, [
    overflowEnabled,
    pageRef,
    safeBottom,
    safeTop,
    scale,
    slotWrapRef,
    viewport.height,
    viewport.width,
  ]);

  useLayoutEffect(() => {
    if (typeof window === "undefined") return;
    const raf = window.requestAnimationFrame(measure);
    return () => window.cancelAnimationFrame(raf);
  }, [measure, pageType, renderSpec, status, storyId, themeSignature]);

  useEffect(() => {
    const host = pageRef.current;
    if (!host || typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(() => measure());
    observer.observe(host);
    const root = host.querySelector<HTMLElement>(".tpl");
    if (root) observer.observe(root);
    return () => observer.disconnect();
  }, [measure, pageRef, renderSpec]);

  return { overflow, marks, pageType, safeArea };
}
