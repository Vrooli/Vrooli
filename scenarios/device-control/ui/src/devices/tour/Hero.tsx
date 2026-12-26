import { ArrowLeft, ArrowRight, ChevronLeft, ChevronRight, Heart, Pause, Play, RotateCcw } from "lucide-react";
import type { CSSProperties } from "react";
import { Link } from "react-router-dom";

import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { Badge, Cursor, Done, Favorite, Picture } from "./parts";
import { heroScenes } from "./scenes";
import { useTour } from "./useTour";
import "./tour.css";
import "./hero.css";

const stepLimit = 6;
const icons = { previous: ArrowLeft, next: ArrowRight, favorite: Heart, remove: Heart };
const opening = ["next", "favorite", "next"] as const;

/** Soft moving light behind the dark start-page hero. Decoration only. */
export function Ambient() {
  return (
    <div className="tour-ambient" aria-hidden>
      <b />
      <b />
      <i />
      <i />
      <i />
    </div>
  );
}

// The start page's drawing is the example itself: a browser the visitor can
// drive, a phone that mirrors it, and the steps replayed on request.
export function PlayableHero() {
  const { t, i18n } = useTranslation();
  const { example, welcome } = strings;
  const tour = useTour({ scenes: heroScenes.length, limit: stepLimit, rtl: i18n.dir() === "rtl", demo: opening });
  const { actions, view, step, active, paused, locked, favorite, marking, refs } = tour;
  const scene = heroScenes[view.index] ?? heroScenes[0];
  const short = { previous: welcome.stepPrevious, next: welcome.stepNext, favorite: welcome.stepFavorite, remove: welcome.stepRemove };

  return (
    <section className="welcome-drawing tour-hero" aria-label={t(welcome.stage)} data-testid={selectors.pages.tour}>
      <div className="tour-devices">
        <div className="welcome-browser">
          <div ref={refs.stage as React.RefObject<HTMLDivElement>} className="artwork cover-browser tour-stage" data-mode={tour.mode} {...tour.swipe}>
            <span className="illustration">
              <Picture image={scene.image} travel={tour.travel} />
            </span>
            <Badge mode={tour.mode} />
            <span className="tour-count">
              <span key={view.index} className="tour-roll">
                {t(example.count, { count: view.index + 1, total: heroScenes.length })}
              </span>
            </span>
            <div className="tour-cap" aria-live="polite" aria-atomic>
              <strong key={scene.name} className="tour-caption" style={{ "--travel": tour.travel || 1 } as CSSProperties}>
                {t(example[scene.name])}
              </strong>
              {favorite && <Favorite size={18} />}
            </div>
          </div>
        </div>
        <div className="welcome-phone" aria-hidden>
          <div className="artwork cover-device">
            <div className="phone-illustration">
              <span className="illustration">
                <Picture image={scene.image} travel={tour.travel} />
              </span>
              <span />
              <b className="tour-live">{t(welcome.live)}</b>
            </div>
          </div>
        </div>
      </div>
      <div className="tour-tray">
        <div className="tour-controls" data-mode={tour.mode}>
          <button
            ref={refs.previous}
            className="icon"
            disabled={locked}
            onKeyDown={tour.keys}
            aria-label={t(example.previous)}
            title={t(example.previous)}
            onClick={() => tour.record("previous")}
          >
            <ChevronLeft aria-hidden />
          </button>
          <button
            ref={refs.mark}
            disabled={locked}
            onKeyDown={tour.keys}
            aria-pressed={favorite}
            className={favorite ? "marked" : undefined}
            onClick={() => tour.record(marking)}
          >
            <Heart size={18} aria-hidden fill={favorite ? "currentColor" : "none"} />
            {t(favorite ? welcome.saved : welcome.favorite)}
          </button>
          <button
            ref={refs.next}
            className={actions.length ? "icon" : "icon tour-nudge"}
            disabled={locked}
            onKeyDown={tour.keys}
            aria-label={t(example.next)}
            title={t(example.next)}
            onClick={() => tour.record("next")}
          >
            <ChevronRight aria-hidden />
          </button>
        </div>
        <div className="tour-playback">
          <button
            ref={refs.play}
            disabled={!actions.length}
            className="primary tour-play"
            data-ready={actions.length && !active ? "" : undefined}
            style={{ "--progress": active ? (step ?? 0) / actions.length : 0 } as CSSProperties}
            data-testid={selectors.pages.tourPlay}
            onClick={tour.toggle}
          >
            {active && !paused ? <Pause aria-hidden size={17} /> : <Play aria-hidden size={17} fill="currentColor" />}
            {t(!active ? welcome.replay : paused ? example.continue : example.pause)}
          </button>
          <button
            className="icon"
            disabled={!actions.length}
            aria-label={t(example.reset)}
            title={t(example.reset)}
            data-testid={selectors.pages.tourReset}
            onClick={tour.reset}
          >
            <RotateCcw size={17} aria-hidden />
          </button>
        </div>
        {actions.length ? (
          <ol ref={refs.list} className="tour-steps" aria-label={t(example.timeline)}>
            {actions.map((action, index) => {
              const Icon = icons[action];
              return (
                <li
                  key={index}
                  className="tour-row"
                  data-label={t(example[action])}
                  data-done={step !== undefined && index < step ? "" : undefined}
                  aria-current={index === (step ?? actions.length) - 1 ? "step" : undefined}
                >
                  <span>{index + 1}</span>
                  <Icon aria-hidden size={13} />
                  {t(short[action])}
                </li>
              );
            })}
          </ol>
        ) : (
          <p className="tour-steps">{t(welcome.empty)}</p>
        )}
      </div>
      <div className="tour-foot">
        <small role="status">
          {active ? (
            t(example.playing, { step: step || 1, total: actions.length })
          ) : tour.done ? (
            <Done>
              <span>{t(example.done)}</span>
            </Done>
          ) : tour.full ? (
            t(example.full)
          ) : tour.handoff ? (
            t(example.handoff)
          ) : (
            t(welcome.private)
          )}
        </small>
        <Link to="/example" data-testid={selectors.pages.explore}>
          {t(welcome.fullExample)}
          <ArrowRight size={14} aria-hidden />
        </Link>
      </div>
      <Cursor ref={refs.cursor} tone={tour.watching ? "watch" : tour.handoff ? "you" : "drive"} />
    </section>
  );
}
