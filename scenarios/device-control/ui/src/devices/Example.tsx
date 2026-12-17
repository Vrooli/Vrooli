import {
  ArrowLeft,
  ArrowRight,
  ChevronLeft,
  ChevronRight,
  Heart,
  Images,
  Pause,
  Play,
  RotateCcw,
  ShieldCheck,
} from "lucide-react";
import { type CSSProperties, useEffect, useRef } from "react";
import { Link } from "react-router-dom";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import coast from "./art/coast.webp";
import dunes from "./art/dunes.webp";
import { Badge, Cursor, Done, Favorite, Picture } from "./tour/parts";
import { scenes } from "./tour/scenes";
import { useTour } from "./tour/useTour";
import "./tour/tour.css";
import "./example.css";

const stepLimit = 6;
const icons = { previous: ArrowLeft, next: ArrowRight, favorite: Heart, remove: Heart };
const opening = ["next", "next", "favorite"] as const;
const order = (i: number) => ({ "--i": i }) as CSSProperties;

// The page first records a short tour by itself, then hands the controls over.
export default function Example() {
  const { t, i18n } = useTranslation();
  const { example } = strings;
  const tour = useTour({ scenes: scenes.length, limit: stepLimit, rtl: i18n.dir() === "rtl", demo: opening });
  const { actions, view, step, active, paused, locked, favorite, marking, refs } = tour;
  const title = useRef<HTMLHeadingElement>(null);
  const scene = scenes[view.index] ?? scenes[0];

  useEffect(() => {
    title.current?.focus({ preventScroll: true });
  }, []);

  return (
    <section className="example" aria-label={t(example.heading)} data-testid={selectors.pages.example}>
      <div className="example-top row wrap tour-rise">
        <Link className="row" to="/">
          <ArrowLeft size={18} aria-hidden />
          {t(example.back)}
        </Link>
        <span className="pill">{t(example.heading)}</span>
      </div>
      <h1 ref={title} tabIndex={-1} className="tour-rise" style={order(1)}>
        {t(example.title)}
      </h1>
      <p className="tour-rise" style={order(2)}>
        {t(example.hint)}
      </p>
      <div className="example-grid">
        <section
          ref={refs.stage}
          className="example-viewer tour-stage tour-pop"
          style={order(3)}
          data-mode={tour.mode}
          aria-label={t(example.gallery)}
        >
          <div className="row">
            <Images size={18} aria-hidden />
            <h2 className="grow">{t(example.gallery)}</h2>
            <Badge mode={tour.mode} />
            <span>
              <span key={view.index} className="tour-roll">
                {t(example.count, { count: view.index + 1, total: scenes.length })}
              </span>
            </span>
          </div>
          <div className="example-scene" {...tour.swipe}>
            <Picture image={scene.image} travel={tour.travel} />
            <div className="scene-label row" aria-live="polite" aria-atomic>
              <strong key={scene.name} className="tour-caption" style={{ "--travel": tour.travel || 1 } as CSSProperties}>
                {t(example[scene.name])}
              </strong>
              {favorite && <Favorite size={22} />}
            </div>
          </div>
          <div className="scene-controls tour-controls row" data-mode={tour.mode}>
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
              className={favorite ? "marked" : undefined}
              onClick={() => tour.record(marking)}
            >
              <Heart size={18} aria-hidden fill={favorite ? "currentColor" : "none"} />
              {t(example[marking])}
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
        </section>
        <section className="example-actions panel tour-pop" style={order(4.4)}>
          <div className="row">
            <h2 className="grow">{t(example.timeline)}</h2>
            <span>
              <span key={actions.length} className="tour-roll">
                {t(example.count, { count: actions.length, total: stepLimit })}
              </span>
            </span>
          </div>
          <ol ref={refs.list}>
            {actions.map((action, index) => {
              const Icon = icons[action];
              const shown = scenes[tour.views[index]?.index ?? 0] ?? scenes[0];
              return (
                <li
                  key={index}
                  className="row tour-row"
                  data-label={t(example[action])}
                  data-done={step !== undefined && index < step ? "" : undefined}
                  aria-current={index === (step ?? actions.length) - 1 ? "step" : undefined}
                >
                  <span>{index + 1}</span>
                  <img className="example-thumb" src={shown.image} alt="" />
                  <Icon aria-hidden size={17} />
                  {t(example[action])}
                </li>
              );
            })}
            {!actions.length && (
              <li className="example-prompt">
                <button className="ghost" onClick={() => tour.record("next")}>
                  <span aria-hidden>
                    <img src={dunes} alt="" />
                    <img src={coast} alt="" />
                  </span>
                  <strong className="row">
                    {t(example.start)}
                    <ArrowRight aria-hidden size={17} />
                  </strong>
                </button>
              </li>
            )}
          </ol>
          <small role="status" className="row">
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
            ) : null}
          </small>
          <div className="example-playback row">
            <button
              ref={refs.play}
              disabled={!actions.length}
              className="primary grow tour-play"
              data-ready={actions.length && !active ? "" : undefined}
              style={{ "--progress": active ? (step ?? 0) / actions.length : 0 } as CSSProperties}
              data-testid={selectors.pages.examplePlay}
              onClick={tour.toggle}
            >
              {active && !paused ? <Pause aria-hidden size={16} /> : <Play aria-hidden size={16} />}
              {t(!active ? example.play : paused ? example.continue : example.pause)}
            </button>
            <button disabled={!actions.length} data-testid={selectors.pages.exampleReset} onClick={tour.reset}>
              <RotateCcw size={16} aria-hidden />
              {t(example.reset)}
            </button>
          </div>
        </section>
      </div>
      <small className="row tour-rise" style={order(7)}>
        <ShieldCheck size={17} aria-hidden />
        {t(example.privacy)}
      </small>
      <Cursor ref={refs.cursor} tone={tour.watching ? "watch" : tour.handoff ? "you" : "drive"} />
    </section>
  );
}
