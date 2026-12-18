import { useEffect, useState } from "react";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { X, GripVertical, ChevronDown } from "lucide-react";
import { Button } from '@vrooli/react-component-library/Button/2';

interface TutorialOverlayProps {
  title: string;
  subtitle?: string;
  stepLabel: string;
  content?: React.ReactNode;
  anchorId?: string;
  onClose: () => void;
  onNext?: () => void;
  onBack?: () => void;
  disableNext?: boolean;
  tutorials?: Array<{ id: string; label: string }>;
  activeTutorialId?: string | null;
  onSelectTutorial?: (id: string) => void;
}

export const TutorialOverlay = ({
  title,
  subtitle,
  stepLabel,
  content,
  anchorId,
  onClose,
  onNext,
  onBack,
  disableNext,
  tutorials = [],
  activeTutorialId,
  onSelectTutorial
}: TutorialOverlayProps) => {
  const [position, setPosition] = useState({ x: 40, y: 120 });
  const [dragging, setDragging] = useState(false);
  const [offset, setOffset] = useState({ x: 0, y: 0 });
  const [showTutorialMenu, setShowTutorialMenu] = useState(false);

  const startDrag = (event: React.MouseEvent) => {
    event.preventDefault();
    setDragging(true);
    setOffset({ x: event.clientX - position.x, y: event.clientY - position.y });
  };

  useEffect(() => {
    if (!dragging) return;
    const handleMove = (event: MouseEvent) => {
      setPosition({ x: event.clientX - offset.x, y: event.clientY - offset.y });
    };
    const stopDrag = () => setDragging(false);

    window.addEventListener("mousemove", handleMove);
    window.addEventListener("mouseup", stopDrag);

    return () => {
      window.removeEventListener("mousemove", handleMove);
      window.removeEventListener("mouseup", stopDrag);
    };
  }, [dragging, offset.x, offset.y]);

  // Focus moves within this frame without scrolling the embedding host.
  useEffect(() => {
    if (!anchorId) return;
    const target = document.getElementById(anchorId);
    if (target) {
      if (!target.hasAttribute("tabindex")) {
        target.setAttribute("tabindex", "-1");
      }
      target.focus({ preventScroll: false });
      target.classList.add("tutorial-highlight");
      return () => {
        target.classList.remove("tutorial-highlight");
      };
    }
  }, [anchorId]);

  return (
    <div
      className="fixed z-50 w-[360px] rounded-2xl border border-app-success/40 bg-app-surface/95 shadow-2xl shadow-emerald-500/20 backdrop-blur"
      style={{ left: position.x, top: position.y }}
    >
      <div
        className="flex items-center justify-between border-b border-app-foreground/10 px-3 py-2 cursor-move"
        onMouseDown={startDrag}
      >
        <div className="flex items-center gap-2">
          <GripVertical className="h-4 w-4 text-app-success" />
          <div className="relative">
            <RclButton
              type="button"
              className="flex items-center gap-2 rounded-md border border-transparent px-1 py-0.5 text-left transition hover:border-app-success/40"
              onClick={() => setShowTutorialMenu((open) => !open)}
              disabled={tutorials.length === 0}
            >
              <div>
                <p className="text-xs uppercase tracking-[0.3em] text-app-success">Tutorial</p>
                <p className="text-sm font-semibold text-app-foreground">{title}</p>
              </div>
              {tutorials.length > 0 ? <ChevronDown className="h-4 w-4 text-app-success"  /> : null}
            </RclButton>
            {showTutorialMenu && tutorials.length > 0 ? (
              <div className="absolute left-0 top-full z-10 mt-2 w-56 rounded-xl border border-app-foreground/10 bg-app-surface shadow-lg">
                {tutorials.map((tutorial) => (
                  <RclButton
                    key={tutorial.id}
                    type="button"
                    className={`block w-full px-3 py-2 text-left text-sm transition hover:bg-app-foreground/5 ${
                      tutorial.id === activeTutorialId ? "text-app-success" : "text-app-foreground/80"
                    }`}
                    onClick={() => {
                      setShowTutorialMenu(false);
                      onSelectTutorial?.(tutorial.id);
                    }}
                  >
                    {tutorial.label}
                  </RclButton>
                ))}
              </div>
            ) : null}
          </div>
        </div>
        <Button variant="ghost" size="sm" onClick={onClose} aria-label="Close tutorial">
          <X className="h-4 w-4 text-app-foreground/70"  />
        </Button>
      </div>

      <div className="space-y-3 px-4 py-3">
        {subtitle ? <p className="text-xs text-app-foreground/60">{subtitle}</p> : null}
        <div className="rounded-xl border border-app-foreground/10 bg-app-background/40 px-3 py-2 text-xs text-app-foreground/70">
          {content}
        </div>
        <div className="flex items-center justify-between text-xs text-app-foreground/60">
          <span>{stepLabel}</span>
          <div className="space-x-2">
            {onBack ? (
              <Button variant="secondary" size="sm" onClick={onBack} style={({ background: "transparent" })}>
                Back
              </Button>
            ) : null}
            {onNext ? (
              <Button size="sm" onClick={onNext} disabled={disableNext}>
                Next
              </Button>
            ) : null}
          </div>
        </div>
      </div>
    </div>
  );
};
