// One clock owns the camera gestures and idle motion. A drag never activates
// the button under the pointer, even if it ends back at its starting point.
export function motion(stage: HTMLElement, draw: (time: number, yaw: number, pitch: number) => void) {
  let drag: { id: number; x: number; y: number; moved: boolean } | undefined;
  let yaw = 0,
    pitch = 0,
    speed = 0,
    time = 0,
    last = 0,
    frame = 0,
    suppress = false;
  const preference = window.matchMedia?.("(prefers-reduced-motion: reduce)");
  function tick(now: number) {
    if (document.hidden || !stage.clientWidth || preference?.matches) return;
    const dt = Math.min(64, now - last);
    if (dt >= 30) {
      last = now;
      if (!drag) {
        time += dt;
        yaw += speed * dt;
        speed *= Math.exp(-dt / 280);
        pitch *= Math.exp(-dt / 420);
      }
      draw(time, yaw, pitch);
    }
    frame = requestAnimationFrame(tick);
  }
  function resume() {
    cancelAnimationFrame(frame);
    speed = 0;
    if (!preference?.matches && !document.hidden && stage.clientWidth) frame = requestAnimationFrame(tick);
  }
  function down(e: PointerEvent) {
    if (drag || e.button !== 0) return;
    suppress = false;
    speed = 0;
    drag = { id: e.pointerId, x: e.clientX, y: e.clientY, moved: false };
  }
  function move(e: PointerEvent) {
    if (!drag || drag.id !== e.pointerId) return;
    const dx = e.clientX - drag.x,
      dy = e.clientY - drag.y;
    if (!drag.moved && Math.hypot(dx, dy) < 6) return;
    if (!drag.moved) stage.setPointerCapture(e.pointerId);
    drag.moved = suppress = true;
    drag.x = e.clientX;
    drag.y = e.clientY;
    const turn = (dx * 5) / stage.clientWidth;
    yaw += turn;
    pitch = Math.max(-0.85, Math.min(0.85, pitch + (dy * 3) / stage.clientWidth));
    speed = Math.max(-0.004, Math.min(0.004, turn / 22));
    draw(time, yaw, pitch);
  }
  function end(e: PointerEvent) {
    // Implicit touch capture leaves a child when the stage takes over.
    if (e.type === "lostpointercapture" && e.target !== stage) return;
    if (drag?.id === e.pointerId) drag = undefined;
  }
  function click(e: MouseEvent) {
    if (suppress && e.detail) {
      e.stopPropagation();
      e.preventDefault();
    }
  }
  stage.addEventListener("pointerdown", down);
  stage.addEventListener("pointermove", move);
  stage.addEventListener("pointerup", end);
  stage.addEventListener("pointercancel", end);
  stage.addEventListener("lostpointercapture", end);
  stage.addEventListener("click", click, true);
  preference?.addEventListener?.("change", resume);
  return {
    resume,
    dispose() {
      cancelAnimationFrame(frame);
      preference?.removeEventListener?.("change", resume);
      stage.removeEventListener("pointerdown", down);
      stage.removeEventListener("pointermove", move);
      stage.removeEventListener("pointerup", end);
      stage.removeEventListener("pointercancel", end);
      stage.removeEventListener("lostpointercapture", end);
      stage.removeEventListener("click", click, true);
    },
  };
}
