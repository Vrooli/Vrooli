import { useShortcut } from "../../hooks/useShortcut";
import { useEffect, useState } from "react";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Pause, Play, SkipBack, SkipForward } from "lucide-react";
import type { Replay } from "./replay";
import { skyForStep } from "./sky";
import { SkyPicture } from "./SkyPicture";

// Two beats per step: fly to the place, then the door opens and the agent goes
// in. A refusal shows the ship arriving and being turned away.
const FLY_MS = 1250;
const DOOR_MS = 3400;

// The plain picture: no 3D here. The card lights up, and with less movement set
// it does not play by itself — you press Next.
export function TimelineReplay({
  replay,
  unanswered = false,
  onClose,
  reducedMotion,
}: {
  replay: Replay;
  unanswered?: boolean;
  onClose: () => void;
  reducedMotion: boolean;
}) {
  const [index, setIndex] = useState(0);
  const [beat, setBeat] = useState<"fly" | "door">("fly");
  const [playing, setPlaying] = useState(!reducedMotion);
  const [speed, setSpeed] = useState(1);
  const [done, setDone] = useState(false);

  const next = () => {
    if (beat === "fly") {
      setBeat("door");
      return;
    }
    if (index + 1 >= replay.steps.length) {
      setDone(true);
      setPlaying(false);
      return;
    }
    setIndex(index + 1);
    setBeat("fly");
  };

  const back = () => {
    setDone(false);
    if (beat === "door") {
      setBeat("fly");
      return;
    }
    if (index > 0) {
      setIndex(index - 1);
    }
  };

  const jump = (to: number) => {
    setIndex(to);
    setBeat("fly");
    setDone(false);
  };

  const toggle = () => {
    if (done) jump(0);
    setPlaying((current) => !current);
  };

  // Advance one beat while playing. It ends on "That was the night" and never
  // jumps back to now by itself.
  useEffect(() => {
    if (!playing || done) {
      return;
    }
    const delay = (beat === "fly" ? FLY_MS : DOOR_MS) / speed;
    const timer = window.setTimeout(next, delay);
    return () => window.clearTimeout(timer);
  });

  useShortcut((event) => {
    if (event.key === " ") {
      event.preventDefault();
      toggle();
    } else if (event.key === "ArrowRight") {
      next();
    } else if (event.key === "ArrowLeft") {
      back();
    } else if (event.key === "Escape") {
      onClose();
    }
  });

  const step = replay.steps[index];
  const sky = skyForStep(replay.steps, index, beat);
  return (
    <div
      className="replay-backdrop"
      role="dialog"
      aria-modal="true"
      aria-label={unanswered ? "Unanswered ask" : "Last night, played"}
    >
      <div className="replay-card">
        <header className="replay-head">
          <span className="eyebrow">{unanswered ? "UNANSWERED ASK" : "LAST NIGHT, PLAYED"}</span>
          <RclButton className="button button-quiet" aria-label="Close replay" onClick={onClose}>
            Close
          </RclButton>
        </header>
        {done || !step ? (
          <div className="replay-end" data-testid="replay-end">
            <h2>{unanswered ? "Nobody answered" : "That was the night"}</h2>
            <p>
              {replay.visits} visits · {replay.refusals} refusals
            </p>
          </div>
        ) : (
          <div
            className="replay-stage"
            data-testid="replay-stage"
            data-beat={beat}
            data-refused={step.refused}
          >
            {sky && !unanswered && <SkyPicture sky={sky} />}
            <p className="replay-who">
              {unanswered ? (
                step.actor + " asked for " + step.place
              ) : (
                <>
                  <strong>{step.actor}</strong> went to <strong>{step.place}</strong>
                </>
              )}
            </p>
            <p className="replay-what" data-testid="replay-verb">
              {step.verb}
              {step.joined > 1 ? ` · ${step.joined} visits` : ""}
            </p>
            {beat === "door" && (
              <p className="replay-says" data-testid="replay-says">
                {step.says || "No words."}
              </p>
            )}
            {step.refused && <p className="replay-refused">Sent away</p>}
          </div>
        )}
        <div className="replay-bar" aria-label="Steps">
          {replay.steps.map((entry, position) => (
            <button
              key={entry.id}
              type="button"
              className={position === index ? "replay-piece active" : "replay-piece"}
              aria-current={position === index}
              aria-label={`Step ${position + 1}: ${entry.actor} to ${entry.place}`}
              onClick={() => jump(position)}
            />
          ))}
        </div>
        <div className="replay-controls">
          <RclButton
            data-testid="replay-back"
            className="button button-quiet"
            aria-label="Back"
            onClick={back}
          >
            <SkipBack size={16} />
          </RclButton>
          <RclButton
            data-testid="replay-play"
            className="button button-primary"
            aria-label={playing ? "Pause" : "Play"}
            onClick={() => toggle()}
          >
            {playing ? <Pause size={16} /> : <Play size={16} />}
          </RclButton>
          <RclButton
            data-testid="replay-next"
            className="button button-quiet"
            aria-label="Next"
            onClick={() => {
              setPlaying(false);
              next();
            }}
          >
            <SkipForward size={16} />
          </RclButton>
          <RclButton
            data-testid="replay-speed"
            className="button button-quiet"
            aria-pressed={speed === 2}
            onClick={() => setSpeed((current) => (current === 1 ? 2 : 1))}
          >
            {speed === 1 ? "1×" : "2×"}
          </RclButton>
        </div>
        {reducedMotion && <p className="muted">Less movement is on, so it waits for you: press Next.</p>}
      </div>
    </div>
  );
}
