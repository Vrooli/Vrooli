import { type KeyboardEvent, useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";

import { fly, Pointer, reduced, sleep } from "./motion";

export type Action = "previous" | "next" | "favorite" | "remove";
export type Mode = "idle" | "record" | "demo" | "replay" | "done";
export interface View {
  index: number;
  favorites: number[];
}
const empty: View = { index: 0, favorites: [] };

function apply(count: number) {
  return (view: View, action: Action): View => {
    const { index, favorites } = view;
    if (action === "favorite") return { index, favorites: [...favorites, index] };
    if (action === "remove") return { index, favorites: favorites.filter((id) => id !== index) };
    const delta = action === "next" ? 1 : -1;
    return { index: (index + delta + count) % count, favorites };
  };
}

interface Options {
  scenes: number;
  limit: number;
  rtl: boolean;
  /** Steps performed for the visitor once the stage is on screen. */
  demo?: readonly ("previous" | "next" | "favorite")[];
}

// The tour has no surface, claim or history. It reapplies the buttons the
// visitor actually used, starting at the first scene every time.
export function useTour({ scenes, limit, rtl, demo }: Options) {
  const [actions, setActions] = useState<Action[]>([]);
  const [step, setStep] = useState<number>();
  const [paused, setPaused] = useState(false);
  const [showing, setShowing] = useState<"off" | "running" | "handoff">("off");
  const stage = useRef<HTMLElement>(null);
  const list = useRef<HTMLOListElement>(null);
  const cursor = useRef<HTMLDivElement>(null);
  const previous = useRef<HTMLButtonElement>(null);
  const next = useRef<HTMLButtonElement>(null);
  const mark = useRef<HTMLButtonElement>(null);
  const play = useRef<HTMLButtonElement>(null);
  const origin = useRef<Element | null>(null);
  const pointer = useRef<Pointer>();
  const show = useRef({ live: false, stop: (): undefined => undefined });
  const drag = useRef<{ pointerId: number; x: number; y: number }>();

  const reduce = apply(scenes);
  const active = step !== undefined && step < actions.length;
  const done = step !== undefined && !active;
  const full = actions.length >= limit;
  const locked = active || full;
  const view = actions.slice(0, step).reduce(reduce, empty);
  const views = actions.map((_, i) => actions.slice(0, i + 1).reduce(reduce, empty));
  const favorite = view.favorites.includes(view.index);
  const marking: Action = favorite ? "remove" : "favorite";
  const last = step === undefined ? actions[actions.length - 1] : step > 0 ? actions[step - 1] : undefined;
  const travel = last === "next" ? 1 : last === "previous" ? -1 : 0;
  const mode: Mode = active
    ? "replay"
    : done
      ? "done"
      : showing === "running"
        ? "demo"
        : actions.length
          ? "record"
          : "idle";

  const hand = () => {
    if (!pointer.current && cursor.current) pointer.current = new Pointer(cursor.current);
    return pointer.current;
  };
  const control = (action: Action) => (action === "next" ? next : action === "previous" ? previous : mark);

  const add = useCallback(
    (action: Action, from?: Element | null) => {
      origin.current = from ?? null;
      setStep(undefined);
      setActions((current) => (current.length >= limit ? current : [...current, action]));
    },
    [limit],
  );
  const record = (action: Action) => {
    show.current.stop();
    if (!locked) add(action, control(action).current);
  };
  const toggle = () => {
    show.current.stop();
    if (!actions.length) return;
    if (!active) {
      const start = play.current ?? stage.current;
      if (start) hand()?.show({ x: start.getBoundingClientRect().left + 24, y: start.getBoundingClientRect().top + 12 });
      setStep(0);
    }
    setPaused(active && !paused);
  };
  const reset = () => {
    show.current.stop();
    pointer.current?.hide();
    setStep(undefined);
    setPaused(false);
    setActions([]);
  };

  // A recorded step travels from its control into the list.
  useLayoutEffect(() => {
    const row = list.current?.lastElementChild;
    if (step === undefined && actions.length && origin.current && row) fly(origin.current, row);
    origin.current = null;
  }, [actions.length, step]);

  // Replay: the pointer presses each control again, one step at a time.
  useEffect(() => {
    if (step === undefined || paused) return;
    if (!active) {
      pointer.current?.hide();
      return;
    }
    const run = { live: true };
    const live = () => run.live;
    const action = actions[step];
    void (async () => {
      await sleep(step ? 620 : 480);
      const target = action && control(action).current;
      if (!live() || !target) return;
      await hand()?.to(target, step ? 520 : 700);
      if (!live()) return;
      await hand()?.press(target);
      if (live()) setStep(step + 1);
    })();
    return () => {
      run.live = false;
    };
    // The refs are stable; the loop restarts only when the position changes.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [active, paused, step]);

  // The opening tour. It waits until the stage is on screen, never runs when
  // motion is reduced, and any touch or key hands control to the visitor.
  useEffect(() => {
    const node = stage.current;
    if (!demo?.length || !node || reduced() || typeof IntersectionObserver !== "function") return;
    const run = show.current;
    const live = () => run.live;
    const seen = { started: false };
    run.stop = () => {
      if (live()) pointer.current?.hide();
      run.live = false;
      setShowing("off");
      return undefined;
    };
    const perform = async () => {
      run.live = true;
      await sleep(1400);
      if (!live()) return;
      setShowing("running");
      const box = node.getBoundingClientRect();
      hand()?.show({ x: box.right - 40, y: box.top + box.height * 0.3 });
      await sleep(900);
      for (const action of demo) {
        const target = control(action).current;
        if (!live() || !target) return;
        await hand()?.to(target, 640);
        if (!live()) return;
        await hand()?.press(target);
        add(action, target);
        await sleep(900);
      }
      if (!live()) return;
      setShowing("handoff");
      if (play.current) await hand()?.to(play.current, 760);
      await sleep(1900);
      if (!live()) return;
      run.live = false;
      pointer.current?.hide();
    };
    run.live = false;
    const watch = new IntersectionObserver((entries) => {
      if (seen.started || !entries.some((entry) => entry.isIntersecting)) return;
      seen.started = true;
      watch.disconnect();
      void perform();
    }, { threshold: 0.5 });
    watch.observe(node);
    const stop = () => {
      seen.started = true;
      run.stop();
    };
    window.addEventListener("pointerdown", stop, true);
    window.addEventListener("keydown", stop, true);
    return () => {
      watch.disconnect();
      window.removeEventListener("pointerdown", stop, true);
      window.removeEventListener("keydown", stop, true);
      if (live()) pointer.current?.hide();
      run.live = false;
      run.stop = () => undefined;
    };
    // Runs once for the life of the stage.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const keys = (event: KeyboardEvent<HTMLButtonElement>) => {
    if (event.key === "ArrowLeft" || event.key === "ArrowRight") {
      event.preventDefault();
      record((event.key === "ArrowRight") !== rtl ? "next" : "previous");
    }
  };
  const swipe = {
    onPointerDown: (event: React.PointerEvent<HTMLElement>) => {
      if (locked || !event.isPrimary || event.button !== 0) return;
      drag.current = { pointerId: event.pointerId, x: event.clientX, y: event.clientY };
      event.currentTarget.setPointerCapture(event.pointerId);
    },
    onPointerCancel: () => {
      drag.current = undefined;
    },
    onPointerUp: (event: React.PointerEvent<HTMLElement>) => {
      const first = drag.current;
      drag.current = undefined;
      if (first?.pointerId !== event.pointerId) return;
      const distance = event.clientX - first.x;
      if (Math.abs(distance) < 36 || Math.abs(event.clientY - first.y) >= Math.abs(distance)) return;
      record(distance < 0 !== rtl ? "next" : "previous");
    },
  };

  return {
    actions,
    views,
    view,
    step,
    mode,
    paused,
    active,
    done,
    full,
    locked,
    favorite,
    marking,
    handoff: showing === "handoff" && !active && !done,
    watching: showing === "running",
    travel: rtl ? -travel : travel,
    record,
    toggle,
    reset,
    keys,
    swipe,
    refs: { stage, list, cursor, previous, next, mark, play },
  };
}
export type Tour = ReturnType<typeof useTour>;
