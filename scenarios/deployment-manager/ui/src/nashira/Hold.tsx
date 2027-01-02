import { useEffect, useRef, useState } from "react";

export function Hold({
  label,
  disabled,
  confirm,
}: {
  label: string;
  disabled: boolean;
  confirm: () => void;
}) {
  const timer = useRef<number>();
  const [down, setDown] = useState(false);
  function cancel() {
    window.clearTimeout(timer.current);
    timer.current = undefined;
    setDown(false);
  }
  useEffect(() => {
    window.addEventListener("blur", cancel);
    document.addEventListener("visibilitychange", cancel);
    return () => {
      window.clearTimeout(timer.current);
      window.removeEventListener("blur", cancel);
      document.removeEventListener("visibilitychange", cancel);
    };
  }, []);
  useEffect(() => {
    if (disabled) cancel();
  }, [disabled]);
  function start() {
    if (disabled || timer.current !== undefined) return;
    setDown(true);
    timer.current = window.setTimeout(() => {
      cancel();
      confirm();
    }, 1000);
  }
  return (
    <button
      type="button"
      disabled={disabled}
      className={"b hold" + (down ? " down" : "")}
      onPointerDown={(e) => {
        if (e.button === 0 && e.isPrimary) {
          e.currentTarget.setPointerCapture(e.pointerId);
          start();
        }
      }}
      onPointerMove={(e) => {
        const r = e.currentTarget.getBoundingClientRect();
        if (
          e.clientX < r.left ||
          e.clientX > r.right ||
          e.clientY < r.top ||
          e.clientY > r.bottom
        )
          cancel();
      }}
      onPointerUp={cancel}
      onPointerCancel={cancel}
      onLostPointerCapture={cancel}
      onKeyDown={(e) => {
        if (e.key === " " || e.key === "Enter") {
          e.preventDefault();
          if (!e.repeat) start();
        } else cancel();
      }}
      onKeyUp={cancel}
      onBlur={cancel}
      onContextMenu={(e) => e.preventDefault()}
    >
      <i aria-hidden="true" />
      <span>Hold to {label}</span>
    </button>
  );
}
