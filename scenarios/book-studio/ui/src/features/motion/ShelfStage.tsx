import { useEffect, useMemo, useRef, useState } from "react";

import type { ShelfLayout } from "../bookshelf/shelfLayout";
import type { ShelfEntry } from "../bookshelf/useShelfItems";
import { useTheme } from "../../theme/ThemeProvider";
import { sceneAllowed, sceneRecord } from "./policy";
import { loadRiveRuntime, loadScene } from "./riveRuntime";
import { ShelfScene, type SceneBoard, type SceneBook } from "./shelfScene";
import { useMotionPreference } from "./useMotionPreference";

export interface ShelfStageProps {
  layout: ShelfLayout;
  entries: readonly ShelfEntry[];
  /** Id of the current arrangement. A change of arrangement is a flight; anything else is a re-lay. */
  arrangement: string;
  /** Reports whether the stage is drawing, so the DOM layer can step back. */
  onDrawingChange: (drawing: boolean) => void;
}

/** Books stand a little behind the board's front edge, and the board's end face needs room at the left. */
const BOARD_SET_BACK = 4;
const BOARD_END_ROOM = 6;

interface SharedStage { canvas: HTMLCanvasElement; scene: ShelfScene }

/**
 * One stage for the whole visit. A Rive file plays the plan's splash each time
 * it loads, so the scene is loaded once and its canvas is re-attached when the
 * bookshelf is opened again, instead of being loaded per visit to the page.
 */
let shared: Promise<SharedStage> | undefined;

function acquireStage(): Promise<SharedStage> {
  shared ??= (async () => {
    const canvas = document.createElement("canvas");
    canvas.className = "shelf-stage";
    canvas.setAttribute("aria-hidden", "true");
    const [runtime, buffer] = await Promise.all([loadRiveRuntime(), loadScene("shelf")]);
    const scene = await ShelfScene.create(runtime, canvas, buffer, sceneRecord("shelf").stateMachine);
    return { canvas, scene };
  })().catch((error: unknown) => {
    shared = undefined;
    throw error;
  });
  return shared;
}

/**
 * The motion stage for the shelf. It draws what the DOM layer describes and
 * nothing else: the links, labels and focus stay in the DOM, and when the
 * scene cannot play (reduced motion, a failed load, the operator's setting)
 * the DOM layer draws and animates the books itself.
 */
export function ShelfStage({ layout, entries, arrangement, onDrawingChange }: ShelfStageProps) {
  const host = useRef<HTMLDivElement>(null);
  const { resolved } = useTheme();
  const [stage, setStage] = useState<SharedStage | null>(null);
  const preference = useMotionPreference();
  const allowed = useMemo(() => sceneAllowed("shelf", preference), [preference]);
  const lastArrangement = useRef<string | null>(null);
  const report = useRef(onDrawingChange);
  report.current = onDrawingChange;

  useEffect(() => {
    if (!allowed) return;
    let cancelled = false;
    let attached: SharedStage | null = null;
    acquireStage().then((ready) => {
      if (cancelled || !host.current) return;
      attached = ready;
      host.current.append(ready.canvas);
      setStage(ready);
      report.current(true);
    }).catch(() => { if (!cancelled) report.current(false); });
    return () => {
      cancelled = true;
      attached?.canvas.remove();
      setStage(null);
      report.current(false);
    };
  }, [allowed]);

  useEffect(() => { stage?.scene.setTheme(resolved); }, [stage, resolved]);

  useEffect(() => {
    if (!stage) return;
    stage.scene.resize();
    const placed = new Map(layout.placements.map((placement) => [placement.key, placement]));
    const books: SceneBook[] = entries.flatMap((entry) => {
      const placement = placed.get(entry.key);
      if (!placement || !entry.cover) return [];
      return [{
        key: entry.key,
        coverUrl: entry.cover,
        rect: { x: placement.x, y: placement.y, w: placement.w, h: placement.h, depth: placement.depth },
        isProof: entry.kind === "proof",
        spine: entry.spine,
      }];
    });
    const boards: SceneBoard[] = layout.boards.map((board) => ({
      x: board.x + BOARD_END_ROOM,
      y: board.y + BOARD_SET_BACK,
      width: board.width - 2 * BOARD_END_ROOM,
    }));
    const fly = lastArrangement.current !== null && lastArrangement.current !== arrangement;
    lastArrangement.current = arrangement;
    stage.scene.sync(books, boards, fly);
  }, [stage, layout, entries, arrangement]);

  // Hover and keyboard focus on the DOM links lift the drawn book.
  useEffect(() => {
    const shelf = host.current?.parentElement;
    if (!stage || !shelf) return;
    const keyOf = (event: Event) => (event.target instanceof Element ? event.target.closest<HTMLElement>("[data-key]")?.dataset.key : undefined);
    const lift = (event: Event) => { const key = keyOf(event); if (key) stage.scene.setHovered(key, true); };
    const settle = (event: Event) => { const key = keyOf(event); if (key) stage.scene.setHovered(key, false); };
    shelf.addEventListener("pointerover", lift);
    shelf.addEventListener("pointerout", settle);
    shelf.addEventListener("focusin", lift);
    shelf.addEventListener("focusout", settle);
    return () => {
      shelf.removeEventListener("pointerover", lift);
      shelf.removeEventListener("pointerout", settle);
      shelf.removeEventListener("focusin", lift);
      shelf.removeEventListener("focusout", settle);
    };
  }, [stage]);

  if (!allowed) return null;
  return <div ref={host} className="shelf-stage-host" />;
}
