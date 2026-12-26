import { Heart, MousePointer2 } from "lucide-react";
import { forwardRef, useState } from "react";
import { createPortal } from "react-dom";

import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import type { Mode } from "./useTour";

interface Layer {
  id: number;
  image: string;
  travel: number;
}

/** One picture replacing another. The newest layer wipes in over the last. */
export function Picture({ image, travel }: { image: string; travel: number }) {
  const [layers, setLayers] = useState<Layer[]>([{ id: 0, image, travel: 0 }]);
  const top = layers[layers.length - 1];
  if (top && top.image !== image) setLayers([top, { id: top.id + 1, image, travel }]);
  return (
    <div className="tour-picture">
      {layers.map((layer, i) => (
        <img
          key={layer.id}
          src={layer.image}
          alt=""
          draggable={false}
          data-layer={i === layers.length - 1 ? (layer.id ? "in" : "first") : "out"}
          data-travel={i === layers.length - 1 ? layer.travel : (layers[i + 1]?.travel ?? 0)}
          onAnimationEnd={() => setLayers((current) => current.slice(-1))}
        />
      ))}
    </div>
  );
}

export function Badge({ mode }: { mode: Mode }) {
  const { t } = useTranslation();
  const { example } = strings;
  const state = mode === "replay" ? "replay" : mode === "done" ? "done" : mode === "idle" ? "off" : "rec";
  const label = { replay: example.replaying, done: example.same, off: example.recording, rec: example.recording };
  return (
    <span className="tour-badge" data-state={state} aria-hidden={state === "off"}>
      <i />
      {t(label[state])}
    </span>
  );
}

export function Favorite({ size }: { size: number }) {
  const { t } = useTranslation();
  return (
    <span className="tour-heart">
      <Heart aria-label={t(strings.example.favorite)} size={size} fill="currentColor" />
      <i aria-hidden>
        {Array.from({ length: 8 }, (_, i) => (
          <b key={i} style={{ rotate: `${i * 45}deg` }} />
        ))}
      </i>
    </span>
  );
}

export const Cursor = forwardRef<HTMLDivElement, { tone: "watch" | "you" | "drive" }>(
  function Cursor({ tone }, ref) {
    const { t } = useTranslation();
    const label = { watch: strings.example.watch, you: strings.welcome.yourTurn, drive: strings.app.title };
    return createPortal(
      <div ref={ref} className="tour-cursor" data-tone={tone} aria-hidden>
        <MousePointer2 size={26} fill="currentColor" />
        <span>{t(label[tone])}</span>
      </div>,
      document.body,
    );
  },
);

export function Done({ children }: { children: React.ReactNode }) {
  return (
    <>
      <svg className="tour-check" viewBox="0 0 20 20" aria-hidden>
        <circle cx="10" cy="10" r="10" />
        <path d="M5.6 10.4l2.9 2.9 5.9-6.2" />
      </svg>
      {children}
    </>
  );
}
