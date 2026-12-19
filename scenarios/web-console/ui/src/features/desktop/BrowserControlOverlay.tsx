import { useTranslation } from "react-i18next";
import { strings } from "../../consts/strings";
import { useRef, useState } from "react";

export function BrowserControlOverlay({ onRelease }: { onRelease: () => void }) {
  const { t } = useTranslation();
  const [position, setPosition] = useState({ x: 1, y: 1 });
  const drag = useRef<{ id: number; downX: number; downY: number; x: number; y: number }>();
  const moved = useRef(false);
  const clamp = (value: number) => Math.min(1, Math.max(0, value));
  return <div data-surface-overlay className="pointer-events-none absolute inset-0 overflow-hidden">
    <div className="absolute inset-0 motion-safe:animate-[browser-control-in_450ms_ease-out]"
      style={{ boxShadow: "inset 0 0 0 2px #34d399, inset 0 0 12px #10b98166, inset 0 0 48px #10b98140" }} />
    <div className="absolute inset-3">
      <div className="absolute w-max"
        style={{ left: position.x * 100 + "%", top: position.y * 100 + "%", transform: `translate(${-100 * position.x}%, ${-100 * position.y}%)` }}>
        <button type="button" title={t(strings.browserAccess.dragRelease)}
          className="pointer-events-auto block h-10 cursor-grab touch-none select-none rounded-full border border-emerald-300/70 bg-slate-950/95 px-3 text-xs font-semibold text-emerald-100 shadow-md shadow-black/30 hover:bg-emerald-950 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-300 active:cursor-grabbing"
          onClick={(event) => {
            if (!moved.current || event.detail === 0) onRelease();
          }}
          onPointerDown={(event) => {
            if (event.button !== 0 || drag.current) return;
            const bounds = event.currentTarget.getBoundingClientRect();
            moved.current = false;
            drag.current = { downX: event.clientX, downY: event.clientY, id: event.pointerId, x: event.clientX - bounds.left, y: event.clientY - bounds.top };
            event.currentTarget.setPointerCapture?.(event.pointerId);
          }}
          onPointerMove={(event) => {
            const start = drag.current;
            if (!start || start.id !== event.pointerId) return;
            if (!moved.current && Math.hypot(event.clientX - start.downX, event.clientY - start.downY) < 5) return;
            moved.current = true;
            const pill = event.currentTarget.parentElement;
            if (!pill?.parentElement) return;
            const area = pill.parentElement.getBoundingClientRect();
            setPosition({
              x: clamp((event.clientX - area.left - start.x) / Math.max(1, area.width - pill.offsetWidth)),
              y: clamp((event.clientY - area.top - start.y) / Math.max(1, area.height - pill.offsetHeight)),
            });
          }}
          onPointerUp={(event) => { if (drag.current?.id === event.pointerId) drag.current = undefined; }}
          onLostPointerCapture={(event) => { if (drag.current?.id === event.pointerId) drag.current = undefined; }}>
          {t(strings.workspaceTargetCommand.releaseControl)}
        </button>
      </div>
    </div>
  </div>;
}
